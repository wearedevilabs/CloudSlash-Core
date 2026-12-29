// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package core holds the pure, versioned snapshot and analysis boundary.
// Acquisition, execution, notifications, persistence and presentation belong
// to adapters outside this package.
package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"sort"
	"strings"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/privacy"
	"github.com/DrSkyle/cloudslash/v2/pkg/version"
)

const SchemaVersion = "1"

type State string

const (
	Complete State = "complete"
	Partial  State = "partial"
	Failed   State = "failed"
	// Incomparable is a comparison result, never a snapshot collection state.
	Incomparable State = "incomparable"
)

// Provenance is supplied by the acquisition adapter, never inferred from a CRN.
type Provenance struct {
	PluginID          string `json:"plugin_id"`
	PluginVersion     string `json:"plugin_version"`
	PluginDigest      string `json:"plugin_digest,omitempty"`
	Capability        string `json:"capability"`
	CapabilityVersion string `json:"capability_version,omitempty"`
	ConnectionID      string `json:"connection_id,omitempty"`
}

type Resource struct {
	CRN        string          `json:"crn"`
	Properties json.RawMessage `json:"properties,omitempty"`
	Evidence   []string        `json:"evidence,omitempty"`
}

type Relationship struct {
	SourceCRN string `json:"source_crn"`
	TargetCRN string `json:"target_crn"`
	Kind      string `json:"kind"`
}

type Evidence struct {
	ID          string          `json:"id"`
	Source      string          `json:"source"`
	Observation json.RawMessage `json:"observation,omitempty"`
}

// Envelope is untrusted input from any read-only scanner or importer.
type Envelope struct {
	State         State          `json:"state"`
	Provenance    Provenance     `json:"provenance"`
	Resources     []Resource     `json:"resources"`
	Relationships []Relationship `json:"relationships"`
	Evidence      []Evidence     `json:"evidence"`
	Diagnostics   []string       `json:"diagnostics,omitempty"`
}

// Snapshot contains canonical, sorted data and its content digest.
type Snapshot struct {
	SchemaVersion string         `json:"schema_version"`
	CoreVersion   string         `json:"core_version"`
	State         State          `json:"state"`
	Provenance    Provenance     `json:"provenance"`
	Resources     []Resource     `json:"resources"`
	Relationships []Relationship `json:"relationships"`
	Evidence      []Evidence     `json:"evidence"`
	Diagnostics   []string       `json:"diagnostics,omitempty"`
	Digest        string         `json:"digest"`
}

func canonicalJSON(raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var value any
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return nil, errors.New("multiple JSON values")
		}
		return nil, err
	}
	return json.Marshal(value)
}

