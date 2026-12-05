// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestModeWasteSpaceMultiSelectAndPlan(t *testing.T) {
	d := NewDashboard()
	d.w = 120
	d.h = 36
	d.mode = ModeWaste
	rows := []NodeRow{
		{ID: "crn:devi:generic:r1:storage:vol:acct:v1", Name: "vol-1", Prov: "generic", Service: "storage", Rtype: "vol", Cost: 12, Verdict: "DELETE", Props: map[string]interface{}{"is_waste": true}},
		{ID: "crn:devi:generic:r1:net:ip:acct:ip1", Name: "ip-1", Prov: "generic", Service: "net", Rtype: "ip", Cost: 4, Verdict: "DELETE", Props: map[string]interface{}{"is_waste": true}},
	}
	d.display = rows

	// Press Spacebar ("space" in Bubble Tea v2) on row 0
	m1, _ := d.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	d1 := m1.(Dashboard)
	if !d1.isResourceStaged(rows[0].ID) || d1.isResourceStaged(rows[1].ID) {
		t.Fatalf("expected only row 0 staged after space, got plan=%+v", d1.localPlan)
	}

	// Press 'p' -> jumps to ModeLedger preserving only the 1 selected item
	m2, _ := d1.Update(tea.KeyPressMsg{Code: 'p', Text: "p"})
	d2 := m2.(Dashboard)
	if d2.mode != ModeLedger || d2.localPlan == nil || len(d2.localPlan.Actions) != 1 {
		t.Fatalf("expected ModeLedger with 1 selected action, got mode=%d plan=%+v", d2.mode, d2.localPlan)
	}

	// Go back to ModeWaste, press Space again to deselect row 0
	d2.mode = ModeWaste
	d2.cursor = 0
	m3, _ := d2.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	d3 := m3.(Dashboard)
	if d3.isResourceStaged(rows[0].ID) || d3.localPlan != nil {
		t.Fatalf("expected row 0 deselected and plan cleared, got %+v", d3.localPlan)
	}
}
