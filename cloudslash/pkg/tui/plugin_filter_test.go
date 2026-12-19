// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

func twoPluginDashboard() Dashboard {
	d := NewDashboard()
	d.w, d.h, d.mode = 120, 36, ModeWaste
	d.display = []NodeRow{
		{ID: "crn:devi:alpha:r1:storage:vol:acct:a1", Name: "a-vol", Prov: "alpha", Service: "storage", Rtype: "vol", Cost: 12, Verdict: "DELETE", Props: map[string]interface{}{"is_waste": true}},
		{ID: "crn:devi:beta:r1:net:ip:acct:b1", Name: "b-ip", Prov: "beta", Service: "net", Rtype: "ip", Cost: 4, Verdict: "DELETE", Props: map[string]interface{}{"is_waste": true}},
		{ID: "crn:devi:beta:r1:net:lb:acct:b2", Name: "b-lb", Prov: "beta", Service: "net", Rtype: "lb", Cost: 9, Verdict: "DELETE", Props: map[string]interface{}{"is_waste": true}},
	}
	d.buf = append([]NodeRow(nil), d.display...)
	d.buildTree()
	return *d
}

func pressShiftP(d Dashboard) Dashboard {
	m, _ := d.Update(tea.KeyPressMsg{Code: 'P', Text: "P"})
	return m.(Dashboard)
}

func TestPluginFilterCyclesAndScopesViews(t *testing.T) {
	d := twoPluginDashboard()
	if got := d.pluginNames(); len(got) != 2 || got[0] != "alpha" || got[1] != "beta" {
		t.Fatalf("pluginNames = %v", got)
	}
	if n := len(d.wasteNodes()); n != 3 {
		t.Fatalf("unfiltered waste = %d, want 3", n)
	}

	d = pressShiftP(d)
	if d.pluginFilter != "alpha" || len(d.wasteNodes()) != 1 {
		t.Fatalf("after first P: filter=%q waste=%d", d.pluginFilter, len(d.wasteNodes()))
	}
	for _, n := range d.visibleNodes {
		if n.Resource != nil && !strings.EqualFold(n.Resource.Prov, "alpha") {
			t.Fatalf("tree shows %s resource while focused on alpha", n.Resource.Prov)
		}
	}

	d = pressShiftP(d)
	if d.pluginFilter != "beta" || len(d.wasteNodes()) != 2 {
		t.Fatalf("after second P: filter=%q waste=%d", d.pluginFilter, len(d.wasteNodes()))
	}
	if got := len(d.scopedDisplay()); got != 2 {
		t.Fatalf("scopedDisplay = %d, want 2", got)
	}

	d = pressShiftP(d)
	if d.pluginFilter != "" || len(d.wasteNodes()) != 3 {
		t.Fatalf("third P must return to all: filter=%q waste=%d", d.pluginFilter, len(d.wasteNodes()))
	}
}

func TestPluginFilterNeedsTwoPlugins(t *testing.T) {
	d := *NewDashboard()
	d.w, d.h, d.mode = 120, 36, ModeWaste
	d.display = []NodeRow{{ID: "crn:devi:alpha:r1:s:t:a:1", Prov: "alpha"}}
	if msg := d.cyclePluginFilter(); d.pluginFilter != "" || !strings.Contains(msg, "Only one plugin") {
		t.Fatalf("filter=%q msg=%q", d.pluginFilter, msg)
	}
}

func TestNarrowWasteViewKeepsPluginOwnerVisible(t *testing.T) {
	d := twoPluginDashboard()
	d.w = 84 // below the PROVIDER column breakpoint
	if view := d.renderMode3(20); !strings.Contains(view, "beta b-ip") && !strings.Contains(view, "beta b-lb") {
		t.Fatalf("narrow waste view lost the plugin owner:\n%s", view)
	}
}

func TestPluginChipShowsFocusAndFailures(t *testing.T) {
	d := twoPluginDashboard()
	d.pluginFilter = "beta"
	d.failedPlugins = []graph.ScopeError{{Scope: "gamma", Error: "preflight failed"}}
	chip := d.pluginStatusChip()
	if !strings.Contains(chip, "plugin: beta") || !strings.Contains(chip, "failed: gamma") {
		t.Fatalf("chip = %q", chip)
	}
	if !strings.Contains(d.renderTopChrome(), "failed: gamma") {
		t.Fatal("header must show the failed plugin")
	}
}

func TestChooseActionNamesOwningPlugin(t *testing.T) {
	d := twoPluginDashboard()
	d.subView = "chooseAction"
	d.selected = &d.display[1]
	if out := d.renderSAUModal(); !strings.Contains(out, "Plugin: beta runs this action") {
		t.Fatalf("action modal does not name the owning plugin:\n%s", out)
	}
}
