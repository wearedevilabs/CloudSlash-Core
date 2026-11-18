// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package swarm

import (
	"context"
	"errors"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/policy"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/remediation"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/crdt"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// Executable is the behaviour interface the Saga gate requires.
// remediation.PlanAction is pure data; ExecutorAdapter adapts it at the seam.
type Executable interface {
	Execute(ctx context.Context) error
	Rollback(ctx context.Context) error
}

var ErrExecutorUnavailable = errors.New("no provider executor is attached to this saga action")

// ExecutorAdapter adapts a pure-data PlanAction into a Saga-compatible Executable.
// Provider plugins are the actual executors; this adapter is the seam between
// the core's remediation plan and whatever plugin carries it out.
type ExecutorAdapter struct {
	Action remediation.PlanAction
}

// Execute fails closed until a provider executor is attached. Reporting a
// successful mutation from this placeholder would corrupt the audit trail.
func (a *ExecutorAdapter) Execute(ctx context.Context) error {
	_ = a.Action
	return ErrExecutorUnavailable
}

// Rollback runs the compensating operation for the action, undoing its effects.
func (a *ExecutorAdapter) Rollback(ctx context.Context) error {
	_ = a.Action
	return ErrExecutorUnavailable
}

// BuildSagaFromAction wraps one PlanAction into a crdt.Saga via the adapter.
// The CRDT DeltaState records the lifecycle transition so any crash results in
// a deterministic, LWW-convergent rollback — not silent data loss.
func BuildSagaFromAction(resourceCRN string, action remediation.PlanAction) *crdt.Saga {
	adapter := &ExecutorAdapter{Action: action}
	state := crdt.NewDeltaState(resourceCRN)
	saga := crdt.NewSaga(resourceCRN)

	saga.AddStep(
		// Forward: lock state, call AWS API via adapter.
		func(ctx context.Context) error {
			state.Apply(crdt.Delta{
				Field: "status",
				Value: "executing",
				TS:    time.Now().UnixNano(),
			})
			return adapter.Execute(ctx)
		},
		// Compensate: unwind state, call AWS rollback via adapter.
		func(ctx context.Context) error {
			state.Apply(crdt.Delta{
				Field: "status",
				Value: "rolled_back",
				TS:    time.Now().UnixNano(),
			})
			return adapter.Rollback(ctx)
		},
	)

	return saga
}

// SortActionsByDAG sorts the actions topologically (dependents first).
func SortActionsByDAG(actions []remediation.PlanAction, g *graph.Graph) error {
	sortedNodes, err := g.TopologicalSort(nil)
	if err != nil {
		return err
	}

	rank := make(map[string]int)
	for i, n := range sortedNodes {
		rank[n.CRN.String()] = i
	}

	getCRN := func(a remediation.PlanAction) string {
		if t, ok := a.Parameters["target_crn"].(string); ok {
			return t
		}
		return a.ID
	}

	actionRank := func(a remediation.PlanAction) int {
		r, ok := rank[getCRN(a)]
		if !ok {
			return 999999
		}
		return r
	}

	for i := 0; i < len(actions); i++ {
		for j := i + 1; j < len(actions); j++ {
			if actionRank(actions[i]) < actionRank(actions[j]) {
				actions[i], actions[j] = actions[j], actions[i]
			}
		}
	}
	return nil
}

// ExecuteSagaBatch runs each PlanAction through its own CRDT Saga, sequentially.
// If any Saga fails, its own Execute() method automatically runs reverse compensation steps
// in Saga order. We then abort to avoid cascading mutations on partially-healed infra.
func ExecuteSagaBatch(ctx context.Context, actions []remediation.PlanAction) []error {
	for _, action := range actions {
		crnStr := action.ID
		if t, ok := action.Parameters["target_crn"].(string); ok {
			crnStr = t
		}

		// --- DAG INTERCEPTOR ---
		// Extra safeguard in case a non-S.A.U. loop tries to mutate resources manually.
		evalCtx := policy.EvaluationContext{
			ID:             crnStr,
			Kind:           "unknown_in_saga", // Typically we need the graph here, but fallback.
			Intent:         "EXECUTE_SAGA",
			TargetLocation: "unknown",
			Resource:       action.Parameters,
		}

		matches, err := policy.GetGlobalEngine().Evaluate(ctx, evalCtx)
		if err == nil && len(matches) > 0 {
			for _, m := range matches {
				if m.Action == "block" && m.EnforcementMode == "enforcing" {
					return []error{ErrPolicyBlock}
				}
			}
		}

		saga := BuildSagaFromAction(crnStr, action)

		if err := saga.Execute(ctx); err != nil {
			// saga.Execute already ran its own reverse compensation.
			// Abort — do not proceed with remaining actions.
			return []error{err}
		}
	}
	return nil
}
