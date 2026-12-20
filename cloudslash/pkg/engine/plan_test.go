// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package engine

import (
	"context"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/policy"
	"os"
	"path/filepath"
	"testing"
)

const testPlan = `{
  "resource_changes": [
    {"address": "aws_ebs_volume.idle", "type": "aws_ebs_volume",
     "provider_name": "registry.terraform.io/hashicorp/aws",
     "change": {"actions": ["create"]}},
    {"address": "aws_instance.web", "type": "aws_instance",
     "provider_name": "registry.terraform.io/hashicorp/aws",
     "change": {"actions": ["create"]}}
  ]
}`

func writeTemp(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestBuildGraphFromPlanFileHasNodesImmediately(t *testing.T) {
	g, err := BuildGraphFromPlanFile(writeTemp(t, "plan.json", testPlan))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for range g.GetNodes() {
		n++
	}
	if n != 2 {
		t.Fatalf("expected 2 resources from the plan, got %d", n)
	}
}

func TestPlanScanReportsPolicyFinding(t *testing.T) {
	g, err := BuildGraphFromPlanFile(writeTemp(t, "plan.json", testPlan))
	if err != nil {
		t.Fatal(err)
	}
	rules := writeTemp(t, "rules.yaml", `rules:
  - id: "no-ebs-volumes"
    description: "Block EBS volumes in plans"
    target_kinds: ["*"]
    priority: 10
    action: "block"
    enforcement_mode: "enforcing"
    condition: "kind == 'aws_ebs_volume'"
    message: "EBS volumes are not allowed in this plan."
`)
	if err := ApplyPolicies(context.Background(), rules, g); err != nil {
		t.Fatal(err)
	}
	r := BuildReport(g, "", "critical")
	if r.Summary.NodeCount != 2 {
		t.Fatalf("expected 2 nodes in report, got %d", r.Summary.NodeCount)
	}
	if r.Summary.FindingCount != 1 {
		t.Fatalf("expected 1 finding, got %d", r.Summary.FindingCount)
	}
	if r.Summary.PassedGate {
		t.Fatal("a blocked resource should fail the critical gate")
	}
}

func TestExamplePolicyFileLoadsRules(t *testing.T) {
	data, err := os.ReadFile("../../examples/cel-policies/policies.yaml")
	if err != nil {
		t.Fatal(err)
	}
	rules, err := policy.ParseRulesBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) == 0 {
		t.Fatal("the shipped example policy file loads no rules")
	}
}
