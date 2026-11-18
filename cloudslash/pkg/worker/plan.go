// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package worker

import (
	"context"
	"errors"

	"github.com/DrSkyle/cloudslash/v2/pkg/core"
)

// PlanStore must enforce organization scope when resolving a snapshot ID.
// The worker revalidates returned content and digests before compilation.
type PlanStore interface {
	LoadAnalysis(context.Context, string, string) (core.Snapshot, core.Analysis, error)
}

type PlanCommand struct {
	OrganizationID string   `json:"organization_id"`
	SnapshotID     string   `json:"snapshot_id"`
	SnapshotDigest string   `json:"snapshot_digest"`
	AnalysisDigest string   `json:"analysis_digest"`
	FindingIDs     []string `json:"finding_ids"`
}

var ErrPlanSourceUnavailable = errors.New("worker: plan source unavailable")

// RunPlan compiles a candidate plan; it does not sign, authorize, or execute
// actions. Those boundaries belong to the control plane and local CLI.
func RunPlan(ctx context.Context, command PlanCommand, store PlanStore) (core.Plan, error) {
	if err := ctx.Err(); err != nil {
		return core.Plan{}, err
	}
	if store == nil || command.OrganizationID == "" || command.SnapshotID == "" ||
		command.SnapshotDigest == "" || command.AnalysisDigest == "" || len(command.FindingIDs) == 0 {
		return core.Plan{}, errors.New("worker: incomplete plan command")
	}
	snapshot, analysis, err := store.LoadAnalysis(ctx, command.OrganizationID, command.SnapshotID)
	if err != nil {
		if ctx.Err() != nil {
			return core.Plan{}, ctx.Err()
		}
		return core.Plan{}, ErrPlanSourceUnavailable
	}
	if snapshot.Digest != command.SnapshotDigest || analysis.Digest != command.AnalysisDigest {
		return core.Plan{}, errors.New("worker: plan input digest mismatch")
	}
	return core.CompilePlan(ctx, command.OrganizationID, snapshot, analysis, command.FindingIDs)
}
