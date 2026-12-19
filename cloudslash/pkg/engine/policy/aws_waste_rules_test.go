// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package policy

import (
	"context"
	"path/filepath"
	"testing"
)

func TestAWSWastePackFlagsIdleResources(t *testing.T) {
	rules, err := LoadRulesFromFile(filepath.Join("..", "..", "..", "..", "cloudslash-registry", "policies", "aws-waste", "rules.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	eng, err := NewCELEngine()
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.Compile(rules); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name  string
		props map[string]any
		cost  float64
		rule  string
		hit   bool
	}{
		{"unassociated eip", map[string]any{"Service": "EIP"}, 3.65, "aws-unassociated-elastic-ip", true},
		{"associated eip", map[string]any{"Service": "EIP", "AssociationId": "eipassoc-1"}, 0, "aws-unassociated-elastic-ip", false},
		{"idle nat", map[string]any{"Service": "NATGateway", "SumConnections7d": 0.0}, 32.85, "aws-idle-nat-gateway", true},
		{"busy nat", map[string]any{"Service": "NATGateway", "SumConnections7d": 5000.0}, 32.85, "aws-idle-nat-gateway", false},
		{"nat without metrics", map[string]any{"Service": "NATGateway"}, 32.85, "aws-idle-nat-gateway", false},
		{"idle alb", map[string]any{"Service": "ALB", "SumRequests7d": 0.0}, 16.4, "aws-idle-load-balancer", true},
		{"busy alb", map[string]any{"Service": "ALB", "SumRequests7d": 10.0}, 16.4, "aws-idle-load-balancer", false},
		{"old orphan snapshot", map[string]any{"UsedByAMI": false, "AgeDays": 200.0}, 5, "aws-old-unreferenced-snapshot", true},
		{"old ami snapshot", map[string]any{"UsedByAMI": true, "AgeDays": 200.0}, 5, "aws-old-unreferenced-snapshot", false},
		{"young snapshot", map[string]any{"UsedByAMI": false, "AgeDays": 10.0}, 5, "aws-old-unreferenced-snapshot", false},
		{"orphaned eni", map[string]any{"Orphaned": true}, 0, "aws-orphaned-network-interface", true},
		{"service eni", map[string]any{"Orphaned": false}, 0, "aws-orphaned-network-interface", false},
		{"stopped instance with ebs", map[string]any{"State": "stopped"}, 8, "aws-stopped-instance-spend", true},
		{"unattached volume", map[string]any{"State": "available"}, 8, "aws-unattached-ebs", true},
	}
	for _, tc := range cases {
		matches, err := eng.Evaluate(context.Background(), EvaluationContext{
			ID: "x", Kind: "any", Provider: "aws", Region: "us-east-1", Cost: tc.cost, Props: tc.props,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		got := false
		for _, m := range matches {
			if m.ID == tc.rule {
				got = true
			}
		}
		if got != tc.hit {
			t.Errorf("%s: rule %s matched=%v, want %v", tc.name, tc.rule, got, tc.hit)
		}
	}
}
