// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/capsule"
)

func TestMode6RollbackCapsulesSingleAndWholePlanDemo(t *testing.T) {
	d := NewDashboard()
	d.w = 120
	d.h = 36
	d.demoMode = true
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

	// Single-resource revert with 'u'
	m1, _ := d.Update(tea.KeyPressMsg{Code: 'u', Text: "u"})
	d1 := m1.(Dashboard)
	if !d1.sauCapsules[0].Reverted || d1.sauCapsules[1].Reverted {
		t.Fatalf("expected only first capsule reverted after [u], got %+v", d1.sauCapsules)
	}

	// Whole-plan LIFO revert with 'v' reverts remaining capsule in plan-oops
	m2, _ := d1.Update(tea.KeyPressMsg{Code: 'v', Text: "v"})
	d2 := m2.(Dashboard)
	if !d2.sauCapsules[0].Reverted || !d2.sauCapsules[1].Reverted {
		t.Fatalf("expected all capsules in plan-oops reverted after [v], got %+v", d2.sauCapsules)
	}
}
