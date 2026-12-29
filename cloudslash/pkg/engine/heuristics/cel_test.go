// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package heuristics

import (
	"context"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/policy"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// TestCelHeuristicFlagsMatchingNodes verifies that a user-authored CEL rule is
// evaluated against every node's generic properties and flags matches as waste.
func TestCelHeuristicFlagsMatchingNodes(t *testing.T) {
	eng, err := policy.NewCELEngine()
	if err != nil {
		t.Fatalf("cel engine: %v", err)
	}
	if err := eng.Compile([]policy.DynamicRule{
		{
			ID:        "orphaned-ebs",
			Condition: "kind == 'ec2:volume' && has(props.State) && props.State == 'available'",
			Action:    "warn",
			Priority:  40,
			Message:   "Unattached EBS volume",
		},
	}); err != nil {
		t.Fatalf("compile rule: %v", err)
	}

	g := graph.NewGraph()
	_ = g.AddNode(crn.CRN{Provider: "aws", Service: "ec2", Type: "volume", ID: "vol-waste"}, map[string]interface{}{"State": "available"})
	_ = g.AddNode(crn.CRN{Provider: "aws", Service: "ec2", Type: "volume", ID: "vol-healthy"}, map[string]interface{}{"State": "in-use"})
	g.CloseAndWait()

	h := NewCelHeuristic(eng)
	stats, err := h.Run(context.Background(), g, nil)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if stats.ItemsFound != 1 {
		t.Fatalf("expected 1 waste node, got %d", stats.ItemsFound)
	}

	waste := g.GetNode(crn.CRN{Provider: "aws", Service: "ec2", Type: "volume", ID: "vol-waste"})
	if waste == nil || !waste.IsWaste {
		t.Fatal("expected vol-waste to be flagged as waste")
	}
	if reason, _ := waste.Properties["Reason"].(string); reason != "Unattached EBS volume" {
		t.Fatalf("unexpected reason: %q", reason)
	}

	healthy := g.GetNode(crn.CRN{Provider: "aws", Service: "ec2", Type: "volume", ID: "vol-healthy"})
	if healthy == nil || healthy.IsWaste {
		t.Fatal("expected vol-healthy to remain unflagged")
	}
}
