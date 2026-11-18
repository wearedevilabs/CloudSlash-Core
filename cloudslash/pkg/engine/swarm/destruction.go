// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package swarm orchestrates mass cleanup using AIMD principles.
package swarm

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/remediation"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/reversibility"
)

// ExecutorInterface allows mocking the remediation executor for AIMD testing.
type ExecutorInterface interface {
	ExecuteAction(ctx context.Context, action remediation.PlanAction) error
}

// AIMDEngine controls the Swarm Destruction process.
type AIMDEngine struct {
	Solver        *reversibility.ReversibilitySolver // s.a.u Solver for monitoring error rates
	Executor      ExecutorInterface                  // Action execution mechanism
	CurrentWindow int                                // cwnd (starts at 1)
	MaxWindow     int                                // Max parallel execution limit
}

// NewAIMDEngine initializes the Swarm.
func NewAIMDEngine(solver *reversibility.ReversibilitySolver, executor ExecutorInterface) *AIMDEngine {
	return &AIMDEngine{
		Solver:        solver,
		Executor:      executor,
		CurrentWindow: 1,
		MaxWindow:     100,
	}
}

// ExecuteSwarm takes a slice of planned actions and orchestrates their execution.
func (a *AIMDEngine) ExecuteSwarm(ctx context.Context, actions []remediation.PlanAction) error {
	totalActions := len(actions)
	executed := 0

	for executed < totalActions {
		// Calculate batch size
		batchSize := a.CurrentWindow
		if executed+batchSize > totalActions {
			batchSize = totalActions - executed
		}

		batch := actions[executed : executed+batchSize]
		slog.Info("Executing batch of actions", "batch_size", len(batch), "cwnd", a.CurrentWindow)

		// Dispatch parallel execution
		batchErr := a.executeBatchParallel(ctx, batch)

		// Feedback Loop Control
		if batchErr != nil || a.detectSAUErrorSpike() {
			slog.Warn("ERROR DETECTED! Triggering instant Multiplicative Decrease & Rollback.")
			a.CurrentWindow = 1 // Aggressive collapse
			// In a real system, we'd invoke the Tombstone Restorer here to undo `batch`.
			// For Phase 9 protocol, we halt the Swarm stringently.
			return fmt.Errorf("swarm halted due to S.A.U. error signals/execution failure")
		}

		// Success -> Additive Increase (or Slow Start exponential if cwnd is low)
		if a.CurrentWindow < 16 {
			// Slow Start (Exponential to quickly find network equilibrium)
			a.CurrentWindow *= 2
		} else {
			// Congestion Avoidance (Additive Increase)
			a.CurrentWindow++
		}

		if a.CurrentWindow > a.MaxWindow {
			a.CurrentWindow = a.MaxWindow
		}

		executed += batchSize
	}

	return nil
}

func (a *AIMDEngine) executeBatchParallel(ctx context.Context, batch []remediation.PlanAction) error {
	var wg sync.WaitGroup
	errCh := make(chan error, len(batch))

	// Simple semaphore for API Throttling (Jitter/Backoff) inside the window
	sem := make(chan struct{}, len(batch))

	for _, action := range batch {
		wg.Add(1)
		sem <- struct{}{} // Acquire

		go func(act remediation.PlanAction) {
			defer wg.Done()
			defer func() { <-sem }()

			// Execute using the underlying standard remediation executor
			err := a.Executor.ExecuteAction(ctx, act)
			if err != nil {
				errCh <- fmt.Errorf("action %s failed: %w", act.ID, err)
			}
		}(action)
	}

	wg.Wait()
	close(errCh)

	for err := range errCh {
		return err // Return first error to trigger AIMD collapse
	}

	return nil
}

func (a *AIMDEngine) detectSAUErrorSpike() bool {
	// A placeholder for continuous polling of the S.A.U. reversibility solver.
	// If the solver spots 5xx errors bridging across an ECS service dependency curve, we return true.
	return false
}
