// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/privacy"
)

// ObservationRef never conflates observations of the same CRN from different
// snapshots. Identity reconciliation is a separate, explicit assertion.
type ObservationRef struct {
	SnapshotDigest string `json:"snapshot_digest"`
	CRN            string `json:"crn"`
}

type EvidenceRef struct {
	SnapshotDigest string `json:"snapshot_digest"`
	EvidenceID     string `json:"evidence_id"`
}

// EvidenceLink is an assertion supplied by a connector or investigator. Even
// "observed" means source-asserted, not independently verified or causal.
// ObservedAt timestamps this assertion, not the lifetime of either endpoint.
type EvidenceLink struct {
	ID          string         `json:"id"`
	Source      ObservationRef `json:"source"`
	Target      ObservationRef `json:"target"`
	Kind        string         `json:"kind"`
	Basis       string         `json:"basis"` // observed or inferred
	Explanation string         `json:"explanation"`
	ObservedAt  string         `json:"observed_at"`
	Provenance  Provenance     `json:"provenance"`
	Evidence    []EvidenceRef  `json:"evidence"`
}

// CollectionInput composes existing snapshots without rewriting their digests,
// source identities, properties or schema. No display-name matching is used.
type CollectionInput struct {
	SchemaVersion string         `json:"schema_version"`
	Snapshots     []Snapshot     `json:"snapshots"`
	Links         []EvidenceLink `json:"links"`
}

type Collection struct {
	SchemaVersion string         `json:"schema_version"`
	State         State          `json:"state"`
	Snapshots     []Snapshot     `json:"snapshots"`
	Links         []EvidenceLink `json:"links"`
	Digest        string         `json:"digest"`
}

// Compose validates every endpoint and evidence reference before publishing a
// collection. Input order does not change its digest. Returned data owns its
// mutable slices. A mixed success/failure collection remains explicitly partial.
func Compose(ctx context.Context, input CollectionInput) (Collection, error) {
	if err := ctx.Err(); err != nil {
		return Collection{}, err
	}
	if input.SchemaVersion != "1" {
		return Collection{}, errors.New("collection: unsupported schema version")
	}
	if len(input.Snapshots) < 1 || len(input.Snapshots) > 32 || len(input.Links) > 10000 {
		return Collection{}, errors.New("collection: requires 1..32 snapshots and at most 10000 links")
	}
	out := Collection{SchemaVersion: "1", State: Complete, Snapshots: make([]Snapshot, 0, len(input.Snapshots)), Links: make([]EvidenceLink, 0, len(input.Links))}
	observations := map[ObservationRef]bool{}
	evidence := map[EvidenceRef]bool{}
	snapshots := map[string]bool{}
	failed := 0
	for i, s := range input.Snapshots {
		if err := ValidateSnapshot(ctx, s); err != nil {
			return Collection{}, fmt.Errorf("collection: snapshot %d: %w", i, err)
		}
		if snapshots[s.Digest] {
			return Collection{}, errors.New("collection: duplicate snapshot")
		}
		snapshots[s.Digest] = true
		// Re-ingestion supplies a canonical deep copy without modifying schema 1.
		copy, err := ingest(ctx, Envelope{State: s.State, Provenance: s.Provenance, Resources: s.Resources, Relationships: s.Relationships, Evidence: s.Evidence, Diagnostics: s.Diagnostics}, s.CoreVersion)
		if err != nil {
			return Collection{}, err
		}
		out.Snapshots = append(out.Snapshots, copy)
		if s.State != Complete {
			out.State = Partial
		}
		if s.State == Failed {
			failed++
		}
		for _, r := range s.Resources {
			observations[ObservationRef{s.Digest, r.CRN}] = true
		}
		for _, e := range s.Evidence {
			evidence[EvidenceRef{s.Digest, e.ID}] = true
		}
	}
	if failed == len(input.Snapshots) {
		out.State = Failed
	}
	ids := map[string]bool{}
	for i, link := range input.Links {
		if err := ctx.Err(); err != nil {
			return Collection{}, err
		}
		if strings.TrimSpace(link.ID) == "" || strings.TrimSpace(link.Kind) == "" || strings.TrimSpace(link.Explanation) == "" {
			return Collection{}, fmt.Errorf("collection: link %d requires id, kind and explanation", i)
		}
		if ids[link.ID] {
			return Collection{}, fmt.Errorf("collection: duplicate link %d", i)
		}
		ids[link.ID] = true
		if link.Basis != "observed" && link.Basis != "inferred" {
			return Collection{}, fmt.Errorf("collection: link %d requires observed or inferred basis", i)
		}
		if !observations[link.Source] || !observations[link.Target] {
			return Collection{}, fmt.Errorf("collection: link %d has an unresolved endpoint", i)
		}
		if link.Provenance.PluginID == "" || link.Provenance.PluginVersion == "" || link.Provenance.Capability == "" {
			return Collection{}, fmt.Errorf("collection: link %d has incomplete provenance", i)
		}
		at, err := time.Parse(time.RFC3339Nano, link.ObservedAt)
		if err != nil || at.IsZero() {
			return Collection{}, fmt.Errorf("collection: link %d requires an assertion timestamp", i)
		}
		link.ObservedAt = at.UTC().Format(time.RFC3339Nano)
		if len(link.Evidence) == 0 {
			return Collection{}, fmt.Errorf("collection: link %d requires evidence", i)
		}
		link.Evidence = append([]EvidenceRef(nil), link.Evidence...)
		seen := map[EvidenceRef]bool{}
		for _, ref := range link.Evidence {
			if !evidence[ref] {
				return Collection{}, fmt.Errorf("collection: link %d has unresolved evidence", i)
			}
			if seen[ref] {
				return Collection{}, fmt.Errorf("collection: link %d has duplicate evidence", i)
			}
			seen[ref] = true
		}
		sort.Slice(link.Evidence, func(i, j int) bool {
			a, b := link.Evidence[i], link.Evidence[j]
			if a.SnapshotDigest != b.SnapshotDigest {
				return a.SnapshotDigest < b.SnapshotDigest
			}
			return a.EvidenceID < b.EvidenceID
		})
		raw, err := json.Marshal(link)
		if err != nil {
			return Collection{}, err
		}
		if err = privacy.ValidateJSON(raw); err != nil {
			return Collection{}, fmt.Errorf("collection: link %d contains non-public data: %w", i, err)
		}
		out.Links = append(out.Links, link)
	}
	sort.Slice(out.Snapshots, func(i, j int) bool { return out.Snapshots[i].Digest < out.Snapshots[j].Digest })
	sort.Slice(out.Links, func(i, j int) bool { return out.Links[i].ID < out.Links[j].ID })
	var err error
	out.Digest, err = digest(struct {
		SchemaVersion string
		State         State
		Snapshots     []Snapshot
		Links         []EvidenceLink
	}{out.SchemaVersion, out.State, out.Snapshots, out.Links})
	return out, err
}
