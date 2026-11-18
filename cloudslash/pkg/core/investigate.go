// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"context"
	"errors"
	"sort"
)

// Investigation is a bounded, read-only neighborhood of a validated snapshot.
// Relationships are source assertions, not proof of causality. Provenance is
// snapshot-scoped: this view does not invent per-edge evidence or confidence.
type Investigation struct {
	SchemaVersion  string         `json:"schema_version"`
	SnapshotDigest string         `json:"snapshot_digest"`
	AnalysisDigest string         `json:"analysis_digest"`
	RootCRN        string         `json:"root_crn"`
	State          State          `json:"state"`
	Provenance     Provenance     `json:"provenance"`
	Hops           int            `json:"hops"`
	LimitReached   bool           `json:"limit_reached"`
	Boundary       bool           `json:"boundary"`
	Resources      []Resource     `json:"resources"`
	Relationships  []Relationship `json:"relationships"`
	Findings       []Finding      `json:"findings"`
	Evidence       []Evidence     `json:"evidence"`
	Diagnostics    []string       `json:"diagnostics,omitempty"`
}

// Investigate traverses incoming and outgoing recorded edges, retaining their
// direction and kind. Ordering is deterministic; result values own their slices.
// Hops may be 0..4 and maxResources 1..500. Boundary reports omitted neighbors;
// LimitReached distinguishes a size limit from the requested hop boundary.
func (q Query) Investigate(ctx context.Context, root string, hops, maxResources int) (Investigation, error) {
	if hops < 0 || hops > 4 || maxResources < 1 || maxResources > 500 {
		return Investigation{}, errors.New("investigate: hops must be 0..4 and max resources 1..500")
	}
	if err := ValidateAnalysis(ctx, q.Snapshot, q.Analysis); err != nil {
		return Investigation{}, err
	}
	resources := make(map[string]Resource, len(q.Snapshot.Resources))
	for _, r := range q.Snapshot.Resources {
		resources[r.CRN] = r
	}
	if _, ok := resources[root]; !ok {
		return Investigation{}, errors.New("investigate: resource is absent from snapshot")
	}
	adjacent := make(map[string][]string)
	for _, edge := range q.Snapshot.Relationships {
		if err := ctx.Err(); err != nil {
			return Investigation{}, err
		}
		adjacent[edge.SourceCRN] = append(adjacent[edge.SourceCRN], edge.TargetCRN)
		adjacent[edge.TargetCRN] = append(adjacent[edge.TargetCRN], edge.SourceCRN)
	}
	for key := range adjacent {
		sort.Strings(adjacent[key])
	}
	out := Investigation{SchemaVersion: "1", SnapshotDigest: q.Snapshot.Digest, AnalysisDigest: q.Analysis.Digest,
		RootCRN: root, State: q.Snapshot.State, Provenance: q.Snapshot.Provenance, Hops: hops,
		Resources: []Resource{}, Relationships: []Relationship{}, Findings: []Finding{}, Evidence: []Evidence{},
		Diagnostics: append([]string(nil), q.Snapshot.Diagnostics...)}
	depths := map[string]int{root: 0}
	queue := []string{root}
	for i := 0; i < len(queue); i++ {
		if err := ctx.Err(); err != nil {
			return Investigation{}, err
		}
		current := queue[i]
		if depths[current] == hops {
			continue
		}
		for _, next := range adjacent[current] {
			if _, seen := depths[next]; seen {
				continue
			}
			if len(queue) == maxResources {
				out.LimitReached = true
				continue
			}
			depths[next] = depths[current] + 1
			queue = append(queue, next)
		}
	}
	refs := map[string]bool{}
	sort.Strings(queue)
	for _, id := range queue {
		if err := ctx.Err(); err != nil {
			return Investigation{}, err
		}
		r := resources[id]
		r.Properties = append([]byte(nil), r.Properties...)
		r.Evidence = append([]string(nil), r.Evidence...)
		out.Resources = append(out.Resources, r)
		for _, ref := range r.Evidence {
			refs[ref] = true
		}
		for _, next := range adjacent[id] {
			if _, ok := depths[next]; !ok {
				out.Boundary = true
			}
		}
	}
	for _, edge := range q.Snapshot.Relationships {
		_, a := depths[edge.SourceCRN]
		_, b := depths[edge.TargetCRN]
		if a && b {
			out.Relationships = append(out.Relationships, edge)
		}
	}
	for _, f := range q.Analysis.Findings {
		if err := ctx.Err(); err != nil {
			return Investigation{}, err
		}
		if _, ok := depths[f.CRN]; !ok {
			continue
		}
		f.Evidence = append([]string(nil), f.Evidence...)
		f.Action = cloneAction(f.Action)
		out.Findings = append(out.Findings, f)
		for _, ref := range f.Evidence {
			refs[ref] = true
		}
	}
	sort.Slice(out.Findings, func(i, j int) bool { return out.Findings[i].ID < out.Findings[j].ID })
	for _, e := range q.Snapshot.Evidence {
		if refs[e.ID] {
			e.Observation = append([]byte(nil), e.Observation...)
			out.Evidence = append(out.Evidence, e)
		}
	}
	return out, nil
}
