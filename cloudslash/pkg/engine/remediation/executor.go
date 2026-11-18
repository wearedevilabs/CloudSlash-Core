// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package remediation

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/crdt"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// SafeRemediator defines the contract for safe resource cleanup.
// Snapshot() has been replaced by RecordState() which returns a crdt.DeltaState
// instead of a lazarus.Tombstone — s.a.u is now the sole state authority.
type SafeRemediator interface {
	// PreFlight checks if the resource is locked/protected (e.g., deletion protection).
	PreFlight(ctx context.Context, node *graph.Node) error

	// RecordState serialises current resource fields into a CRDT DeltaState
	// before any destructive operation. Replaces the Lazarus Tombstone pattern.
	RecordState(ctx context.Context, node *graph.Node) (*crdt.DeltaState, error)

	// Purge executes the actual cloud API call to stop/delete.
	Purge(ctx context.Context, node *graph.Node) error
}

// ExecutionResult tracks the outcome of a remediation attempt.
type ExecutionResult struct {
	ResourceID string
	Type       string
	Status     string // "Success", "Failed", "Skipped", "DryRun"
	Error      error
}

// Executor manages the remediation process.
// It bounds concurrent calls and reports every failed provider operation.
// This legacy path does not provide verified plan-level rollback.
type Executor struct {
	Graph    *graph.Graph
	Registry map[string]SafeRemediator
	DryRun   bool
}

// NewExecutor creates a new remediation executor.
// Signed plan execution requires a separate durable authorization protocol.
func NewExecutor(g *graph.Graph, dryRun bool) *Executor {
	return &Executor{
		Graph:    g,
		Registry: make(map[string]SafeRemediator),
		DryRun:   dryRun,
	}
}

// Register adds a remediator for a specific resource type.
func (e *Executor) Register(resourceType string, remediator SafeRemediator) {
	e.Registry[resourceType] = remediator
}

// Run executes the remediation plan.
// Each resource is preflighted before its provider mutation. In-memory state
// alone is not a recovery guarantee; provider failures require reconciliation.
func (e *Executor) Run(ctx context.Context) ([]ExecutionResult, error) {
	var results []ExecutionResult
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	if e.Graph == nil {
		return nil, errors.New("remediation graph is required")
	}

	for node := range e.Graph.GetNodes() {
		if !node.IsWaste {
			continue
		}

		remediator, ok := e.Registry[node.TypeStr()]
		if !ok {
			continue
		}

		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			// Drain the graph iterator so its producer can release resources.
			continue
		}
		wg.Add(1)
		go func(n *graph.Node, r SafeRemediator) {
			defer wg.Done()
			defer func() { <-slots }()

			res := ExecutionResult{
				ResourceID: n.IDStr(),
				Type:       n.TypeStr(),
				Status:     "Failed",
			}

			// Pre-Flight gate
			if err := r.PreFlight(ctx, n); err != nil {
				res.Error = fmt.Errorf("pre-flight check failed: %w", err)
				res.Status = "Skipped"
				mu.Lock()
				results = append(results, res)
				mu.Unlock()
				return
			}

			if e.DryRun {
				res.Status = "DryRun"
				mu.Lock()
				results = append(results, res)
				mu.Unlock()
				return
			}

			// RecordState: lock CRDT DeltaState before any destructive action.
			state, err := r.RecordState(ctx, n)
			if err == nil && state == nil {
				err = errors.New("remediator returned no recorded state")
			}
			if err != nil {
				res.Error = fmt.Errorf("state recording failed: %w", err)
				mu.Lock()
				results = append(results, res)
				mu.Unlock()
				return
			}

			if err := ctx.Err(); err != nil {
				res.Error = err
			} else {
				state.Apply(crdt.Delta{Field: "status", Value: "purging", TS: time.Now().UnixNano()})
				if err := r.Purge(ctx, n); err != nil {
					state.Apply(crdt.Delta{Field: "status", Value: "reconciliation_required", TS: time.Now().UnixNano()})
					res.Error = fmt.Errorf("provider mutation failed; reconcile resource state before retrying: %w", err)
				}
			}
			if res.Error != nil {
				mu.Lock()
				results = append(results, res)
				mu.Unlock()
				return
			}

			res.Status = "Success"
			mu.Lock()
			results = append(results, res)
			mu.Unlock()
		}(node, remediator)
	}

	wg.Wait()
	var failures error = ctx.Err()
	for _, result := range results {
		if result.Error != nil {
			failures = errors.Join(failures, fmt.Errorf("%s: %w", result.ResourceID, result.Error))
		}
	}
	return results, failures
}
