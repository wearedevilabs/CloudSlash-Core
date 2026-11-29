// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	sdkcrn "github.com/DrSkyle/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/DrSkyle/cloudslash/v2/pkg/ops"
	tea "github.com/charmbracelet/bubbletea"
)

func buildTestGraph(t *testing.T) *graph.Graph {
	t.Helper()
	g := graph.NewGraph()
	t.Cleanup(func() { g.CloseAndWait() })

	crn1, err := sdkcrn.Parse("crn:devi:custom-src:region-high:compute:instance:acct1:node-a")
	if err != nil {
		t.Fatalf("parse crn1: %v", err)
	}
	crn2, err := sdkcrn.Parse("crn:devi:custom-src:eu-north-1:storage:volume:acct1:vol-b")
	if err != nil {
		t.Fatalf("parse crn2: %v", err)
	}

	if err := g.AddNode(crn1, map[string]interface{}{"name": "app-node", "vcpu": 4, "ram_gb": 16.0, "cidr_block": "10.10.0.0/16"}); err != nil {
		t.Fatalf("add n1: %v", err)
	}
	if err := g.AddNode(crn2, map[string]interface{}{"name": "orphan-disk", "size_gb": 500.0, "cidr_block": "10.10.0.0/16"}); err != nil {
		t.Fatalf("add n2: %v", err)
	}
	if err := g.AddEdge(crn1, crn2); err != nil {
		t.Fatalf("add edge: %v", err)
	}
	g.Sync()

	if n1 := g.GetNode(crn1); n1 != nil {
		n1.Cost = 120.0
	}
	if n2 := g.GetNode(crn2); n2 != nil {
		n2.Cost = 45.5
		n2.IsWaste = true
		n2.WasteReason = "unreferenced resource"
	}

	return g
}

func TestNewDashboardFromGraphIntegratesPlanEdgesAndSavings(t *testing.T) {
	g := buildTestGraph(t)
	d := NewDashboardFromGraph(g)
	d.w, d.h = 130, 36

	if d.total != 2 {
		t.Fatalf("total = %d, want 2", d.total)
	}
	if len(d.display) != 2 {
		t.Fatalf("display len = %d, want 2 (immediate load, no drip lag)", len(d.display))
	}
	if d.totalSpend != 165.5 {
		t.Fatalf("totalSpend = %.2f, want 165.50", d.totalSpend)
	}
	if d.savings != 45.5 {
		t.Fatalf("savings = %.2f, want 45.50 (waste only, not total spend)", d.savings)
	}
	if len(d.edges) != 1 {
		t.Fatalf("edges len = %d, want 1", len(d.edges))
	}
	if d.localPlan == nil || len(d.localPlan.Actions) != 1 {
		t.Fatalf("expected 1 local plan action derived from graph waste, got %+v", d.localPlan)
	}
	if len(d.conns) < 2 {
		t.Fatalf("expected both CIDR segment and graph edge group in conns, got %+v", d.conns)
	}
}

func TestOverviewIsInteractiveAndFreeOfFakeSparklines(t *testing.T) {
	d := NewDashboardFromGraph(buildTestGraph(t))
	d.w, d.h = 130, 36

	view := d.View()
	if strings.Contains(view, "▃▅▇█") || strings.Contains(view, "▇▆▅▃") {
		t.Fatal("overview still contains fabricated static sparklines")
	}
	if !strings.Contains(view, "▌ ") && !strings.Contains(view, "> ") {
		t.Fatal("overview tree does not show visible cursor highlight")
	}

	// Open search at wide width and confirm input is rendered.
	m, _ := d.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	next := m.(Dashboard)
	if !next.searchActive {
		t.Fatal("expected searchActive=true after /")
	}
	if !strings.Contains(next.View(), "/ ") {
		t.Fatal("search input not rendered in wide Overview mode")
	}

	// Sort cycling with 's'
	m, _ = d.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	sorted := m.(Dashboard)
	if sorted.SortMode != "name" {
		t.Fatalf("expected s to cycle sort from cost to name, got %q", sorted.SortMode)
	}
}

func TestResourcesLiveSyncAndDeterministicInspector(t *testing.T) {
	d := *NewDashboardFromGraph(buildTestGraph(t))
	d.w, d.h = 130, 36
	m, _ := d.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
	d = m.(Dashboard)

	// Navigate until a leaf resource is selected.
	for i := 0; i < len(d.visibleNodes) && d.GetSelectedResource() == nil; i++ {
		m, _ = d.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		d = m.(Dashboard)
	}
	if d.selected == nil {
		t.Fatal("expected live selection in Resources mode")
	}

	// Two consecutive renders must be identical (deterministic property order, no flicker).
	v1 := d.renderResourceInspector(60, 28)
	v2 := d.renderResourceInspector(60, 28)
	if v1 != v2 {
		t.Fatal("resource inspector output is non-deterministic across renders")
	}

	// Tab toggles inspector focus, and j scrolls detailScroll.
	m, _ = d.Update(tea.KeyMsg{Type: tea.KeyTab})
	d = m.(Dashboard)
	if !d.inspectorFocus {
		t.Fatal("Tab must focus inspector in ModeResources")
	}
	m, _ = d.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	d = m.(Dashboard)
	if d.detailScroll != 1 {
		t.Fatalf("expected detailScroll=1 while inspector focused, got %d", d.detailScroll)
	}
}

