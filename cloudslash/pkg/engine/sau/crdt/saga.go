// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package crdt

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/telemetry"
	"go.opentelemetry.io/otel/attribute"
)

// StepFn is a single saga step (forward or compensating).
type StepFn func(ctx context.Context) error

// step holds a forward action and its compensating transaction.
type step struct {
	forward    StepFn
	compensate StepFn
}

// Saga is an ordered sequence of (forward, compensate) pairs.
// Execute runs all forwards in order; on any failure it unwinds by running
// compensating transactions in reverse order.
//
// Compensation is best effort and failures are returned to the caller. A failed
// forward step may have partially changed external state; its implementation
// must reconcile that ambiguity. CRDT convergence does not undo cloud mutations.
type Saga struct {
	id    string
	steps []step
}

// NewSaga creates a Saga identified by id (typically the CRN being tombstoned).
func NewSaga(id string) *Saga {
	return &Saga{id: id}
}

// AddStep appends a forward+compensate pair to the saga.
func (s *Saga) AddStep(forward, compensate StepFn) {
	s.steps = append(s.steps, step{forward: forward, compensate: compensate})
}

func (s *Saga) Execute(ctx context.Context) error {
	ctx, span := telemetry.StartSpan(ctx, "crdt", telemetry.SpanSagaExecute,
		attribute.String("saga.id", s.id),
		attribute.Int("saga.step_count", len(s.steps)))
	defer span.End()

	for i, step := range s.steps {
		if step.forward == nil || step.compensate == nil {
			return fmt.Errorf("saga %s: step %d requires forward and compensation functions", s.id, i)
		}
	}
	completed := 0
	for i, st := range s.steps {
		stepCtx, stepSpan := telemetry.StartSpan(ctx, "crdt", fmt.Sprintf("StepForward-%d", i),
			attribute.Int("step.index", i),
			attribute.String("saga.id", s.id))

		err := stepCtx.Err()
		if err == nil {
			err = st.forward(stepCtx)
		}
		if err != nil {
			telemetry.RecordError(stepSpan, err)
			stepSpan.End()

			// Accumulate all compensation failures into a single aggregate error.
			var unwindErrs error
			// Cancellation stops forward work but must not automatically cancel undo.
			rollbackCtx, cancelRollback := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
			defer cancelRollback()
			// Unwind: compensate completed steps in reverse order.
			for j := i - 1; j >= 0; j-- {
				compCtx, compSpan := telemetry.StartSpan(rollbackCtx, "crdt", fmt.Sprintf("StepCompensate-%d", j),
					attribute.Int("step.index", j),
					attribute.String("saga.id", s.id))

				if compErr := s.steps[j].compensate(compCtx); compErr != nil {
					telemetry.RecordError(compSpan, compErr)
					unwindErrs = errors.Join(unwindErrs, fmt.Errorf("saga %s: compensate step %d failed: %w", s.id, j, compErr))
				}
				compSpan.End()
			}
			if unwindErrs != nil {
				err = fmt.Errorf("saga %s: step %d failed: %w, during unwind encountered errors: %w", s.id, i, err, unwindErrs)
				telemetry.RecordError(span, err)
				return err
			}
			telemetry.RecordError(span, err)
			return fmt.Errorf("saga %s: step %d failed: %w", s.id, i, err)
		}

		stepSpan.End()
		completed++
	}

	span.SetAttributes(attribute.Int("saga.completed_steps", completed))
	return nil
}
