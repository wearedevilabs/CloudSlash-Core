// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package allocation

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// addNode inserts a node directly into the graph's store under lock, so the
// node's Cost/IsWaste fields are preserved exactly as set (the async op queue
// path does not carry these fields).
func addNode(t *testing.T, g *graph.Graph, id string, props map[string]interface{}, cost float64, isWaste, ignored bool) {
	t.Helper()
	parsed, err := crn.Parse(id)
	if err != nil {
		t.Fatalf("bad test CRN %q: %v", id, err)
	}
	node := &graph.Node{
		CRN:        parsed,
		Cost:       cost,
		IsWaste:    isWaste,
		Ignored:    ignored,
		Properties: props,
	}
	g.Mu.Lock()
	g.Store.AddNode(node)
	g.Mu.Unlock()
}

func TestLoadOrgMap_MissingFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "does-not-exist.yaml")
	m, err := LoadOrgMap(path)
	if err != nil {
		t.Fatalf("expected nil error for missing file, got %v", err)
	}
	if m != nil {
		t.Errorf("expected nil OrgMap, got %v", m)
	}
}

func TestLoadOrgMap_ValidFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "org-map.yaml")
	content := `
platform:
  - platform@company.com
  - devops@company.com
data:
  - data@company.com
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	m, err := LoadOrgMap(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	tests := map[string]string{
		"platform@company.com": "platform",
		"devops@company.com":   "platform",
		"data@company.com":     "data",
		"unknown@company.com":  "",
	}
	for owner, wantTeam := range tests {
		if got := m[owner]; got != wantTeam {
			t.Errorf("LoadOrgMap[%q] = %q, want %q", owner, got, wantTeam)
		}
	}
}

func TestLoadOrgMap_InvalidYAML(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "org-map.yaml")
	if err := os.WriteFile(path, []byte(": : : not valid"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := LoadOrgMap(path); err == nil {
		t.Error("expected error for invalid YAML, got nil")
	}
}

// newReportGraph builds a three-node graph: one attributed to platform, one to
// data, and one unattributed.
func newReportGraph(t *testing.T) *graph.Graph {
	t.Helper()
	g := graph.NewGraph()
	addNode(t, g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-platform", map[string]interface{}{
		"Owner": "platform@company.com",
	}, 100, true, false)
	addNode(t, g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-data", map[string]interface{}{
		"tags": map[string]string{"owner": "data@company.com"},
	}, 50, false, false)
	addNode(t, g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-lonely", map[string]interface{}{
		"Owner": "ghost@company.com",
	}, 25, false, false)
	return g
}

func TestBuildChargebackReport_AttributesTeams(t *testing.T) {
	t.Parallel()
	g := newReportGraph(t)
	defer g.CloseAndWait()

	orgMap := OrgMap{
		"platform@company.com": "platform",
		"data@company.com":     "data",
	}
	report := BuildChargebackReport(g, orgMap, "2026-08")

	if report.Period != "2026-08" {
		t.Errorf("Period = %q, want %q", report.Period, "2026-08")
	}
	if report.TotalSpend != 175 {
		t.Errorf("TotalSpend = %f, want 175", report.TotalSpend)
	}
	if report.TotalWaste != 100 {
		t.Errorf("TotalWaste = %f, want 100", report.TotalWaste)
	}
	if len(report.OrgUnits) != 2 {
		t.Fatalf("expected 2 org units, got %d", len(report.OrgUnits))
	}
	// Sorted by TotalSpend descending: platform(100) before data(50).
	if report.OrgUnits[0].Team != "platform" {
		t.Errorf("expected 'platform' first, got %q", report.OrgUnits[0].Team)
	}
	if len(report.Unattributed.Resources) != 1 {
		t.Errorf("expected 1 unattributed resource, got %d", len(report.Unattributed.Resources))
	}
}

func TestBuildChargebackReport_IgnoredWasteExcluded(t *testing.T) {
	t.Parallel()
	g := graph.NewGraph()
	addNode(t, g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-w1", map[string]interface{}{
		"Owner": "platform@company.com",
	}, 100, true, false)
	addNode(t, g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-ignored", map[string]interface{}{
		"Owner": "platform@company.com",
	}, 80, true, true) // waste but ignored → not counted as waste
	defer g.CloseAndWait()

	report := BuildChargebackReport(g, OrgMap{"platform@company.com": "platform"}, "2026-08")

	if report.TotalSpend != 180 {
		t.Errorf("TotalSpend = %f, want 180", report.TotalSpend)
	}
	if report.TotalWaste != 100 {
		t.Errorf("TotalWaste = %f, want 100 (ignored waste excluded)", report.TotalWaste)
	}
}

func TestBuildChargebackReport_EmptyGraph(t *testing.T) {
	t.Parallel()
	g := graph.NewGraph()
	defer g.CloseAndWait()

	report := BuildChargebackReport(g, nil, "2026-08")
	if report.TotalSpend != 0 || len(report.OrgUnits) != 0 || len(report.Unattributed.Resources) != 0 {
		t.Errorf("expected empty report, got %+v", report)
	}
}

func TestResolveOwner_PrefersOwnerProperty(t *testing.T) {
	t.Parallel()
	n := &graph.Node{Properties: map[string]interface{}{
		"Owner": "preferred@company.com",
		"tags":  map[string]string{"owner": "tag@company.com"},
	}}
	if got := resolveOwner(n); got != "preferred@company.com" {
		t.Errorf("resolveOwner = %q, want preferred@company.com", got)
	}
}

func TestResolveOwner_FallsBackToTags(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		tags map[string]string
		want string
	}{
		{name: "owner tag", tags: map[string]string{"owner": "a@company.com"}, want: "a@company.com"},
		{name: "team tag", tags: map[string]string{"team": "b@company.com"}, want: "b@company.com"},
		{name: "email tag", tags: map[string]string{"email": "c@company.com"}, want: "c@company.com"},
		{name: "empty tags", tags: nil, want: ""},
		{name: "any tag", tags: map[string]string{"costcenter": "x"}, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := &graph.Node{Properties: map[string]interface{}{"tags": tt.tags}}
			if got := resolveOwner(n); got != tt.want {
				t.Errorf("resolveOwner = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBuildLeaderboard_SortsByWaste(t *testing.T) {
	t.Parallel()
	cb := &ChargebackReport{
		OrgUnits: []OrgUnit{
			{Team: "platform", TotalSpend: 300, TotalWaste: 150},
			{Team: "data", TotalSpend: 500, TotalWaste: 200},
			{Team: "ml", TotalSpend: 100, TotalWaste: 50},
		},
	}
	lb := BuildLeaderboard(cb, nil)
	if len(lb.Teams) != 3 {
		t.Fatalf("expected 3 teams, got %d", len(lb.Teams))
	}
	// Stability preserved; sorted by Waste descending.
	if lb.Teams[0].Team != "data" {
		t.Errorf("expected 'data' first (waste 200), got %q", lb.Teams[0].Team)
	}
	if lb.Teams[2].Team != "ml" {
		t.Errorf("expected 'ml' last (waste 50), got %q", lb.Teams[2].Team)
	}
}

func TestBuildLeaderboard_TruncatesTopN(t *testing.T) {
	t.Parallel()
	cb := &ChargebackReport{
		OrgUnits: []OrgUnit{
			{Team: "platform", TotalWaste: 150},
			{Team: "data", TotalWaste: 200},
			{Team: "ml", TotalWaste: 50},
		},
	}
	n := 2
	lb := BuildLeaderboard(cb, &n)
	if len(lb.Teams) != 2 {
		t.Errorf("expected 2 teams after topN truncation, got %d", len(lb.Teams))
	}
	if lb.Teams[0].Team != "data" || lb.Teams[1].Team != "platform" {
		t.Errorf("unexpected top teams: %+v", lb.Teams)
	}
}

func TestBuildLeaderboard_Empty(t *testing.T) {
	t.Parallel()
	lb := BuildLeaderboard(&ChargebackReport{}, nil)
	if len(lb.Teams) != 0 {
		t.Errorf("expected empty leaderboard, got %d teams", len(lb.Teams))
	}
}

func TestAllocate_GroupsByTag(t *testing.T) {
	t.Parallel()
	g := graph.NewGraph()
	addNode(t, g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-1", map[string]interface{}{
		"tags": map[string]string{"team": "platform"},
	}, 100, false, false)
	addNode(t, g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-2", map[string]interface{}{
		"tags": map[string]string{"team": "platform"},
	}, 50, false, false)
	addNode(t, g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-3", map[string]interface{}{
		"tags": map[string]string{"team": "data"},
	}, 20, false, false)
	addNode(t, g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-4", map[string]interface{}{
		"tags": map[string]string{"costcenter": "unrelated"},
	}, 10, false, false)
	defer g.CloseAndWait()

	result := Allocate(g, "team")
	if result["platform"] != 150 {
		t.Errorf("platform allocation = %f, want 150", result["platform"])
	}
	if result["data"] != 20 {
		t.Errorf("data allocation = %f, want 20", result["data"])
	}
	if result["(untagged)"] != 10 {
		t.Errorf("untagged allocation = %f, want 10", result["(untagged)"])
	}
}

// TestToXLSX_ProducesValidWorkbook verifies the generated workbook is a valid
// ZIP with the expected three sheets.
func TestToXLSX_ProducesValidWorkbook(t *testing.T) {
	t.Parallel()
	report := &ChargebackReport{
		Period:     "2026-08",
		TotalSpend: 175,
		TotalWaste: 100,
		OrgUnits: []OrgUnit{
			{
				Team:       "platform",
				TotalSpend: 100,
				TotalWaste: 100,
				Resources: []Resource{
					{CRN: "crn:devi:aws:us-east-1:ec2:instance:123456789:i-platform", Owner: "platform@company.com", MonthlyUSD: 100, IsWaste: true},
				},
			},
		},
		Unattributed: Unattributed{
			Resources: []Resource{
				{CRN: "crn:devi:aws:us-east-1:ec2:instance:123456789:i-lonely", MonthlyUSD: 25},
			},
		},
	}

	raw, err := report.ToXLSX()
	if err != nil {
		t.Fatalf("ToXLSX error: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("invalid zip: %v", err)
	}
	var sheets []string
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "xl/worksheets/") {
			sheets = append(sheets, f.Name)
		}
	}
	wantSheets := 3
	if len(sheets) != wantSheets {
		t.Errorf("expected %d worksheet files, got %d", wantSheets, len(sheets))
	}
}