func TestCarbonEnterSelectsSortedHighlightedResource(t *testing.T) {
	d := *NewDashboard()
	d.w, d.h = 130, 36
	// First node has low emissions (eu-north-1 = 25 g/kWh), second has high emissions (ap-south-1 = 650 g/kWh).
	d.parseNodes([]map[string]interface{}{
		{"id": "crn:devi:src:eu-north-1:a:svc:low", "name": "low-carbon", "provider_type": "src", "service": "svc", "region": "eu-north-1", "resource_type": "svc/compute"},
		{"id": "crn:devi:src:ap-south-1:a:svc:high", "name": "high-carbon", "provider_type": "src", "service": "svc", "region": "ap-south-1", "resource_type": "svc/compute"},
	})
	d.mode = ModeCarbon
	d.cursor = 0

	m, _ := d.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next := m.(Dashboard)
	if next.mode != ModeResources || next.selected == nil {
		t.Fatal("Enter in Carbon mode did not open Resources inspector")
	}
	if next.selected.Name != "high-carbon" {
		t.Fatalf("Carbon Enter selected %q, want highest-emission node %q", next.selected.Name, "high-carbon")
	}
}

func TestWasteScrollingAndLedgerPlanDraft(t *testing.T) {
	d := *NewDashboardFromGraph(buildTestGraph(t))
	d.w, d.h = 130, 24

	// Switch to Ledger and press Enter on staged plan action.
	m, _ := d.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'6'}})
	d = m.(Dashboard)
	view := d.View()
	if !strings.Contains(view, "STAGED PLAN ACTIONS") || !strings.Contains(view, "vol-b") {
		t.Fatalf("Ledger view missing staged plan action:\n%s", view)
	}
	m, _ = d.Update(tea.KeyMsg{Type: tea.KeyEnter})
	d = m.(Dashboard)
	if d.subView != "confirmAction" || d.pendingAction == nil {
		t.Fatalf("Enter on staged plan action did not open confirmAction: subView=%q", d.subView)
	}
}

func TestPluginsInstallInputConfirmAndOutdatedRender(t *testing.T) {
	d := *NewDashboard()
	d.w, d.h = 130, 30
	d.mode = ModePlugins
	d.pluginLoaded = true
	d.pluginRows = []PluginRow{
		{Name: "custom-plugin", Version: "1.0.0", Type: "source", Source: "local", Status: "loaded"},
	}
	d.pluginOutdated = []ops.OutdatedItem{{Name: "custom-plugin", Current: "1.0.0", Latest: "1.2.0"}}

	if !strings.Contains(d.View(), "update -> 1.2.0") {
		t.Fatal("Plugins view did not render inline outdated upgrade badge")
	}

	// Press 'i' -> install input must be visible.
	m, _ := d.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}})
	d = m.(Dashboard)
	if !d.pluginInstallActive || !strings.Contains(d.View(), "ref > ") {
		t.Fatal("Plugins install input was not rendered after pressing i")
	}

	// Esc closes install input; 'x' opens visible confirmation prompt.
	m, _ = d.Update(tea.KeyMsg{Type: tea.KeyEsc})
	d = m.(Dashboard)
	m, _ = d.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	d = m.(Dashboard)
	if !d.pluginConfirmUninstall || !strings.Contains(d.View(), "Confirm uninstall") {
		t.Fatal("Plugins uninstall confirmation was not rendered after pressing x")
	}
}

func TestAsyncScannerDemoToggleAndStatusAutoClear(t *testing.T) {
	g := buildTestGraph(t)
	calledDemo := false
	d := *NewDashboardWithScanner(false, func(ctx context.Context, demo bool) (*graph.Graph, error) {
		calledDemo = demo
		return g, nil
	})
	d.w, d.h = 120, 30

	if !d.scanning || !strings.Contains(d.View(), "Scanning") {
		t.Fatal("expected scanning spinner screen before scan completes")
	}

	m, _ := d.Update(scanCompletedMsg{graph: g, demo: false})
	d = m.(Dashboard)
	if d.scanning || d.total != 2 {
		t.Fatalf("scanCompletedMsg did not hydrate dashboard: scanning=%v total=%d", d.scanning, d.total)
	}
	if d.statusMsg == "" {
		t.Fatal("expected status message after scan completion")
	}

	// Status auto-clears on matching sequence.
	m, _ = d.Update(statusClearMsg{seq: d.statusSeq})
	d = m.(Dashboard)
	if d.statusMsg != "" {
		t.Fatalf("statusMsg did not clear on statusClearMsg: %q", d.statusMsg)
	}

	// Pressing 'D' triggers demo toggle scan.
	m, cmd := d.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'D'}})
	d = m.(Dashboard)
	if !d.scanning || cmd == nil {
		t.Fatal("pressing D did not initiate async demo toggle scan")
	}
	_ = calledDemo
}

