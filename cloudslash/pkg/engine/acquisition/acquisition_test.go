// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package acquisition

import (
	"strconv"
	"strings"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/allocation"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

func addNode(t *testing.T, g *graph.Graph, id string, cost float64, isWaste, ignored bool, reason string) {
	t.Helper()
	parsed, err := crn.Parse(id)
	if err != nil {
		t.Fatalf("bad test CRN %q: %v", id, err)
	}
	node := &graph.Node{
		CRN:         parsed,
		Cost:        cost,
		IsWaste:     isWaste,
		Ignored:     ignored,
		WasteReason: reason,
		Properties:  map[string]interface{}{"Owner": ownerOf(parsed)},
	}
	g.Mu.Lock()
	g.Store.AddNode(node)
	g.Mu.Unlock()
}

// ownerOf derives a plausible owner email from the CRN's ID so attribution
// tests can rely on deterministic results.
func ownerOf(c crn.CRN) string {
	return c.ID + "@company.com"
}

func TestBuildAuditReport_Summary(t *testing.T) {
	t.Parallel()
	g := graph.NewGraph()
	addNode(t, g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-platform", 100, true, false, "idle")
	addNode(t, g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-data", 50, false, false, "")
	defer g.CloseAndWait()

	orgMap := allocation.OrgMap{
		"i-platform@company.com": "platform",
		"i-data@company.com":     "data",
	}
	report := BuildAuditReport(g, orgMap, "Acme Cloud Ltd", "Due Diligence Team", 3)

	if report.TotalResources != 2 {
		t.Errorf("TotalResources = %d, want 2", report.TotalResources)
	}
	if report.TotalMonthlySpendUSD != 150 {
		t.Errorf("TotalMonthlySpendUSD = %f, want 150", report.TotalMonthlySpendUSD)
	}
	if report.WasteResources != 1 {
		t.Errorf("WasteResources = %d, want 1", report.WasteResources)
	}
	if report.ImmediateSavingsUSD != 100 {
		t.Errorf("ImmediateSavingsUSD = %f, want 100", report.ImmediateSavingsUSD)
	}
	if report.UnattributedResources != 0 {
		t.Errorf("UnattributedResources = %d, want 0", report.UnattributedResources)
	}
	if report.AttributionCoverage.AttributedPct != 100 {
		t.Errorf("AttributedPct = %f, want 100", report.AttributionCoverage.AttributedPct)
	}
	if len(report.PriorityActions) != 1 {
		t.Fatalf("expected 1 priority action, got %d", len(report.PriorityActions))
	}
	act := report.PriorityActions[0]
	if act.Rank != 1 {
		t.Errorf("Rank = %d, want 1", act.Rank)
	}
	if act.MonthlySavingsUSD != 100 || act.AnnualSavingsUSD != 1200 {
		t.Errorf("savings = %.0f/mo %.0f/yr, want 100/1200", act.MonthlySavingsUSD, act.AnnualSavingsUSD)
	}
}

func TestBuildAuditReport_UnattributedCoverage(t *testing.T) {
	t.Parallel()
	g := graph.NewGraph()
	// Two resources; neither owner is in the org map → both unattributed.
	addNode(t, g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-a", 100, false, false, "")
	addNode(t, g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-b", 60, false, false, "")
	defer g.CloseAndWait()

	report := BuildAuditReport(g, nil, "Acme", "Team", 12)
	if report.UnattributedResources != 2 {
		t.Errorf("UnattributedResources = %d, want 2", report.UnattributedResources)
	}
	if report.AttributionCoverage.UnattributedPct != 100 {
		t.Errorf("UnattributedPct = %f, want 100", report.AttributionCoverage.UnattributedPct)
	}
	if report.AttributionCoverage.AttributedPct != 0 {
		t.Errorf("AttributedPct = %f, want 0", report.AttributionCoverage.AttributedPct)
	}
}

func TestBuildAuditReport_IgnoredWasteExcluded(t *testing.T) {
	t.Parallel()
	g := graph.NewGraph()
	addNode(t, g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-w1", 100, true, false, "idle")
	addNode(t, g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-ignored", 80, true, true, "ignored")
	defer g.CloseAndWait()

	report := BuildAuditReport(g, nil, "Acme", "Team", 3)
	if report.WasteResources != 1 {
		t.Errorf("WasteResources = %d, want 1 (ignored excluded)", report.WasteResources)
	}
	if report.ImmediateSavingsUSD != 100 {
		t.Errorf("ImmediateSavingsUSD = %f, want 100", report.ImmediateSavingsUSD)
	}
}

func TestBuildAuditReport_EmptyGraph(t *testing.T) {
	t.Parallel()
	g := graph.NewGraph()
	defer g.CloseAndWait()

	report := BuildAuditReport(g, nil, "Acme", "Team", 3)
	if report.TotalResources != 0 || report.TotalMonthlySpendUSD != 0 {
		t.Errorf("expected empty report, got %+v", report)
	}
	if report.AttributionCoverage.UnattributedPct != 0 {
		t.Errorf("expected 0 coverage on empty graph, got %f", report.AttributionCoverage.UnattributedPct)
	}
}

func TestAuditReport_ExecutiveSummary(t *testing.T) {
	t.Parallel()
	report := &AuditReport{
		Target:                "Acme",
		TotalResources:        3,
		TotalMonthlySpendUSD:  150,
		UnattributedResources: 1,
		AttributionCoverage:   Coverage{UnattributedPct: 33},
		WasteResources:        1,
		ImmediateSavingsUSD:   100,
		PriorityActions:       []PriorityAction{{Rank: 1}},
	}
	sum := report.ExecutiveSummary()
	if !strings.Contains(sum, "Acme") {
		t.Errorf("summary missing target: %s", sum)
	}
	if !strings.Contains(sum, "3 cloud resources") {
		t.Errorf("summary missing resource count: %s", sum)
	}
}

func TestBuildAuditReport_PriorityActionsTopN(t *testing.T) {
	t.Parallel()
	g := graph.NewGraph()
	// Create more than the top-20 cutoff to verify truncation.
	for i := 0; i < 25; i++ {
		addNode(t, g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-"+strconv.Itoa(i), float64(i+1), true, false, "idle")
	}
	defer g.CloseAndWait()

	report := BuildAuditReport(g, nil, "Acme", "Team", 3)
	if len(report.PriorityActions) != 20 {
		t.Errorf("expected 20 priority actions (topN cutoff), got %d", len(report.PriorityActions))
	}
	// Descending by cost: the most expensive (cost 25) first.
	if report.PriorityActions[0].MonthlySavingsUSD != 25 {
		t.Errorf("expected first action savings 25, got %f", report.PriorityActions[0].MonthlySavingsUSD)
	}
}

func TestRiskForType(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		typ  string
		want string
	}{
		{name: "database", typ: "aws_rds_aurora", want: "high"},
		{name: "dc plain", typ: "database", want: "high"},
		{name: "instance", typ: "aws_ec2_instance", want: "medium"},
		{name: "cluster", typ: "kubernetes_cluster", want: "medium"},
		{name: "anything else", typ: "s3_bucket", want: "low"},
		{name: "empty", typ: "", want: "low"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := riskForType(tt.typ); got != tt.want {
				t.Errorf("riskForType(%q) = %q, want %q", tt.typ, got, tt.want)
			}
		})
	}
}
