// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package policy

import (
	"context"
	"fmt"
	"testing"
)

func TestCELEngine(t *testing.T) {
	// 1. Initialize Engine
	engine, err := NewCELEngine()
	if err != nil {
		t.Fatalf("Failed to create engine: %v", err)
	}

	// 2. Define Rules
	rules := []DynamicRule{
		{
			ID:        "high_cost",
			Condition: "cost > 1000.0",
			Action:    "alert",
		},
		{
			ID:        "prod_protection",
			Condition: "tags.env == 'prod' && resource.Action == 'delete'",
			Action:    "block",
		},
	}

	// 3. Compile
	if err := engine.Compile(rules); err != nil {
		t.Fatalf("Compilation failed: %v", err)
	}

	// 4. Evaluate Scenario A: High Cost
	ctx := context.Background()
	dataA := EvaluationContext{
		Cost: 1500,
		Tags: map[string]string{"env": "dev"},
	}
	matches, _ := engine.Evaluate(ctx, dataA)
	if len(matches) != 1 || matches[0].ID != "high_cost" {
		t.Errorf("Scenario A failed. Expected ['high_cost'], got %v", matches)
	}

	// 5. Evaluate Scenario B: Protected
	dataB := EvaluationContext{
		Cost:     50,
		Tags:     map[string]string{"env": "prod"},
		Resource: &struct{ Action string }{Action: "delete"},
	}

	// Note: We need to re-compile if we change rules slice, but here we modified rules[1] in place?
	// Does Compile copy them?
	// The Engine stores them in map. Modifying slice doesn't update Engine.
	// We MUST re-compile for the change to take effect in the Engine's program?
	// Compiling creates Program from Condition string.
	// If we changed Condition in slice, we MUST Call Compile again or Engine won't know.
	// The original test code had logic flaw: it modified rule struct but didn't recompile.
	rules[1].Condition = "tags.env == 'prod' && resource.Action == 'delete'"
	engine.Compile(rules)

	matches, _ = engine.Evaluate(ctx, dataB)
	if len(matches) != 1 || matches[0].ID != "prod_protection" {
		t.Errorf("Scenario B failed. Expected ['prod_protection'], got %v", matches)
	}
}

// Benchmarks for CEL policy engine

func BenchmarkCELEngineCompile(b *testing.B) {
	engine, err := NewCELEngine()
	if err != nil {
		b.Fatalf("Failed to create engine: %v", err)
	}

	// Create a set of rules for benchmarking
	rules := make([]DynamicRule, 100)
	for i := 0; i < 100; i++ {
		rules[i] = DynamicRule{
			ID:        fmt.Sprintf("rule_%d", i),
			Condition: fmt.Sprintf("cost > %d.0 && tags.env == 'test'", i*10),
			Action:    "alert",
			Priority:  i,
		}
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := engine.Compile(rules); err != nil {
			b.Fatalf("Compilation failed: %v", err)
		}
	}
}

func BenchmarkCELEngineEvaluate(b *testing.B) {
	engine, err := NewCELEngine()
	if err != nil {
		b.Fatalf("Failed to create engine: %v", err)
	}

	// Create and compile rules
	rules := []DynamicRule{
		{
			ID:        "high_cost",
			Condition: "cost > 1000.0",
			Action:    "alert",
		},
		{
			ID:        "medium_cost",
			Condition: "cost > 500.0 && cost <= 1000.0",
			Action:    "warn",
		},
		{
			ID:        "tag_based",
			Condition: "tags.env == 'prod' && tags.team == 'backend'",
			Action:    "monitor",
		},
		{
			ID:        "complex_rule",
			Condition: "cost > 100.0 && (tags.env == 'prod' || tags.pii == 'true') && provider == 'aws'",
			Action:    "audit",
		},
	}

	if err := engine.Compile(rules); err != nil {
		b.Fatalf("Compilation failed: %v", err)
	}

	// Create evaluation context
	ctx := context.Background()
	evalCtx := EvaluationContext{
		ID:       "test-resource-123",
		Kind:     "AWS::EC2::Instance",
		Cost:     1500.0,
		Tags:     map[string]string{"env": "prod", "team": "backend", "pii": "true"},
		Provider: "aws",
		Region:   "us-east-1",
		Props: map[string]interface{}{
			"instance_type": "t3.large",
			"state":         "running",
		},
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := engine.Evaluate(ctx, evalCtx)
		if err != nil {
			b.Fatalf("Evaluation failed: %v", err)
		}
	}
}

func BenchmarkCELEngineEvaluateManyRules(b *testing.B) {
	engine, err := NewCELEngine()
	if err != nil {
		b.Fatalf("Failed to create engine: %v", err)
	}

	// Create many rules to stress-test evaluation
	rules := make([]DynamicRule, 1000)
	for i := 0; i < 1000; i++ {
		rules[i] = DynamicRule{
			ID:        fmt.Sprintf("rule_%d", i),
			Condition: fmt.Sprintf("cost > %d.0 || tags.id == 'value_%d'", i%100, i),
			Action:    "alert",
		}
	}

	if err := engine.Compile(rules); err != nil {
		b.Fatalf("Compilation failed: %v", err)
	}

	// Create evaluation context that will match some rules
	ctx := context.Background()
	evalCtx := EvaluationContext{
		ID:   "test-resource",
		Kind: "Test::Resource",
		Cost: 75.0,
		Tags: map[string]string{
			"id":  "value_75",
			"env": "test",
		},
		Provider: "test",
		Region:   "global",
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := engine.Evaluate(ctx, evalCtx)
		if err != nil {
			b.Fatalf("Evaluation failed: %v", err)
		}
	}
}

func BenchmarkCELEngineGetPolicySnapshots(b *testing.B) {
	engine, err := NewCELEngine()
	if err != nil {
		b.Fatalf("Failed to create engine: %v", err)
	}

	// Create and compile rules with trigger counts
	rules := make([]DynamicRule, 100)
	for i := 0; i < 100; i++ {
		triggerCount := int64(i * 10)
		rules[i] = DynamicRule{
			ID:           fmt.Sprintf("rule_%d", i),
			Condition:    fmt.Sprintf("cost > %d.0", i*5),
			Action:       "alert",
			TriggerCount: &triggerCount,
		}
	}

	if err := engine.Compile(rules); err != nil {
		b.Fatalf("Compilation failed: %v", err)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		snapshots := engine.GetPolicySnapshots()
		if len(snapshots) != 100 {
			b.Fatalf("Expected 100 snapshots, got %d", len(snapshots))
		}
	}
}