func digest(v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// Ingest validates all identities and relationships before producing a
// snapshot. It never repairs malformed IDs or drops bad edges silently.
func Ingest(ctx context.Context, input Envelope) (Snapshot, error) {
	return ingest(ctx, input, version.Current)
}

func ingest(ctx context.Context, input Envelope, coreVersion string) (Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	if input.State != Complete && input.State != Partial && input.State != Failed {
		return Snapshot{}, errors.New("ingest: invalid state")
	}
	if input.Provenance.PluginID == "" || input.Provenance.PluginVersion == "" || input.Provenance.Capability == "" {
		return Snapshot{}, errors.New("ingest: incomplete provenance")
	}
	out := Snapshot{
		SchemaVersion: SchemaVersion, CoreVersion: coreVersion,
		State: input.State, Provenance: input.Provenance,
		Resources:     make([]Resource, len(input.Resources)),
		Relationships: make([]Relationship, len(input.Relationships)),
		Evidence:      make([]Evidence, len(input.Evidence)),
		Diagnostics:   append([]string(nil), input.Diagnostics...),
	}
	ids := make(map[string]struct{}, len(input.Resources))
	evidenceIDs := make(map[string]struct{}, len(input.Evidence))
	for i, item := range input.Evidence {
		if err := ctx.Err(); err != nil {
			return Snapshot{}, err
		}
		if item.ID == "" || item.Source == "" {
			return Snapshot{}, fmt.Errorf("ingest: evidence %d lacks id or source", i)
		}
		if _, exists := evidenceIDs[item.ID]; exists {
			return Snapshot{}, fmt.Errorf("ingest: duplicate evidence %q", item.ID)
		}
		evidenceIDs[item.ID] = struct{}{}
		canonical, err := canonicalJSON(item.Observation)
		if err != nil {
			return Snapshot{}, fmt.Errorf("ingest: evidence %q: %w", item.ID, err)
		}
		if err := privacy.ValidateJSON(canonical); err != nil {
			return Snapshot{}, fmt.Errorf("ingest: evidence %d contains non-public data: %w", i, err)
		}
		item.Observation = canonical
		out.Evidence[i] = item
	}
	for i, item := range input.Resources {
		if err := ctx.Err(); err != nil {
			return Snapshot{}, err
		}
		if _, err := crn.Parse(item.CRN); err != nil {
			return Snapshot{}, fmt.Errorf("ingest: resource %d: %w", i, err)
		}
		if _, exists := ids[item.CRN]; exists {
			return Snapshot{}, fmt.Errorf("ingest: duplicate resource %q", item.CRN)
		}
		ids[item.CRN] = struct{}{}
		canonical, err := canonicalJSON(item.Properties)
		if err != nil {
			return Snapshot{}, fmt.Errorf("ingest: properties for %q: %w", item.CRN, err)
		}
		if len(canonical) > 0 && (canonical[0] != '{' || canonical[len(canonical)-1] != '}') {
			return Snapshot{}, fmt.Errorf("ingest: properties for resource %d must be an object", i)
		}
		if err := privacy.ValidateJSON(canonical); err != nil {
			return Snapshot{}, fmt.Errorf("ingest: resource %d contains non-public data: %w", i, err)
		}
		item.Properties = canonical
		item.Evidence = append([]string(nil), item.Evidence...)
		sort.Strings(item.Evidence)
		for _, ref := range item.Evidence {
			if _, ok := evidenceIDs[ref]; !ok {
				return Snapshot{}, fmt.Errorf("ingest: missing evidence %q for %q", ref, item.CRN)
			}
		}
		out.Resources[i] = item
	}
	edges := make(map[Relationship]struct{}, len(input.Relationships))
	for i, edge := range input.Relationships {
		if err := ctx.Err(); err != nil {
			return Snapshot{}, err
		}
		if _, err := crn.Parse(edge.SourceCRN); err != nil {
			return Snapshot{}, fmt.Errorf("ingest: relationship %d source: %w", i, err)
		}
		if _, err := crn.Parse(edge.TargetCRN); err != nil {
			return Snapshot{}, fmt.Errorf("ingest: relationship %d target: %w", i, err)
		}
		if _, ok := ids[edge.SourceCRN]; !ok {
			return Snapshot{}, fmt.Errorf("ingest: relationship %d has missing source", i)
		}
		if _, ok := ids[edge.TargetCRN]; !ok {
			return Snapshot{}, fmt.Errorf("ingest: relationship %d has missing target", i)
		}
		if edge.Kind == "" {
			return Snapshot{}, fmt.Errorf("ingest: relationship %d lacks kind", i)
		}
		if _, duplicate := edges[edge]; duplicate {
			return Snapshot{}, fmt.Errorf("ingest: duplicate relationship %d", i)
		}
		edges[edge] = struct{}{}
		out.Relationships[i] = edge
	}
	sort.Slice(out.Resources, func(i, j int) bool { return out.Resources[i].CRN < out.Resources[j].CRN })
	sort.Slice(out.Relationships, func(i, j int) bool {
		a, b := out.Relationships[i], out.Relationships[j]
		if a.SourceCRN != b.SourceCRN {
			return a.SourceCRN < b.SourceCRN
		}
		if a.TargetCRN != b.TargetCRN {
			return a.TargetCRN < b.TargetCRN
		}
		return a.Kind < b.Kind
	})
	sort.Slice(out.Evidence, func(i, j int) bool { return out.Evidence[i].ID < out.Evidence[j].ID })
	for i, diagnostic := range out.Diagnostics {
		if err := privacy.ValidateText(diagnostic); err != nil {
			return Snapshot{}, fmt.Errorf("ingest: diagnostic %d contains non-public data: %w", i, err)
		}
	}
	sort.Strings(out.Diagnostics)
	var err error
	out.Digest, err = digest(struct {
		SchemaVersion string
		CoreVersion   string
		State         State
		Provenance    Provenance
		Resources     []Resource
		Relationships []Relationship
		Evidence      []Evidence
		Diagnostics   []string
	}{out.SchemaVersion, out.CoreVersion, out.State, out.Provenance, out.Resources, out.Relationships, out.Evidence, out.Diagnostics})
	return out, err
}

// ValidateSnapshot rejects modified, noncanonical, or broken persisted input.
// Re-ingestion uses the recorded core version so older snapshots remain
// verifiable after the worker has been upgraded.
func ValidateSnapshot(ctx context.Context, snapshot Snapshot) error {
	if snapshot.SchemaVersion != SchemaVersion || snapshot.CoreVersion == "" || snapshot.Digest == "" {
		return errors.New("snapshot: missing version or digest")
	}
	rebuilt, err := ingest(ctx, Envelope{
		State: snapshot.State, Provenance: snapshot.Provenance,
		Resources: snapshot.Resources, Relationships: snapshot.Relationships,
		Evidence: snapshot.Evidence, Diagnostics: snapshot.Diagnostics,
	}, snapshot.CoreVersion)
	if err != nil {
		return fmt.Errorf("snapshot: invalid content: %w", err)
	}
	if !reflect.DeepEqual(rebuilt, snapshot) {
		return errors.New("snapshot: noncanonical or modified content")
	}
	return nil
}
