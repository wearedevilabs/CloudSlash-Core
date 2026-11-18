// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	tea "github.com/charmbracelet/bubbletea"
	"testing"
)

func TestDetailActionShortcutRequiresConfirmation(t *testing.T) {
	d := Dashboard{mode: ModeDetail, selected: &NodeRow{ID: "crn:devi:aws:us-east-1:ec2:instance:123:i-1"}, detailActions: []Action{{ID: "delete", Dangerous: true}}}
	model, cmd := d.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'1'}})
	next := model.(Dashboard)
	if next.mode != ModeDetail || next.subView != "confirmAction" || next.pendingAction == nil || next.pendingAction.ID != "delete" {
		t.Fatalf("action shortcut switched view or lost action: %+v", next)
	}
	if cmd != nil {
		t.Fatal("action executed before confirmation")
	}
	model, _ = next.Update(tea.KeyMsg{Type: tea.KeyEsc})
	next = model.(Dashboard)
	if next.subView != "" || next.pendingAction != nil {
		t.Fatal("confirmation cannot be cancelled")
	}
}

func TestStaleDetailDoesNotSupplyActionsForAnotherResource(t *testing.T) {
	d := Dashboard{selected: &NodeRow{ID: "current"}, detailLoading: true}
	model, _ := d.Update(detailLoadedMsg{resourceID: "old", actions: []Action{{ID: "delete"}}})
	next := model.(Dashboard)
	if len(next.detailActions) != 0 || !next.detailLoading {
		t.Fatal("old detail replaced current resource actions")
	}
}
