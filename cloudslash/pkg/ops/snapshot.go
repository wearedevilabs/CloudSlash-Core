// SPDX-License-Identifier: AGPL-3.0-or-later

package ops

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/core"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// SaveSnapshot writes the graph shape consumed by Horizon's snapshot indexer.
// A rename keeps cs sync from observing a half-written scan.
func SaveSnapshot(g *graph.Graph) error {
	if g == nil {
		return fmt.Errorf("scan graph is nil")
	}
	type resource struct {
		CRN               string                 `json:"crn"`
		Type              string                 `json:"type"`
		Provider          string                 `json:"provider"`
		Region            string                 `json:"region"`
		AccountID         string                 `json:"account_id"`
		State             string                 `json:"state"`
		CostUSDMo         float64                `json:"cost_usd_mo"`
		Tags              map[string]string      `json:"tags"`
		Properties        map[string]interface{} `json:"properties"`
		CreationTimestamp int64                  `json:"creation_timestamp"`
		IsWaste           bool                   `json:"is_waste"`
		WasteReason       string                 `json:"waste_reason"`
		RiskScore         float64                `json:"risk_score"`
		Reachability      string                 `json:"reachability"`
		Phase             string                 `json:"phase"`
	}
	type edge struct {
		SourceCRN    string                 `json:"source_crn"`
		TargetCRN    string                 `json:"target_crn"`
		Relationship string                 `json:"relationship"`
		Properties   map[string]interface{} `json:"properties"`
	}
	snapshot := struct {
		SchemaVersion     string         `json:"schema_version"`
		SyncedAt          time.Time      `json:"synced_at"`
		Provider          string         `json:"provider"`
		CoreVersion       string         `json:"core_version"`
		CoreDigest        string         `json:"core_digest"`
		State             core.State     `json:"state"`
		CanonicalSnapshot *core.Snapshot `json:"canonical_snapshot,omitempty"`
		Resources         []resource     `json:"resources"`
		Edges             []edge         `json:"edges"`
	}{SchemaVersion: SyncSchemaVersion, SyncedAt: time.Now().UTC(), Resources: []resource{}, Edges: []edge{}}

	providers := map[string]struct{}{}
	input := core.Envelope{
		State:      core.Complete,
		Provenance: core.Provenance{PluginID: "local-v2-compat", PluginVersion: "2", Capability: "scan"},
	}
	g.Mu.RLock()
	if g.Metadata.Partial {
		input.State = core.Partial
	}
	g.Mu.RUnlock()
	for n := range g.GetNodes() {
		if n == nil {
			continue
		}
		providers[n.CRN.Provider] = struct{}{}
		typ := n.TypeStr()
		if typ == "" {
			typ = n.CRN.Service + "/" + n.CRN.Type
		}
		tags := map[string]string{}
		for _, key := range []string{"tags", "Tags"} {
			if raw, ok := n.Properties[key].(map[string]string); ok {
				for k, v := range raw {
					tags[k] = v
				}
			}
			if raw, ok := n.Properties[key].(map[string]interface{}); ok {
				for k, v := range raw {
					tags[k] = fmt.Sprint(v)
				}
			}
		}
		state, _ := n.Properties["state"].(string)
		snapshot.Resources = append(snapshot.Resources, resource{
			CRN: n.CRN.String(), Type: typ, Provider: n.CRN.Provider,
			Region: n.CRN.Region, AccountID: n.CRN.Account, State: state,
			CostUSDMo: n.Cost, Tags: tags, Properties: n.Properties,
			CreationTimestamp: n.ValidFrom, IsWaste: n.IsWaste,
			WasteReason: n.WasteReason, RiskScore: float64(n.RiskScore),
			Reachability: string(n.Reachability), Phase: string(n.Phase),
		})
		props, err := json.Marshal(n.Properties)
		if err != nil {
			return fmt.Errorf("encode properties for %s: %w", n.CRN.String(), err)
		}
		input.Resources = append(input.Resources, core.Resource{CRN: n.CRN.String(), Properties: props})
		for _, e := range g.GetEdges(n.GraphID) {
			target := g.GetNodeByID(e.TargetID)
			if target == nil {
				return fmt.Errorf("snapshot relationship from %s has missing target %d", n.CRN.String(), e.TargetID)
			}
			snapshot.Edges = append(snapshot.Edges, edge{
				SourceCRN: n.CRN.String(), TargetCRN: target.CRN.String(),
				Relationship: string(e.Type), Properties: e.Metadata,
			})
			input.Relationships = append(input.Relationships, core.Relationship{
				SourceCRN: n.CRN.String(), TargetCRN: target.CRN.String(), Kind: string(e.Type),
			})
		}
	}
	canonical, err := core.Ingest(context.Background(), input)
	if err != nil {
		return fmt.Errorf("canonical snapshot validation: %w", err)
	}
	snapshot.CoreVersion = canonical.CoreVersion
	snapshot.CoreDigest = canonical.Digest
	snapshot.State = canonical.State
	canonicalCopy := canonical
	snapshot.CanonicalSnapshot = &canonicalCopy
	sort.Slice(snapshot.Resources, func(i, j int) bool { return snapshot.Resources[i].CRN < snapshot.Resources[j].CRN })
	sort.Slice(snapshot.Edges, func(i, j int) bool {
		a, b := snapshot.Edges[i], snapshot.Edges[j]
		if a.SourceCRN != b.SourceCRN {
			return a.SourceCRN < b.SourceCRN
		}
		if a.TargetCRN != b.TargetCRN {
			return a.TargetCRN < b.TargetCRN
		}
		return a.Relationship < b.Relationship
	})
	if len(providers) == 0 {
		snapshot.Provider = "unknown"
	} else if len(providers) == 1 {
		for provider := range providers {
			snapshot.Provider = provider
		}
	} else {
		snapshot.Provider = "multi"
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		return fmt.Errorf("encode snapshot: %w", err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, ".cloudslash", "state")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".latest-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, "latest.json"))
}