func TestZeroStateIsProviderAgnostic(t *testing.T) {
	d := NewDashboard()
	d.w, d.h = 120, 30
	view := d.View()
	for _, vendor := range []string{"AWS", "GCP", "Azure", "Linode", "Terraform", "OpenTofu"} {
		if strings.Contains(view, vendor) {
			t.Fatalf("zero-state view hardcoded provider-specific term %q", vendor)
		}
	}
}

func TestScrollWindowLargeList(t *testing.T) {
	d := *NewDashboard()
	d.w, d.h = 120, 20
	nodes := make([]map[string]interface{}, 50)
	for i := range nodes {
		nodes[i] = map[string]interface{}{
			"id":            fmt.Sprintf("crn:devi:src:r1:a:svc:res-%02d", i),
			"name":          fmt.Sprintf("res-%02d", i),
			"provider_type": "src",
			"service":       "svc",
			"region":        "r1",
			"resource_type": "svc/item",
			"cost":          float64(100 - i),
			"is_waste":      true,
		}
	}
	d.parseNodes(nodes)
	d.mode = ModeWaste
	d.cursor = 45

	view := d.View()
	if !strings.Contains(view, "res-45") {
		t.Fatalf("Waste mode did not scroll to cursor=45; view:\n%s", view)
	}
}

func TestTabBarFitsAt100ColumnsAndMatchesMouseHits(t *testing.T) {
	d := NewDashboard()
	d.w, d.h = 100, 28
	chrome := d.renderChrome()
	for _, tab := range horizonTabs {
		if !strings.Contains(chrome, tab.label) {
			t.Fatalf("tab %q clipped at width=100:\n%s", tab.label, chrome)
		}
	}

	// Verify every tab center X resolves back to its exact mode.
	offset := 2
	for _, tab := range horizonTabs {
		width := len(tab.label) + 2
		centerX := offset + width/2
		got, ok := d.modeAtTabX(centerX)
		if !ok || got != tab.num {
			t.Fatalf("modeAtTabX(%d) = (%d, %v), want (%d, true) for %q", centerX, got, ok, tab.num, tab.label)
		}
		offset += width + 1
	}
}

func TestHorizonSyncAndSignedPlanHandoffs(t *testing.T) {
	d := *NewDashboardFromGraph(buildTestGraph(t))
	d.w, d.h = 130, 36
	d.mode = ModeLedger

	// Simulate successful Horizon sync + signed plan handoff list.
	m, _ := d.Update(horizonSyncMsg{result: &ops.SyncResult{SnapshotID: "snap_9988"}})
	d = m.(Dashboard)
	if !d.horizonLoggedIn || d.horizonLastSnap != "snap_9988" {
		t.Fatalf("expected Horizon sync state hydrated, got loggedIn=%v snap=%q", d.horizonLoggedIn, d.horizonLastSnap)
	}

	m, _ = d.Update(horizonPlansMsg{result: &ops.ListHorizonPlansResult{
		Plans: []ops.HorizonPlanSummary{
			{ID: "plan-signed-42", Status: "completed", ExecutionState: "pending_execution", ActionCount: 3, AssigneeName: "Alex Rivera", AssignmentNote: "Dry-run in staging first"},
			{ID: "plan-signed-99", Status: "completed", ExecutionState: "pending_execution", ActionCount: 1, AssigneeName: "Maya Chen", AssignmentNote: "Safe to apply after backup"},
		},
	}})
	d = m.(Dashboard)

	view := d.View()
	if !strings.Contains(view, "● horizon") {
		t.Fatal("top chrome did not show connected Horizon indicator")
	}
	if !strings.Contains(view, "plan-signed-42") || !strings.Contains(view, "Alex Rivera") || !strings.Contains(view, "Dry-run in staging first") {
		t.Fatalf("Ledger view did not render Horizon signed plan handoff with assignee & note:\n%s", view)
	}

	// Switch focus to Horizon plans ([H]) and move cursor down (j) to plan #2.
	m, _ = d.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'H'}})
	d = m.(Dashboard)
	m, _ = d.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	d = m.(Dashboard)
	if d.horizonCursor != 1 {
		t.Fatalf("horizonCursor = %d, want 1", d.horizonCursor)
	}
	view2 := d.View()
	if !strings.Contains(view2, "Safe to apply after backup") {
		t.Fatalf("expected second Horizon plan note after moving cursor:\n%s", view2)
	}
}
