// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package remediation

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// buildFixtureGraph returns a graph with two waste nodes (one instance, one
// volume) so plan generation is deterministic.
func buildFixtureGraph(t *testing.T) *graph.Graph {
	t.Helper()
	g := graph.NewGraph()
	_ = g.AddNode(crn.CRN{Provider: "aws", Service: "ec2", Type: "instance", ID: "i-expensive"}, map[string]interface{}{
		"Reason": "idle instance", "State": "running",
	})
	_ = g.AddNode(crn.CRN{Provider: "aws", Service: "ec2", Type: "volume", ID: "vol-orphan"}, map[string]interface{}{
		"Reason": "unattached volume", "State": "available",
	})
	g.CloseAndWait()

	g.Mu.Lock()
	for n := range g.Store.GetAllNodes() {
		n.IsWaste = true
		switch n.CRN.ID {
		case "i-expensive":
			n.Cost = 120.0
		case "vol-orphan":
			n.Cost = 8.5
		}
	}
	g.Mu.Unlock()
	return g
}

// TestBuildPlanConformance verifies the generated plan matches the SaaS wire
// shape (JSON round-trip is stable) and is ordered by descending savings.
func TestBuildPlanConformance(t *testing.T) {
	g := buildFixtureGraph(t)
	plan := BuildPlan(g, "test-user")

	if len(plan.Actions) != 2 {
		t.Fatalf("expected 2 actions, got %d", len(plan.Actions))
	}
	if plan.Actions[0].CRN == "" || plan.Actions[0].EstCostSavingsUSD < plan.Actions[1].EstCostSavingsUSD {
		t.Fatalf("actions not ordered by savings: %+v", plan.Actions)
	}

	// Stable JSON round-trip.
	b, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	var back Plan
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatalf("plan JSON did not round-trip: %v", err)
	}
	if len(back.Actions) != len(plan.Actions) {
		t.Fatalf("round-trip action count mismatch")
	}

	// Every action must carry the wire fields the SaaS expects.
	for _, a := range plan.Actions {
		if a.CRN == "" || a.ResourceType == "" || a.Action == "" {
			t.Fatalf("action missing required field: %+v", a)
		}
	}
}

// TestPlanFixtureCorpus loads every fixture under testdata/plans and asserts it
// unmarshals into the canonical Plan type (forward compatibility with SaaS).
func TestPlanFixtureCorpus(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "plans", "*.json"))
	if err != nil || len(files) == 0 {
		t.Skip("no plan fixtures present")
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var plan Plan
		if err := json.Unmarshal(data, &plan); err != nil {
			t.Fatalf("fixture %s failed to parse: %v", f, err)
		}
		if plan.PlanID == "" {
			t.Fatalf("fixture %s missing plan_id", f)
		}
	}
}

func TestBuildPlanRespectsBlockedAndSuggestedAction(t *testing.T) {
	g := graph.NewGraph()
	_ = g.AddNode(crn.New("generic", "r1", "logs", "log-group", "acct", "lg-1"), map[string]interface{}{
		"Reason": "never expire", "suggested_action": "shrink",
	})
	_ = g.AddNode(crn.New("generic", "r1", "iam", "user", "acct", "u-review"), map[string]interface{}{
		"Reason": "old access key", "suggested_action": "review",
	})
	_ = g.AddNode(crn.New("generic", "r1", "storage", "vol", "acct", "vol-pii"), map[string]interface{}{
		"Reason": "idle", "data_classification": "PII",
	})
	_ = g.AddNode(crn.New("generic", "r1", "storage", "vol", "acct", "vol-blocked"), map[string]interface{}{
		"Reason": "idle", "policy_blocked": true,
	})
	g.CloseAndWait()

	g.Mu.Lock()
	for n := range g.Store.GetAllNodes() {
		n.IsWaste = true
	}
	g.Mu.Unlock()

	plan := BuildPlan(g, "core-test")
	if len(plan.Actions) != 1 {
		t.Fatalf("expected exactly 1 safe remediable action (lg-1), got %d: %+v", len(plan.Actions), plan.Actions)
	}
	if plan.Actions[0].Action != "shrink" || plan.Actions[0].ResourceType != "logs/log-group" {
		t.Fatalf("expected shrink on logs/log-group, got %+v", plan.Actions[0])
	}
}
