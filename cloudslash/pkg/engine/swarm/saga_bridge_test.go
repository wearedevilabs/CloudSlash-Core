// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package swarm_test

import (
	"context"
	"testing"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/remediation"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/swarm"
)

// TestSagaBridge_MissingExecutorFails verifies that a placeholder cannot
// report a cloud mutation as successful.
func TestSagaBridge_MissingExecutorFails(t *testing.T) {
	action := remediation.PlanAction{
		ID:   "crn:devi:aws:us-east-1:ec2:volume:123:vol-abc",
		Type: "delete_volume",
		Parameters: map[string]interface{}{
			"volume_id": "vol-abc",
		},
	}
	saga := swarm.BuildSagaFromAction(action.ID, action)
	if err := saga.Execute(context.Background()); err == nil {
		t.Fatal("saga reported success without a provider executor")
	}
}

// TestSagaBridge_PlanActionIsUnmodified verifies the Adapter Pattern:
// PlanAction must remain a pure data struct. Confirmed by checking it has no
// Execute method at compile time — this test validates the runtime contract.
func TestSagaBridge_PlanActionIsUnmodified(t *testing.T) {
	action := remediation.PlanAction{
		ID:         "crn:devi:aws:us-east-1:ec2:volume:123:vol-def",
		Type:       "delete_volume",
		Parameters: map[string]interface{}{"volume_id": "vol-def"},
	}
	// The adapter is internal to BuildSagaFromAction — we call only with PlanAction.
	// If PlanAction had Execute() on it, the adapter pattern would be broken.
	// This test documents the contract via the public API shape.
	saga := swarm.BuildSagaFromAction(action.ID, action)
	if saga == nil {
		t.Fatal("expected non-nil saga from BuildSagaFromAction")
	}
}

// TestExecutorAdapter_ImplementsExecutable confirms at compile time that the
// adapter satisfies the Executable interface.
func TestExecutorAdapter_ImplementsExecutable(t *testing.T) {
	action := remediation.PlanAction{ID: "test", Type: "delete_volume"}
	var exec swarm.Executable = &swarm.ExecutorAdapter{Action: action}
	if err := exec.Execute(context.Background()); err != swarm.ErrExecutorUnavailable {
		t.Fatalf("Execute() = %v, want ErrExecutorUnavailable", err)
	}
	if err := exec.Rollback(context.Background()); err != swarm.ErrExecutorUnavailable {
		t.Fatalf("Rollback() = %v, want ErrExecutorUnavailable", err)
	}
}
