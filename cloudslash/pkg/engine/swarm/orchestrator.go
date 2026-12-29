// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package swarm

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/remediation"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/reversibility"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// ErrPolicyBlock is returned by ExecuteSagaBatch when a CEL policy rule blocks
// execution in enforcing mode. The orchestrator treats it as a hard stop.
var ErrPolicyBlock = errors.New("execution blocked by policy")

// AuditLedger records the audit trail for infrastructure operations.
type AuditLedger interface {
	LogDeletion(c crn.CRN, cwnd int, proof reversibility.Proof)
	LogOverride(user string, reason string)
}

// Orchestrator coordinates mass infrastructure cleanups using TCP congestion control concepts.
type Orchestrator struct {
	logger *slog.Logger
	solver *reversibility.ReversibilitySolver
	ledger AuditLedger
	graph  *graph.Graph

	mu            sync.RWMutex
	cwnd          int
	readOnlyUntil time.Time
}

func NewOrchestrator(logger *slog.Logger, solver *reversibility.ReversibilitySolver, ledger AuditLedger, g *graph.Graph) *Orchestrator {
	return &Orchestrator{
		logger: logger,
		solver: solver,
		ledger: ledger,
		graph:  g,
		cwnd:   1, // Slow Start
	}
}

// TriggerOverride puts the Swarm into a 24-hour Read-Only safety mode.
func (e *Orchestrator) TriggerOverride(user, reason string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.readOnlyUntil = time.Now().Add(24 * time.Hour)
	e.ledger.LogOverride(user, reason)
	e.logger.Warn("s.a.u Override Detected! Swarm entering 24-hour read-only mode.", "user", user)
}

// IsReadOnly reports whether the swarm is in safety lockout.
func (e *Orchestrator) IsReadOnly() bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return time.Now().Before(e.readOnlyUntil)
}

// SwarmDestroy takes a list of pre-approved remediation plans and executes them.
func (e *Orchestrator) SwarmDestroy(ctx context.Context, plans []remediation.PlanAction) error {
	if e.IsReadOnly() {
		e.logger.Warn("Swarm execution blocked (Read-Only Mode Active)")
		return fmt.Errorf("swarm is in 24-hour read-only mode due to a recent override")
	}

	// Enforce strict Topological DAG sorting
	// Dependents will be at the front, dependencies at the back
	if err := SortActionsByDAG(plans, e.graph); err != nil {
		e.logger.Warn("Failed to sort s.a.u actions topologically, reverting to default ordering", "error", err)
	}

	queue := make([]remediation.PlanAction, len(plans))
	copy(queue, plans)

	for len(queue) > 0 {
		e.mu.RLock()
		currentWindow := e.cwnd
		e.mu.RUnlock()

		// Calculate batch size
		batchSize := currentWindow
		if batchSize > len(queue) {
			batchSize = len(queue)
		}

		batch := queue[:batchSize]
		queue = queue[batchSize:]

		e.logger.Info("Dispatching Swarm Batch sequentially via Saga Pattern", "cwnd", currentWindow, "batch_size", batchSize)

		// Execute Batch using ACID Saga Bridge
		errs := ExecuteSagaBatch(ctx, batch)

		e.mu.Lock()
		if len(errs) > 0 {
			// Multiplicative Decrease (Halve window, or drop to 1 if catastrophic s.a.u block)
			e.logger.Error("s.a.u or Execution Error detected! Halving Congestion Window.")
			e.cwnd = e.cwnd / 2
			if e.cwnd < 1 {
				e.cwnd = 1
			}

			// A policy block is a hard stop: drop to cwnd=1 and abort immediately.
			for _, err := range errs {
				if errors.Is(err, ErrPolicyBlock) {
					e.logger.Error("Policy block detected. Aborting swarm batch.")
					e.cwnd = 1
					e.mu.Unlock()
					return fmt.Errorf("swarm aborted: %w", err)
				}
			}
		} else {
			// Additive Increase / Slow Start progression (1, 2, 4, 8, etc.)
			// For true AIMD, we switch to additive after a threshold.
			// We'll mimic TCP Slow Start doubling here for simplicity.
			e.cwnd = e.cwnd * 2
			if e.cwnd > 32 {
				e.cwnd = 32 // Cap
			}
		}
		e.mu.Unlock()
	}

	return nil
}

// DummyLedger for tests/initialization.
type DummyLedger struct{}

func (d *DummyLedger) LogDeletion(c crn.CRN, cwnd int, proof reversibility.Proof) {}
func (d *DummyLedger) LogOverride(user string, reason string)                     {}

// ReconcileFn is a function the Engine provides to perform a full cloud diff.
// The Orchestrator calls it on every reconciliation tick.
type ReconcileFn func(ctx context.Context) error

// StartReconciliationLoop is the Kubernetes-style background state healer.
// It runs a low-priority, rate-limit-aware full scan every `interval` and
// diffs the result against the current in-memory UniversalGraph.
//
// Use this to guarantee graph parity even when EventBridge webhooks are dropped.
//
//	orchestrator.StartReconciliationLoop(ctx, 6*time.Hour, engine.ReconcileGraph)
func (e *Orchestrator) StartReconciliationLoop(ctx context.Context, interval time.Duration, reconcile ReconcileFn) {
	if interval <= 0 {
		interval = 6 * time.Hour
	}
	go func() {
		e.logger.Info("Reconciliation Loop started", "interval", interval)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				e.logger.Info("Reconciliation Loop stopped")
				return
			case <-ticker.C:
				if e.IsReadOnly() {
					e.logger.Info("Reconciliation skipped (Swarm in read-only mode)")
					continue
				}
				e.logger.Info("Reconciliation tick: pulling live cloud state diff")
				if err := reconcile(ctx); err != nil {
					e.logger.Warn("Reconciliation diff failed", "error", err)
				} else {
					e.logger.Info("Reconciliation complete — graph healed")
				}
			}
		}
	}()
}
