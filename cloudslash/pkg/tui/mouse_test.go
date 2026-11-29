// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestMouseKPIClicksAndWheelScroll(t *testing.T) {
	d := NewDashboardFromGraph(buildTestGraph(t))
	d.w, d.h = 124, 34

	// Click 3rd KPI card ("WASTE IDENTIFIED") at relY=1 (Y=4) -> switches to ModeWaste.
	m, _ := d.Update(tea.MouseMsg{
		X:      62,
		Y:      4,
		Button: tea.MouseButtonLeft,
		Action: tea.MouseActionPress,
	})
	next := m.(Dashboard)
	if next.mode != ModeWaste {
		t.Fatalf("expected ModeWaste after clicking waste KPI card, got mode %d", next.mode)
	}

	// Switch back to Overview and verify wheel down scrolls treeCursor.
	m, _ = next.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'1'}})
	next = m.(Dashboard)
	before := next.treeCursor
	m, _ = next.Update(tea.MouseMsg{
		X:      20,
		Y:      15,
		Button: tea.MouseButtonWheelDown,
		Action: tea.MouseActionPress,
	})
	next = m.(Dashboard)
	if len(next.visibleNodes) > 1 && next.treeCursor <= before {
		t.Fatalf("expected wheel down to advance treeCursor from %d, got %d", before, next.treeCursor)
	}
}

func TestCommandPaletteOpensFiltersAndExecutes(t *testing.T) {
	d := NewDashboardFromGraph(buildTestGraph(t))
	d.w, d.h = 124, 34

	// Press ':' to open command palette.
	m, _ := d.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{':'}})
	next := m.(Dashboard)
	if !next.paletteOpen {
		t.Fatal("expected paletteOpen=true after ':'")
	}
	if !strings.Contains(next.View(), "Command Palette") {
		t.Fatal("expected Command Palette modal to render")
	}

	// Type "carbon" and press Enter -> switches to ModeCarbon.
	for _, r := range "carbon" {
		m, _ = next.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		next = m.(Dashboard)
	}
	m, _ = next.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next = m.(Dashboard)
	if next.paletteOpen {
		t.Fatal("expected paletteOpen=false after Enter")
	}
	if next.mode != ModeCarbon {
		t.Fatalf("expected ModeCarbon after running palette command, got mode %d", next.mode)
	}
}
