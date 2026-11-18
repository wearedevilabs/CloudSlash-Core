// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package core

import (
	"context"
	"errors"
	"sort"
)

// Change is a verified observation between two immutable snapshots.
type Change struct {
	CRN    string `json:"crn"`
	Kind   string `json:"kind"` // added, removed, changed, unchanged
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
}

// RelationshipChange reports observed topology independently of resource
// properties. Missing edges in a partial scan are never reported as removed.
type RelationshipChange struct {
	SourceCRN string `json:"source_crn"`
	TargetCRN string `json:"target_crn"`
	Kind      string `json:"kind"`
	Change    string `json:"change"` // added, removed, unchanged
}

type Comparison struct {
	SchemaVersion string               `json:"schema_version"`
	BeforeDigest  string               `json:"before_digest"`
	AfterDigest   string               `json:"after_digest"`
	State         State                `json:"state"`
	Reason        string               `json:"reason,omitempty"`
	Changes       []Change             `json:"changes"`
	Relationships []RelationshipChange `json:"relationships"`
	Digest        string               `json:"digest"`
}

// Compare reports observed graph changes. Partial or failed verification
// cannot prove that a missing resource was removed. A changed collection
// scope yields an incomparable result with no graph changes.
func Compare(ctx context.Context, before, after Snapshot) (Comparison, error) {
	if err := ctx.Err(); err != nil {
		return Comparison{}, err
	}
	if err := ValidateSnapshot(ctx, before); err != nil {
		return Comparison{}, err
	}
	if err := ValidateSnapshot(ctx, after); err != nil {
		return Comparison{}, err
	}
	if before.Digest == "" || after.Digest == "" {
		return Comparison{}, errors.New("compare: snapshots require digests")
	}
	out := Comparison{SchemaVersion: "2", BeforeDigest: before.Digest, AfterDigest: after.Digest,
		State: after.State, Changes: make([]Change, 0), Relationships: make([]RelationshipChange, 0)}
	if before.Provenance != after.Provenance || before.CoreVersion != after.CoreVersion {
		out.State, out.Reason = Incomparable, "collection_scope_changed"
		return finishComparison(out)
	}
	if before.State != Complete && out.State == Complete {
		out.State, out.Reason = Partial, "baseline_incomplete"
	}
	prior := make(map[string]Resource, len(before.Resources))
	current := make(map[string]Resource, len(after.Resources))
	for _, r := range before.Resources {
		prior[r.CRN] = r
	}
	for _, r := range after.Resources {
		current[r.CRN] = r
	}
	keys := make(map[string]struct{}, len(prior)+len(current))
	for key := range prior {
		keys[key] = struct{}{}
	}
	for key := range current {
		keys[key] = struct{}{}
	}
	for key := range keys {
		if err := ctx.Err(); err != nil {
			return Comparison{}, err
		}
		a, hadBefore := prior[key]
		b, hasAfter := current[key]
		change := Change{CRN: key}
		if hadBefore {
			sum, err := digest(a.Properties)
			if err != nil {
				return Comparison{}, err
			}
			change.Before = sum
		}
		if hasAfter {
			sum, err := digest(b.Properties)
			if err != nil {
				return Comparison{}, err
			}
			change.After = sum
		}
		switch {
		case !hadBefore:
			if before.State != Complete {
				continue
			}
			change.Kind = "added"
		case !hasAfter:
			if after.State != Complete {
				continue
			}
			change.Kind = "removed"
		case change.Before != change.After:
			change.Kind = "changed"
		default:
			change.Kind = "unchanged"
		}
		out.Changes = append(out.Changes, change)
	}
	sort.Slice(out.Changes, func(i, j int) bool { return out.Changes[i].CRN < out.Changes[j].CRN })
	priorEdges := make(map[Relationship]struct{}, len(before.Relationships))
	currentEdges := make(map[Relationship]struct{}, len(after.Relationships))
	for _, edge := range before.Relationships {
		priorEdges[edge] = struct{}{}
	}
	for _, edge := range after.Relationships {
		currentEdges[edge] = struct{}{}
	}
	allEdges := make(map[Relationship]struct{}, len(priorEdges)+len(currentEdges))
	for edge := range priorEdges {
		allEdges[edge] = struct{}{}
	}
	for edge := range currentEdges {
		allEdges[edge] = struct{}{}
	}
	for edge := range allEdges {
		if err := ctx.Err(); err != nil {
			return Comparison{}, err
		}
		_, hadBefore := priorEdges[edge]
		_, hasAfter := currentEdges[edge]
		change := RelationshipChange{SourceCRN: edge.SourceCRN, TargetCRN: edge.TargetCRN, Kind: edge.Kind}
		switch {
		case !hadBefore:
			if before.State != Complete {
				continue
			}
			change.Change = "added"
		case !hasAfter:
			if after.State != Complete {
				continue
			}
			change.Change = "removed"
		default:
			change.Change = "unchanged"
		}
		out.Relationships = append(out.Relationships, change)
	}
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
	return finishComparison(out)
}

func finishComparison(out Comparison) (Comparison, error) {
	var err error
	out.Digest, err = digest(struct {
		SchemaVersion, BeforeDigest, AfterDigest string
		State                                    State
		Changes                                  []Change
		Relationships                            []RelationshipChange
		Reason                                   string `json:"reason,omitempty"`
	}{out.SchemaVersion, out.BeforeDigest, out.AfterDigest, out.State, out.Changes, out.Relationships, out.Reason})
	return out, err
}
