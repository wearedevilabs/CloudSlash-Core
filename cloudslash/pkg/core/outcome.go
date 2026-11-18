// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package core

import (
	"context"
	"errors"
	"reflect"
	"sort"
)

// OutcomeState describes the strength of the post-run observation. A graph
// change alone never proves that an action succeeded or saved money.
type OutcomeState string

const (
	OutcomeVerified     OutcomeState = "verified"
	OutcomeIncomplete   OutcomeState = "incomplete"
	OutcomeFailed       OutcomeState = "failed"
	OutcomeIncomparable OutcomeState = "incomparable"
)

// TargetObservation ties a planned action to an observed resource difference.
// Unobserved means the verification scan did not cover the target.
type TargetObservation struct {
	FindingID string `json:"finding_id"`
	CRN       string `json:"crn"`
	Change    string `json:"change"` // added, removed, changed, unchanged, unobserved
}

// FindingDelta is present only when both analyses used the same profile and
// dependency versions and the verification scan completed.
type FindingDelta struct {
	Resolved   []string `json:"resolved"`
	Introduced []string `json:"introduced"`
	Remaining  []string `json:"remaining"`
}

// Outcome is a deterministic, provider-neutral observation of a planned run.
// Execution evidence and realized billing data are separate inputs to a later
// decision about success; this result never invents either of them.
type Outcome struct {
	SchemaVersion        string              `json:"schema_version"`
	PlanDigest           string              `json:"plan_digest"`
	BeforeSnapshotDigest string              `json:"before_snapshot_digest"`
	AfterSnapshotDigest  string              `json:"after_snapshot_digest"`
	BeforeAnalysisDigest string              `json:"before_analysis_digest"`
	AfterAnalysisDigest  string              `json:"after_analysis_digest"`
	State                OutcomeState        `json:"state"`
	Reason               string              `json:"reason,omitempty"`
	Graph                *Comparison         `json:"graph,omitempty"`
	Targets              []TargetObservation `json:"targets"`
	Findings             *FindingDelta       `json:"findings,omitempty"`
	Digest               string              `json:"digest"`
}

// VerifyOutcome validates every immutable input and reports only observations
// justified by matching collection scope and analysis configuration.
func VerifyOutcome(ctx context.Context, plan Plan, before Snapshot, beforeAnalysis Analysis, after Snapshot, afterAnalysis Analysis) (Outcome, error) {
	if err := ctx.Err(); err != nil {
		return Outcome{}, err
	}
	if err := ValidateAnalysis(ctx, before, beforeAnalysis); err != nil {
		return Outcome{}, err
	}
	if err := ValidateAnalysis(ctx, after, afterAnalysis); err != nil {
		return Outcome{}, err
	}
	if before.State != Complete || plan.OrganizationID == "" || len(plan.Actions) == 0 {
		return Outcome{}, errors.New("outcome: complete planned source required")
	}
	selected := make([]string, len(plan.Actions))
	for i, action := range plan.Actions {
		selected[i] = action.FindingID
	}
	compile := CompilePlan
	if plan.SchemaVersion == ExecutablePlanSchemaVersion {
		compile = CompileExecutablePlan
	}
	recompiled, err := compile(ctx, plan.OrganizationID, before, beforeAnalysis, selected)
	if err != nil || !reflect.DeepEqual(recompiled, plan) {
		return Outcome{}, errors.New("outcome: plan does not match source findings")
	}
	out := Outcome{
		SchemaVersion: SchemaVersion, PlanDigest: plan.Digest,
		BeforeSnapshotDigest: before.Digest, AfterSnapshotDigest: after.Digest,
		BeforeAnalysisDigest: beforeAnalysis.Digest, AfterAnalysisDigest: afterAnalysis.Digest,
		Targets: make([]TargetObservation, 0, len(plan.Actions)),
	}
	if before.Provenance != after.Provenance || before.CoreVersion != after.CoreVersion {
		out.State, out.Reason = OutcomeIncomparable, "collection_scope_changed"
		return finishOutcome(out)
	}
	comparison, err := Compare(ctx, before, after)
	if err != nil {
		return Outcome{}, err
	}
	out.Graph = &comparison
	changes := make(map[string]string, len(comparison.Changes))
	for _, change := range comparison.Changes {
		changes[change.CRN] = change.Kind
	}
	for _, action := range plan.Actions {
		observed := changes[action.CRN]
		if observed == "" {
			observed = "unobserved"
		}
		out.Targets = append(out.Targets, TargetObservation{FindingID: action.FindingID, CRN: action.CRN, Change: observed})
	}
	switch after.State {
	case Failed:
		out.State, out.Reason = OutcomeFailed, "verification_scan_failed"
	case Partial:
		out.State, out.Reason = OutcomeIncomplete, "verification_scan_partial"
	case Complete:
		if beforeAnalysis.ProfileDigest != afterAnalysis.ProfileDigest ||
			!reflect.DeepEqual(beforeAnalysis.DependencyVersions, afterAnalysis.DependencyVersions) {
			out.State, out.Reason = OutcomeIncomparable, "analysis_profile_changed"
			break
		}
		out.State = OutcomeVerified
		prior := make(map[string]struct{}, len(beforeAnalysis.Findings))
		current := make(map[string]struct{}, len(afterAnalysis.Findings))
		for _, finding := range beforeAnalysis.Findings {
			prior[finding.ID] = struct{}{}
		}
		for _, finding := range afterAnalysis.Findings {
			current[finding.ID] = struct{}{}
		}
		delta := &FindingDelta{Resolved: []string{}, Introduced: []string{}, Remaining: []string{}}
		for id := range prior {
			if _, exists := current[id]; exists {
				delta.Remaining = append(delta.Remaining, id)
			} else {
				delta.Resolved = append(delta.Resolved, id)
			}
		}
		for id := range current {
			if _, exists := prior[id]; !exists {
				delta.Introduced = append(delta.Introduced, id)
			}
		}
		sort.Strings(delta.Resolved)
		sort.Strings(delta.Introduced)
		sort.Strings(delta.Remaining)
		out.Findings = delta
	default:
		return Outcome{}, errors.New("outcome: invalid verification state")
	}
	return finishOutcome(out)
}

func finishOutcome(out Outcome) (Outcome, error) {
	var err error
	out.Digest, err = digest(struct {
		SchemaVersion, PlanDigest, BeforeSnapshotDigest, AfterSnapshotDigest string
		BeforeAnalysisDigest, AfterAnalysisDigest, Reason                    string
		State                                                                OutcomeState
		Graph                                                                *Comparison
		Targets                                                              []TargetObservation
		Findings                                                             *FindingDelta
	}{out.SchemaVersion, out.PlanDigest, out.BeforeSnapshotDigest, out.AfterSnapshotDigest,
		out.BeforeAnalysisDigest, out.AfterAnalysisDigest, out.Reason, out.State,
		out.Graph, out.Targets, out.Findings})
	return out, err
}
