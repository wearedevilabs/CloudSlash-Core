// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
)

const ExecutablePlanSchemaVersion = "2"

// ExecutionSpec binds reviewed operation semantics to the exact normalized
// resource properties observed in the source snapshot. The local adapter
// must still perform a fresh observation and prepare real compensation.
type ExecutionSpec struct {
	AdapterID         string          `json:"adapter_id"`
	Operation         string          `json:"operation"`
	Version           string          `json:"version"`
	Parameters        json.RawMessage `json:"parameters"`
	CompensationKind  string          `json:"compensation_kind"`
	ObservationDigest string          `json:"observation_digest"`
}

type PlanAction struct {
	FindingID    string         `json:"finding_id"`
	CRN          string         `json:"crn"`
	Kind         string         `json:"kind"`
	Precondition string         `json:"precondition"`
	RollbackKind string         `json:"rollback_kind"`
	Execution    *ExecutionSpec `json:"execution,omitempty"`
}

// Plan is a deterministic compilation result. Signing and authorization
// occur after compilation and bind this digest to an organization and expiry.
type Plan struct {
	SchemaVersion  string       `json:"schema_version"`
	OrganizationID string       `json:"organization_id"`
	SnapshotDigest string       `json:"snapshot_digest"`
	AnalysisDigest string       `json:"analysis_digest"`
	CoreVersion    string       `json:"core_version"`
	ProfileDigest  string       `json:"profile_digest"`
	Actions        []PlanAction `json:"actions"`
	Digest         string       `json:"digest"`
}

// CompilePlan accepts finding IDs only. Action kinds and targets are copied
// from core findings derived from the immutable source snapshot.
func CompilePlan(ctx context.Context, organizationID string, snapshot Snapshot, analysis Analysis, selected []string) (Plan, error) {
	return compilePlan(ctx, organizationID, snapshot, analysis, selected, false)
}

// CompileExecutablePlan is reserved for reviewed action-bearing policy data.
// Informational organization profiles cannot produce its required contracts.
func CompileExecutablePlan(ctx context.Context, organizationID string, snapshot Snapshot, analysis Analysis, selected []string) (Plan, error) {
	return compilePlan(ctx, organizationID, snapshot, analysis, selected, true)
}

func compilePlan(ctx context.Context, organizationID string, snapshot Snapshot, analysis Analysis, selected []string, executable bool) (Plan, error) {
	if err := ctx.Err(); err != nil {
		return Plan{}, err
	}
	if err := ValidateAnalysis(ctx, snapshot, analysis); err != nil {
		return Plan{}, fmt.Errorf("plan: %w", err)
	}
	if snapshot.State != Complete {
		return Plan{}, errors.New("plan: complete scan required for actions")
	}
	if organizationID == "" || snapshot.Digest == "" || analysis.Digest == "" ||
		analysis.InputDigest != snapshot.Digest || analysis.CoreVersion != snapshot.CoreVersion {
		return Plan{}, errors.New("plan: invalid source binding")
	}
	if len(selected) == 0 {
		return Plan{}, errors.New("plan: no selected findings")
	}
	if executable && len(selected) > 100 {
		return Plan{}, errors.New("plan: executable plan exceeds 100 actions")
	}
	byID := make(map[string]Finding, len(analysis.Findings))
	resources := make(map[string]Resource, len(snapshot.Resources))
	for _, resource := range snapshot.Resources {
		resources[resource.CRN] = resource
	}
	for _, finding := range analysis.Findings {
		byID[finding.ID] = finding
	}
	seen := make(map[string]struct{}, len(selected))
	seenTargets := make(map[string]struct{}, len(selected))
	out := Plan{
		SchemaVersion: SchemaVersion, OrganizationID: organizationID,
		SnapshotDigest: snapshot.Digest, AnalysisDigest: analysis.Digest,
		CoreVersion: snapshot.CoreVersion, ProfileDigest: analysis.ProfileDigest,
		Actions: make([]PlanAction, 0, len(selected)),
	}
	if executable {
		out.SchemaVersion = ExecutablePlanSchemaVersion
	}
	for _, id := range selected {
		if err := ctx.Err(); err != nil {
			return Plan{}, err
		}
		if _, duplicate := seen[id]; duplicate {
			return Plan{}, fmt.Errorf("plan: duplicate finding %q", id)
		}
		seen[id] = struct{}{}
		finding, ok := byID[id]
		if !ok || finding.SnapshotDigest != snapshot.Digest || finding.ProfileDigest != analysis.ProfileDigest {
			return Plan{}, fmt.Errorf("plan: unknown or unbound finding %q", id)
		}
		if finding.Action == nil {
			return Plan{}, fmt.Errorf("plan: finding %q has no supported action", id)
		}
		action := PlanAction{
			FindingID: id, CRN: finding.CRN, Kind: finding.Action.Kind,
			Precondition: finding.Action.Precondition, RollbackKind: finding.Action.RollbackKind,
		}
		if executable {
			if _, exists := seenTargets[finding.CRN]; exists {
				return Plan{}, errors.New("plan: executable plan has multiple actions on one target")
			}
			seenTargets[finding.CRN] = struct{}{}
			if finding.Action.Execution == nil {
				return Plan{}, fmt.Errorf("plan: finding %q lacks an execution contract", id)
			}
			contract, err := canonicalExecutionContract(*finding.Action.Execution)
			if err != nil {
				return Plan{}, fmt.Errorf("plan: finding %q has invalid execution contract: %w", id, err)
			}
			if contract.Operation != finding.Action.Kind || contract.CompensationKind != finding.Action.RollbackKind {
				return Plan{}, fmt.Errorf("plan: finding %q has conflicting operation names", id)
			}
			observationDigest, err := digest(json.RawMessage(resources[finding.CRN].Properties))
			if err != nil {
				return Plan{}, err
			}
			action.Execution = &ExecutionSpec{AdapterID: contract.AdapterID, Operation: contract.Operation,
				Version: contract.Version, Parameters: contract.Parameters,
				CompensationKind: contract.CompensationKind, ObservationDigest: observationDigest}
		}
		out.Actions = append(out.Actions, action)
	}
	sort.Slice(out.Actions, func(i, j int) bool { return out.Actions[i].FindingID < out.Actions[j].FindingID })
	var err error
	out.Digest, err = digest(struct {
		SchemaVersion, OrganizationID, SnapshotDigest, AnalysisDigest, CoreVersion, ProfileDigest string
		Actions                                                                                   []PlanAction
	}{out.SchemaVersion, out.OrganizationID, out.SnapshotDigest, out.AnalysisDigest, out.CoreVersion, out.ProfileDigest, out.Actions})
	return out, err
}

func canonicalExecutionContract(input ExecutionContract) (ExecutionContract, error) {
	if !sourceIdentifier.MatchString(input.AdapterID) || !sourceIdentifier.MatchString(input.Operation) ||
		!sourceIdentifier.MatchString(input.Version) || !sourceIdentifier.MatchString(input.CompensationKind) ||
		len(input.Parameters) == 0 || len(input.Parameters) > 4096 {
		return ExecutionContract{}, errors.New("incomplete or oversized execution contract")
	}
	parameters, err := canonicalJSON(input.Parameters)
	if err != nil || len(parameters) == 0 || parameters[0] != '{' {
		return ExecutionContract{}, errors.New("execution parameters must be a JSON object")
	}
	input.Parameters = parameters
	return input, nil
}
