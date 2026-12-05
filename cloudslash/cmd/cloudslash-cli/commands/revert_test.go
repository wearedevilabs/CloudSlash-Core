// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"context"
	"testing"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/capsule"
)

func TestExecuteCapsulesRollbackLIFOAndSnapshotForwarding(t *testing.T) {
	store, err := capsule.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	base := time.Now().UTC()
	executed := []capsule.Capsule{
		{
			ID:             "cap_a",
			PlanID:         "plan-oops-1",
			Seq:            1,
			CRN:            "crn:devi:generic:r1:a1:compute:node:n1",
			Provider:       "generic",
			Action:         "stop",
			RollbackAction: "restore",
			Snapshot:       map[string]string{"previous_state": "running"},
			ExecutedAt:     base,
		},
		{
			ID:             "cap_b",
			PlanID:         "plan-oops-1",
			Seq:            2,
			CRN:            "crn:devi:generic:r1:a1:storage:vol:v1",
			Provider:       "generic",
			Action:         "delete",
			RollbackAction: "rollback",
			Snapshot:       map[string]string{"snapshot_id": "snap-xyz"},
			ExecutedAt:     base.Add(time.Second),
		},
	}
	for _, c := range executed {
		if err := store.Save(c); err != nil {
			t.Fatal(err)
		}
	}

	orig := pluginRollbackCaller
	defer func() { pluginRollbackCaller = orig }()

	type call struct {
		crn      string
		verb     string
		snapshot map[string]string
	}
	var calls []call
	pluginRollbackCaller = func(_ context.Context, crnStr, verb string, props map[string]string, _, _ bool) (bool, string, map[string]string, error) {
		calls = append(calls, call{crn: crnStr, verb: verb, snapshot: props})
		return true, "", nil, nil
	}

	if err := executeCapsulesRollback(context.Background(), executed, store, nil, false, false); err != nil {
		t.Fatalf("executeCapsulesRollback failed: %v", err)
	}
	if len(calls) != 2 {
		t.Fatalf("expected 2 rollback calls, got %d", len(calls))
	}
	// Must be strict LIFO: cap_b (vol) first, then cap_a (node)
	if calls[0].crn != executed[1].CRN || calls[0].verb != "rollback" || calls[0].snapshot["snapshot_id"] != "snap-xyz" {
		t.Fatalf("first LIFO rollback wrong: %+v", calls[0])
	}
	if calls[1].crn != executed[0].CRN || calls[1].verb != "restore" || calls[1].snapshot["previous_state"] != "running" {
		t.Fatalf("second LIFO rollback wrong: %+v", calls[1])
	}

	// Both must now be marked reverted (idempotency — zero pending left)
	pending, err := store.PendingForPlan("plan-oops-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 0 {
		t.Fatalf("expected 0 pending capsules after rollback, got %d", len(pending))
	}
}
