// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package policy

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

func TestParseAndEvaluateCLISchemaAndNodeContext(t *testing.T) {
	raw := []byte(`
version: "1"
rules:
  - id: protect-pii
    description: Block PII deletion
    severity: critical
    enforcement: block
    priority: 100
    expression: "'data_classification' in props && string(props.data_classification) == 'PII'"
  - id: aws-expensive-untagged
    description: Flag expensive untagged AWS resources
    severity: warning
    enforcement: warn
    providers: [aws]
    expression: "cost > 100.0 && !('owner' in tags)"
`)
	rules, err := ParseRulesBytes(raw)
	if err != nil {
		t.Fatalf("ParseRulesBytes: %v", err)
	}
	if len(rules) != 2 {
		t.Fatalf("got %d rules, want 2", len(rules))
	}

	eng, err := NewCELEngine()
	if err != nil {
		t.Fatalf("NewCELEngine: %v", err)
	}
	if err := eng.Compile(rules); err != nil {
		t.Fatalf("Compile: %v", err)
	}

	g := graph.NewGraph()
	c1, err := crn.Parse("crn:devi:aws:us-east-1:rds:instance:123:prod-db")
	if err != nil {
		t.Fatal(err)
	}
	c2, err := crn.Parse("crn:devi:gcp:us-central1:compute:instance:p1:vm-1")
	if err != nil {
		t.Fatal(err)
	}
	g.AddNode(c1, map[string]interface{}{
		"data_classification": "PII",
		"tags":                map[string]any{"env": "prod"},
	})
	g.AddNode(c2, map[string]interface{}{
		"tags": map[string]any{"env": "dev"},
	})

	for n := range g.GetNodes() {
		n.Cost = 250.0
		evalCtx := EvalContextFromNode(n)
		matches, err := eng.Evaluate(context.Background(), evalCtx)
		if err != nil {
			t.Fatalf("Evaluate(%s): %v", evalCtx.ID, err)
		}
		if evalCtx.Provider == "aws" {
			if len(matches) != 2 {
				t.Fatalf("expected 2 matches on AWS PII untagged node, got %d (%+v)", len(matches), matches)
			}
			if matches[0].ID != "protect-pii" || matches[0].Action != "block" {
				t.Fatalf("expected highest priority match protect-pii/block, got %+v", matches[0])
			}
		} else if evalCtx.Provider == "gcp" {
			if len(matches) != 0 {
				t.Fatalf("expected 0 matches on GCP node (aws provider filter), got %d (%+v)", len(matches), matches)
			}
		}
	}
}

func TestCELCompileRejectsInvalidSyntaxAndNonBool(t *testing.T) {
	eng, err := NewCELEngine()
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.Compile([]DynamicRule{{ID: "bad-syntax", Expression: "cost ==== 10"}}); err == nil {
		t.Fatal("expected CEL compilation error for invalid operator '===='")
	}
	if err := eng.Compile([]DynamicRule{{ID: "non-bool", Expression: "cost + 1.0"}}); err == nil {
		t.Fatal("expected CEL compilation error for non-bool expression")
	}
}

func TestRegistryStarterPolicyPacksCompileCleanly(t *testing.T) {
	packs, err := filepath.Glob(filepath.Join("..", "..", "..", "..", "cloudslash-registry", "policies", "*", "rules.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(packs) < 5 {
		t.Fatalf("expected at least 5 registry policy packs, found %d: %v", len(packs), packs)
	}
	eng, err := NewCELEngine()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range packs {
		rules, err := LoadRulesFromFile(p)
		if err != nil {
			t.Fatalf("LoadRulesFromFile(%s): %v", p, err)
		}
		if len(rules) == 0 {
			t.Fatalf("policy pack %s has 0 rules", p)
		}
		if err := eng.Compile(rules); err != nil {
			t.Fatalf("policy pack %s failed CEL compile: %v", p, err)
		}
	}
}
