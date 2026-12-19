// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/capsule"
)

func TestMode6RollbackCapsulesPanelRenders(t *testing.T) {
	d := NewDashboard()
	d.w = 120
	d.h = 36
	d.mode = ModeLedger
	d.ledgerSection = 3 // [D] Rollback Capsules

	now := time.Now().UTC()
	d.sauCapsules = []capsule.Capsule{
		{
			ID:             "cap_2",
			PlanID:         "plan-oops",
			Seq:            2,
			CRN:            "crn:devi:generic:r1:storage:vol:acct:vol-2",
			Provider:       "generic",
			Action:         "delete",
			RollbackAction: "rollback",
			Snapshot:       map[string]string{"snapshot_id": "snap-2"},
			ExecutedAt:     now,
		},
		{
			ID:             "cap_1",
			PlanID:         "plan-oops",
			Seq:            1,
			CRN:            "crn:devi:generic:r1:compute:vm:acct:vm-1",
			Provider:       "generic",
			Action:         "stop",
			RollbackAction: "restore",
			Snapshot:       map[string]string{"previous_state": "running"},
			ExecutedAt:     now.Add(-time.Second),
		},
	}

	out := d.renderMode6(30)
	if !strings.Contains(out, "ROLLBACK CAPSULES") || !strings.Contains(out, "REVERSIBLE") || !strings.Contains(out, "snapshot_id") {
		t.Fatalf("expected rollback capsule panel & snapshot keys in Mode 6 [D], got:\n%s", out)
	}
}
