// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package capsule

import (
	"testing"
	"time"
)

func TestCapsuleStoreSingleAndWholePlanLIFORollback(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	base := time.Now().UTC().Add(-2 * time.Minute)
	caps := []Capsule{
		{
			ID:         "cap_1",
			PlanID:     "plan-deploy-oops",
			Seq:        1,
			CRN:        "crn:devi:anycloud:region1:acct1:compute:vm:vm-1",
			Provider:   "anycloud",
			Action:     "stop",
			Snapshot:   map[string]string{"previous_state": "running"},
			ExecutedAt: base,
		},
		{
			ID:         "cap_2",
			PlanID:     "plan-deploy-oops",
			Seq:        2,
			CRN:        "crn:devi:anycloud:region1:acct1:storage:vol:vol-1",
			Provider:   "anycloud",
			Action:     "delete",
			Snapshot:   map[string]string{"snapshot_id": "snap-999"},
			ExecutedAt: base.Add(time.Second),
		},
		{
			ID:         "cap_3",
			PlanID:     "plan-deploy-oops",
			Seq:        3,
			CRN:        "crn:devi:othercloud:eu:acct2:db:instance:db-1",
			Provider:   "othercloud",
			Action:     "stop",
			Snapshot:   map[string]string{"previous_status": "available"},
			ExecutedAt: base.Add(2 * time.Second),
		},
	}
	for _, c := range caps {
		if err := store.Save(c); err != nil {
			t.Fatal(err)
		}
	}

	// Whole-plan rollback MUST come out in strict reverse LIFO order: 3 -> 2 -> 1
	planCaps, err := store.PendingForPlan("plan-deploy-oops")
	if err != nil {
		t.Fatal(err)
	}
	if len(planCaps) != 3 {
		t.Fatalf("expected 3 pending capsules, got %d", len(planCaps))
	}
	if planCaps[0].ID != "cap_3" || planCaps[1].ID != "cap_2" || planCaps[2].ID != "cap_1" {
		t.Fatalf("expected LIFO order cap_3,cap_2,cap_1; got %s,%s,%s", planCaps[0].ID, planCaps[1].ID, planCaps[2].ID)
	}

	// Single-resource rollback lookup
	single, err := store.LatestPendingForCRN("crn:devi:anycloud:region1:acct1:storage:vol:vol-1")
	if err != nil || single == nil {
		t.Fatalf("expected capsule for vol-1, got %v err=%v", single, err)
	}
	if single.Snapshot["snapshot_id"] != "snap-999" {
		t.Fatalf("snapshot not preserved: %+v", single.Snapshot)
	}

	// Mark one reverted -> excluded from subsequent pending queries
	if err := store.MarkReverted("cap_2", "restored"); err != nil {
		t.Fatal(err)
	}
	remaining, err := store.PendingForPlan("plan-deploy-oops")
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 2 || remaining[0].ID != "cap_3" || remaining[1].ID != "cap_1" {
		t.Fatalf("unexpected remaining plan capsules: %+v", remaining)
	}
}
