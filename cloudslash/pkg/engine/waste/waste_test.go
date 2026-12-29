// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package waste

import (
	"context"
	"strings"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/DrSkyle/cloudslash/v2/pkg/sys/intern"
)

// testNode describes a single graph fixture node. It is a named type so call
// sites don't repeat the full struct declaration at every invocation.
type testNode struct {
	id           string
	cost         float64
	isWaste      bool
	ignored      bool
	reason       string
	resourceType string
}

// helperBuildGraph inserts the given nodes into a fresh graph and synchronously
// waits for the op queue to drain, so the graph is queryable immediately.
func helperBuildGraph(t *testing.T, nodes []testNode) *graph.Graph {
	t.Helper()
	g := graph.NewGraph()
	for _, nd := range nodes {
		parsed, err := crn.Parse(nd.id)
		if err != nil {
			t.Fatalf("bad test CRN %q: %v", nd.id, err)
		}
		// Fields that the async AddNode path drops (Cost, IsWaste, Ignored,
		// WasteReason) are set directly under the store lock.
		g.Mu.Lock()
		g.Store.AddNode(&graph.Node{
			CRN:         parsed,
			Cost:        nd.cost,
			IsWaste:     nd.isWaste,
			Ignored:     nd.ignored,
			WasteReason: nd.reason,
			Type:        intern.Get(nd.resourceType),
			Properties:  map[string]interface{}{},
		})
		g.Mu.Unlock()
	}
	g.CloseAndWait()
	return g
}

func TestNewHunter(t *testing.T) {
	t.Parallel()
	g := graph.NewGraph()
	defer g.CloseAndWait()

	h := NewHunter(g)
	if h == nil {
		t.Fatal("NewHunter returned nil")
	}
}

func TestHunt_EmptyGraph(t *testing.T) {
	t.Parallel()
	g := graph.NewGraph()
	defer g.CloseAndWait()

	h := NewHunter(g)
	result, err := h.Hunt(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Candidates) != 0 {
		t.Errorf("expected 0 candidates, got %d", len(result.Candidates))
	}
	if result.TotalCandidates != 0 {
		t.Errorf("expected TotalCandidates=0, got %d", result.TotalCandidates)
	}
	if result.TotalMonthlySavings != 0 {
		t.Errorf("expected TotalMonthlySavings=0, got %f", result.TotalMonthlySavings)
	}
}

func TestHunt_FiltersNonWasteNodes(t *testing.T) {
	t.Parallel()
	g := helperBuildGraph(t, []testNode{
		{id: "crn:devi:aws:us-east-1:ec2:instance:123456789:i-active1", cost: 50, resourceType: "ec2_instance"},
		{id: "crn:devi:aws:us-east-1:ec2:instance:123456789:i-waste1", cost: 30, isWaste: true, reason: "idle", resourceType: "ec2_instance"},
	})
	defer g.CloseAndWait()

	h := NewHunter(g)
	result, err := h.Hunt(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Candidates) != 1 {
		t.Fatalf("expected 1 candidate (non-waste excluded), got %d", len(result.Candidates))
	}
	if result.Candidates[0].CRN != "crn:devi:aws:us-east-1:ec2:instance:123456789:i-waste1" {
		t.Errorf("wrong CRN: %s", result.Candidates[0].CRN)
	}
	if result.Candidates[0].MonthlyCost != 30 {
		t.Errorf("expected cost 30, got %f", result.Candidates[0].MonthlyCost)
	}
	if result.Candidates[0].Reason != "idle" {
		t.Errorf("expected reason 'idle', got %q", result.Candidates[0].Reason)
	}
}

func TestHunt_FiltersIgnoredNodes(t *testing.T) {
	t.Parallel()
	g := helperBuildGraph(t, []testNode{
		{id: "crn:devi:aws:us-east-1:ec2:instance:123456789:i-waste1", cost: 30, isWaste: true, reason: "idle", resourceType: "ec2_instance"},
		{id: "crn:devi:aws:us-east-1:ec2:instance:123456789:i-ignored1", cost: 80, isWaste: true, ignored: true, reason: "flagged but ignored", resourceType: "ec2_instance"},
	})
	defer g.CloseAndWait()

	h := NewHunter(g)
	result, err := h.Hunt(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Candidates) != 1 {
		t.Fatalf("expected 1 candidate (ignored excluded), got %d", len(result.Candidates))
	}
	if result.Candidates[0].CRN != "crn:devi:aws:us-east-1:ec2:instance:123456789:i-waste1" {
		t.Errorf("wrong CRN: %s", result.Candidates[0].CRN)
	}
}

