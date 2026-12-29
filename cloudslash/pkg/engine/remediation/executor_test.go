// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package remediation_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/remediation"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/crdt"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// MockRemediator implements remediation.SafeRemediator.
type MockRemediator struct {
	PurgeCalled bool
	ShouldFail  bool
}

func (r *MockRemediator) PreFlight(ctx context.Context, node *graph.Node) error {
	return nil
}

func (r *MockRemediator) RecordState(ctx context.Context, node *graph.Node) (*crdt.DeltaState, error) {
	return crdt.NewDeltaState(node.CRN.String()), nil
}

func (r *MockRemediator) Purge(ctx context.Context, node *graph.Node) error {
	r.PurgeCalled = true
	if r.ShouldFail {
		return errors.New("simulated terraform failure")
	}
	return nil
}

func TestExecutor_PurgeFailure(t *testing.T) {
	g := graph.NewGraph()
	testCRN, _ := crn.Parse("crn:devi:aws:us-east-1:123:ec2:aws_instance:waste-ec2")
	g.AddNode(testCRN, map[string]interface{}{"is_production": false})
	g.Sync()

	g.MarkWaste(testCRN, 10)
	g.Sync()

	executor := remediation.NewExecutor(g, false)
	mockRemediator := &MockRemediator{ShouldFail: true}
	executor.Register(testCRN.Type, mockRemediator)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	results, err := executor.Run(ctx)
	if err == nil {
		t.Fatal("executor must report the failed mutation to its caller")
	}

	if len(results) != 1 {
		t.Fatalf("Expected 1 result, got %d", len(results))
	}

	res := results[0]
	if res.Status != "Failed" {
		t.Errorf("Expected status Failed due to Purge error, got %s", res.Status)
	}
	if !mockRemediator.PurgeCalled {
		t.Error("Purge was not called")
	}
}

func TestExecutor_DryRun(t *testing.T) {
	g := graph.NewGraph()
	testCRN, _ := crn.Parse("crn:devi:aws:us-east-1:123:ec2:aws_instance:waste-ec2")
	g.AddNode(testCRN, map[string]interface{}{"is_production": false})
	g.Sync()
	g.MarkWaste(testCRN, 10)
	g.Sync()

	executor := remediation.NewExecutor(g, true)
	mockRemediator := &MockRemediator{}
	executor.Register(testCRN.Type, mockRemediator)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	results, err := executor.Run(ctx)
	if err != nil {
		t.Fatalf("Executor Run failed: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("Expected 1 result, got %d", len(results))
	}
	if results[0].Status != "DryRun" {
		t.Errorf("Expected DryRun status, got %s", results[0].Status)
	}
	if mockRemediator.PurgeCalled {
		t.Error("Purge should not be called in dry-run mode")
	}
}
