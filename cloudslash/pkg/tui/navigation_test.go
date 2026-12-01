package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func navigationFixture() Dashboard {
	d := NewDashboard()
	d.w, d.h = 100, 28
	d.parseNodes([]map[string]interface{}{
		{"id": "fixture:alpha", "name": "api/123q", "provider_type": "fixture", "service": "compute", "region": "local", "resource_type": "instance"},
		{"id": "fixture:beta", "name": "worker", "provider_type": "fixture", "service": "compute", "region": "local", "resource_type": "instance"},
	})
	return *d
}

func navKey(d Dashboard, key string) Dashboard {
	var msg tea.KeyPressMsg
	switch key {
	case "enter":
		msg = tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		msg = tea.KeyPressMsg{Code: tea.KeyEscape}
	case "backspace":
		msg = tea.KeyPressMsg{Code: tea.KeyBackspace}
	default:
		r := []rune(key)
		msg = tea.KeyPressMsg{Code: r[0], Text: key}
	}
	m, _ := d.Update(msg)
	return m.(Dashboard)
}

func TestFilterInspectReturn(t *testing.T) {
	d := navigationFixture()
	d = navKey(d, "/")
	if !d.searchActive || d.aiOpen {
		t.Fatal("/ must focus resource filter")
	}
	for _, r := range "api/123q" {
		d = navKey(d, string(r))
	}
	if d.searchQuery != "api/123q" || d.mode != ModeOverview || d.blocks != 0 {
		t.Fatalf("input leaked into shortcuts: query=%q mode=%d blocked=%d", d.searchQuery, d.mode, d.blocks)
	}
	d = navKey(d, "enter")
	for d.GetSelectedResource() == nil && d.treeCursor < len(d.visibleNodes)-1 {
		d = navKey(d, "j")
	}
	selected := d.GetSelectedResource()
	if selected == nil || selected.Name != "api/123q" {
		t.Fatal("filtered resource not reachable")
	}
	cursor := d.treeCursor
	d = navKey(d, "enter")
	if d.mode != ModeDetail || d.selected.ID != selected.ID {
		t.Fatal("Enter did not inspect selected resource")
	}
	d = navKey(d, "esc")
	if d.mode != ModeOverview || d.searchQuery != "api/123q" || d.treeCursor != cursor {
		t.Fatal("Back lost investigation context")
	}
	d = navKey(d, "esc")
	if d.searchQuery != "" {
		t.Fatal("second Escape should clear filter")
	}
}

func TestTreeCollapseFilterAndRestore(t *testing.T) {
	d := navigationFixture()
	if d.visibleNodes[0].Level != 0 {
		t.Fatal("tree must start with provider")
	}
	d = navKey(d, "enter")
	if len(d.visibleNodes) != 1 {
		t.Fatalf("collapsed provider has %d visible nodes", len(d.visibleNodes))
	}
	d.SetSearchQuery("worker")
	if len(d.visibleNodes) != 3 || d.visibleNodes[2].Resource.Name != "worker" {
		t.Fatal("filter must reveal matching ancestry")
	}
	d.SetSearchQuery("")
	if len(d.visibleNodes) != 1 {
		t.Fatal("filter changed saved expansion state")
	}
	d.SetSearchQuery("missing")
	if len(d.visibleNodes) != 0 || d.treeCursor != 0 || d.scrollOffset != 0 {
		t.Fatal("empty results must reset viewport safely")
	}
	if !strings.Contains(d.View().Content, "Filter:") {
		t.Fatal("missing filter indicator in empty-search view")
	}
}

func TestNavigationViewportSizes(t *testing.T) {
	for _, size := range [][2]int{{20, 8}, {40, 12}, {80, 24}, {160, 48}} {
		d := navigationFixture()
		m, _ := d.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		d = m.(Dashboard)
		for _, key := range []string{"/", "worker", "enter", "j", "j", "enter", "esc"} {
			d = navKey(d, key)
			view := d.View().Content
			if lipgloss.Width(view) > size[0] || lipgloss.Height(view) > size[1] {
				t.Fatalf("%dx%d overflow after %q: %dx%d", size[0], size[1], key, lipgloss.Width(view), lipgloss.Height(view))
			}
		}
	}
}

func TestAllTabsAreReachableByKeyboardAndMouse(t *testing.T) {
	d := navigationFixture()
	for _, mode := range []int{ModeOverview, ModeResources, ModeWaste, ModeCarbon, ModeTopology, ModeLedger, ModePlugins} {
		r := rune('0' + mode)
		m, _ := d.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		d = m.(Dashboard)
		if d.mode != mode {
			t.Fatalf("keyboard tab %d selected mode %d", mode, d.mode)
		}
	}

	m, _ := d.Update(tea.MouseClickMsg{
		Button: tea.MouseLeft,
		X:      20,
		Y:      0,
	})
	if next := m.(Dashboard); next.mode != ModeOverview {
		t.Fatalf("mouse tab click selected mode %d, want overview", next.mode)
	}
}

func TestEmptyTopologyAndLedgerDoNotOpenDeadActions(t *testing.T) {
	d := navigationFixture()
	d.mode = ModeTopology
	m, _ := d.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	next := m.(Dashboard)
	if next.subView != "" || !strings.Contains(next.statusMsg, "no measured connection") {
		t.Fatalf("empty topology opened an invalid action: subview=%q status=%q", next.subView, next.statusMsg)
	}

	next.mode = ModeLedger
	next.statusMsg = ""
	m, _ = next.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	next = m.(Dashboard)
	if next.subView != "" || !strings.Contains(next.statusMsg, "no local audit") {
		t.Fatalf("empty ledger opened an invalid action: subview=%q status=%q", next.subView, next.statusMsg)
	}
}