func TestHunt_SortsByCostDescending(t *testing.T) {
	t.Parallel()
	g := helperBuildGraph(t, []testNode{
		{id: "crn:devi:aws:us-east-1:ec2:instance:123456789:i-cheap", cost: 10, isWaste: true, reason: "idle", resourceType: "ec2_instance"},
		{id: "crn:devi:aws:us-east-1:ec2:instance:123456789:i-expensive", cost: 500, isWaste: true, reason: "abandoned", resourceType: "ec2_instance"},
		{id: "crn:devi:aws:us-east-1:ec2:instance:123456789:i-mid", cost: 100, isWaste: true, reason: "stale", resourceType: "ec2_instance"},
	})
	defer g.CloseAndWait()

	h := NewHunter(g)
	result, err := h.Hunt(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Candidates) != 3 {
		t.Fatalf("expected 3 candidates, got %d", len(result.Candidates))
	}
	expectedOrder := []float64{500, 100, 10}
	for i, want := range expectedOrder {
		if result.Candidates[i].MonthlyCost != want {
			t.Errorf("position %d: expected cost %.2f, got %.2f", i, want, result.Candidates[i].MonthlyCost)
		}
	}
}

func TestHunt_ContextCancellation(t *testing.T) {
	t.Parallel()
	g := helperBuildGraph(t, []testNode{
		{id: "crn:devi:aws:us-east-1:ec2:instance:123456789:i-w1", cost: 10, isWaste: true, reason: "idle", resourceType: "ec2_instance"},
		{id: "crn:devi:aws:us-east-1:ec2:instance:123456789:i-w2", cost: 20, isWaste: true, reason: "idle", resourceType: "ec2_instance"},
	})
	defer g.CloseAndWait()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	h := NewHunter(g)
	_, err := h.Hunt(ctx)
	if err != context.Canceled {
		t.Errorf("expected context.Canceled, got %v", err)
	}
}

// TestHunt_ContextCancellationEmptyGraph guards the pre-loop cancellation
// check: with no nodes to drain, a cancelled context must still surface
// ctx.Err() rather than a nil error.
func TestHunt_ContextCancellationEmptyGraph(t *testing.T) {
	t.Parallel()
	g := graph.NewGraph()
	defer g.CloseAndWait()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := NewHunter(g).Hunt(ctx)
	if err != context.Canceled {
		t.Errorf("expected context.Canceled on empty graph, got %v", err)
	}
}

func TestHunt_TotalSavingsComputedCorrectly(t *testing.T) {
	t.Parallel()
	g := helperBuildGraph(t, []testNode{
		{id: "crn:devi:aws:us-east-1:ec2:instance:123456789:i-w1", cost: 50, isWaste: true, reason: "idle", resourceType: "ec2_instance"},
		{id: "crn:devi:aws:us-east-1:ec2:instance:123456789:i-w2", cost: 120, isWaste: true, reason: "abandoned", resourceType: "ec2_instance"},
		{id: "crn:devi:aws:us-east-1:ec2:instance:123456789:i-ok", cost: 200, resourceType: "ec2_instance"},
	})
	defer g.CloseAndWait()

	h := NewHunter(g)
	result, err := h.Hunt(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.TotalMonthlySavings != 170 {
		t.Errorf("expected TotalMonthlySavings=170, got %f", result.TotalMonthlySavings)
	}
	if result.TotalCandidates != 2 {
		t.Errorf("expected TotalCandidates=2, got %d", result.TotalCandidates)
	}
}

// TestHunt_SafeToDeleteRequiresLeafNode guards the safety contract of Hunt: a
// waste node with dependent resources (an outgoing edge) must NOT be marked
// SafeToDelete, and its monthly savings must not count toward
// SafeMonthlySavings. Previously Hunt hardcoded SafeToDelete=true for every
// node, which made FormatTerraform emit deletion blocks for resources that
// other resources depend on.
func TestHunt_SafeToDeleteRequiresLeafNode(t *testing.T) {
	t.Parallel()
	g := graph.NewGraph()

	// A -> B encodes "B depends on A", so deleting A would orphan B. A is
	// therefore unsafe; B is a leaf (nothing depends on it) and is safe.
	const devRef = "crn:devi:aws:us-east-1:ec2:instance:123456789:"
	aParent := crn.New("aws", "us-east-1", "ec2", "instance", "123456789", "i-parent")
	bDependent := crn.New("aws", "us-east-1", "ec2", "instance", "123456789", "i-dependent")
	cIsolated := crn.New("aws", "us-east-1", "ec2", "instance", "123456789", "i-isolated")
	for _, nd := range []testNode{
		{id: devRef + "i-parent", cost: 100, isWaste: true, reason: "idle"},
		{id: devRef + "i-dependent", cost: 60, isWaste: true, reason: "idle"},
		{id: devRef + "i-isolated", cost: 40, isWaste: true, reason: "idle"},
	} {
		parsed, err := crn.Parse(nd.id)
		if err != nil {
			t.Fatalf("bad test CRN %q: %v", nd.id, err)
		}
		g.Mu.Lock()
		g.Store.AddNode(&graph.Node{CRN: parsed, Cost: nd.cost, IsWaste: nd.isWaste, WasteReason: nd.reason, Properties: map[string]interface{}{}})
		g.Mu.Unlock()
	}
	if err := g.AddEdge(aParent, bDependent); err != nil {
		t.Fatalf("AddEdge: %v", err)
	}
	g.CloseAndWait()

	result, err := NewHunter(g).Hunt(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.TotalCandidates != 3 {
		t.Fatalf("expected 3 candidates, got %d", result.TotalCandidates)
	}

	// Only leaf nodes (nothing depends on them) may be deleted safely.
	safe := map[string]bool{}
	for _, c := range result.Candidates {
		safe[c.CRN] = c.SafeToDelete
	}
	if safe[aParent.String()] {
		t.Error("node that a resource depends on (has downstream) must not be SafeToDelete")
	}
	if !safe[bDependent.String()] {
		t.Error("leaf node (nothing depends on it) should be SafeToDelete")
	}
	if !safe[cIsolated.String()] {
		t.Error("isolated waste node should be SafeToDelete")
	}
	// SafeMonthlySavings must only include the two leaf nodes (B and C).
	if result.SafeCandidates != 2 {
		t.Errorf("SafeCandidates = %d, want 2", result.SafeCandidates)
	}
	if result.SafeMonthlySavings != 100 {
		t.Errorf("SafeMonthlySavings = %f, want 100", result.SafeMonthlySavings)
	}
}

func TestFormatJSON_ProducesValidJSON(t *testing.T) {
	t.Parallel()
	result := &Result{
		Candidates: []Candidate{
			{CRN: "crn:devi:aws:us-east-1:ec2:instance:123:i-1", ResourceType: "ec2_instance", Reason: "idle", MonthlyCost: 50, SafeToDelete: true},
		},
		TotalCandidates:     1,
		SafeCandidates:      1,
		TotalMonthlySavings: 50,
		SafeMonthlySavings:  50,
	}
	out := FormatJSON(result)
	if !strings.Contains(out, `"total_candidates": 1`) {
		t.Errorf("JSON does not contain expected field: %s", out)
	}
	if !strings.Contains(out, `"monthly_cost": 50`) {
		t.Errorf("JSON does not contain monthly_cost: %s", out)
	}
}

func TestFormatTable_ProducesOutput(t *testing.T) {
	t.Parallel()
	result := &Result{
		Candidates: []Candidate{
			{CRN: "crn:devi:aws:us-east-1:ec2:instance:123:i-1", ResourceType: "ec2_instance", Reason: "idle", MonthlyCost: 50},
		},
		TotalCandidates:     1,
		TotalMonthlySavings: 50,
	}
	out := FormatTable(result)
	if !strings.Contains(out, "WASTE HUNTER") {
		t.Errorf("FormatTable missing header: %s", out)
	}
	if !strings.Contains(out, "i-1") {
		t.Errorf("FormatTable missing CRN: %s", out)
	}
}

func TestFormatTerraform_ProducesRemovalBlocks(t *testing.T) {
	t.Parallel()
	result := &Result{
		Candidates: []Candidate{
			{CRN: "crn:devi:aws:us-east-1:ec2:instance:123:i-1", ResourceType: "ec2_instance", Reason: "idle", MonthlyCost: 50, SafeToDelete: true},
		},
	}
	out := FormatTerraform(result)
	if !strings.Contains(out, "removed {") {
		t.Errorf("FormatTerraform missing 'removed' block: %s", out)
	}
	if !strings.Contains(out, "crn:devi:aws:us-east-1:ec2:instance:123:i-1") {
		t.Errorf("FormatTerraform missing CRN in removal: %s", out)
	}
}

func TestFormatTerraform_SkipsUnsafeResources(t *testing.T) {
	t.Parallel()
	result := &Result{
		Candidates: []Candidate{
			{CRN: "crn:devi:aws:us-east-1:ec2:instance:123:i-unsafe", ResourceType: "ec2_instance", MonthlyCost: 50},
			{CRN: "crn:devi:aws:us-east-1:ec2:instance:123:i-safe", ResourceType: "ec2_instance", MonthlyCost: 30, SafeToDelete: true},
		},
	}
	out := FormatTerraform(result)
	if strings.Contains(out, "i-unsafe") {
		t.Error("FormatTerraform should not include unsafe resources")
	}
	if !strings.Contains(out, "i-safe") {
		t.Error("FormatTerraform should include safe resources")
	}
}

func TestFormatGitHubPR_ProducesMarkdownTable(t *testing.T) {
	t.Parallel()
	result := &Result{
		Candidates: []Candidate{
			{CRN: "crn:devi:aws:us-east-1:ec2:instance:123:i-1", ResourceType: "ec2_instance", Reason: "idle", MonthlyCost: 50},
		},
		TotalCandidates:     1,
		TotalMonthlySavings: 50,
	}
	out := FormatGitHubPR(result)
	if !strings.Contains(out, "CloudSlash Waste Report") {
		t.Errorf("FormatGitHubPR missing header: %s", out)
	}
	if !strings.Contains(out, "| `crn:devi:aws:us-east-1:ec2:instance:123:i-1` |") {
		t.Errorf("FormatGitHubPR missing row: %s", out)
	}
	if !strings.Contains(out, "Total: 1 candidates") {
		t.Errorf("FormatGitHubPR missing summary: %s", out)
	}
}
