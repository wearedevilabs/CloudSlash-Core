// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package planexec provides the local, plan-level mutation boundary. Hosted
// workers must never import this package or receive a LocalAdapter.
package planexec

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/core"
)

var (
	ErrUnavailable = errors.New("plan execution: local adapter, authorizer, and durable journal are required")
	ErrDrift       = errors.New("plan execution: target changed since preflight")
	ErrUnprepared  = errors.New("plan execution: adapter did not prove compensation")
)

// Observation is a fresh, read-only fingerprint of the target state. It must
// cover every field used by the action's precondition and compensation.
type Observation struct {
	Digest string
}

// Prepared refers to adapter-owned durable rollback material. Prepare must
// prove that Compensate can restore the baseline before any Apply is called.
// A human-readable rollback kind in a signed plan is not sufficient proof.
type Prepared struct {
	BaselineDigest  string
	CompensationRef string
	ProofDigest     string
}

// LocalAdapter is an explicitly installed local executor, separate from
// read-only source plugins. Compensate must be idempotent and must handle an
// Apply that returned an error after partially changing external state.
type LocalAdapter interface {
	ID() string
	Observe(context.Context, core.PlanAction) (Observation, error)
	Prepare(context.Context, core.PlanAction, Observation) (Prepared, error)
	Apply(context.Context, core.PlanAction, Prepared) error
	VerifyApplied(context.Context, core.PlanAction, Prepared) error
	Compensate(context.Context, core.PlanAction, Prepared) error
}

// Authorizer checks policy, approvals, and blast radius against the entire
// verified plan and its prepared actions. It cannot authorize one action at a
// time after earlier actions have already changed infrastructure.
type Authorizer interface {
	Authorize(context.Context, core.Plan, []Prepared) error
}

type State string

const (
	Succeeded                  State = "succeeded"
	FailedBeforeChange         State = "failed_before_change"
	RolledBack                 State = "rolled_back"
	RollbackFailed             State = "rollback_failed"
	ManualInterventionRequired State = "manual_intervention_required"
)

type Result struct {
	PlanDigest  string `json:"plan_digest"`
	State       State  `json:"state"`
	Applied     int    `json:"applied"`
	Compensated int    `json:"compensated"`
}

// RunSigned verifies the signed handoff, prepares every target, obtains one
// plan-level authorization, and opens a durable single-use journal before the
// first mutation. A failed journal write after mutation requires manual
// recovery; no subsequent action is attempted.
func RunSigned(ctx context.Context, raw []byte, publicKey ed25519.PublicKey, organizationID, planID string,
	now time.Time, adapter LocalAdapter, authorizer Authorizer, store *FileStore) (result Result, runErr error) {
	started := time.Now()
	if adapter == nil || authorizer == nil || store == nil {
		return Result{}, ErrUnavailable
	}
	plan, err := core.VerifySignedPlan(raw, publicKey, organizationID, planID, now)
	if err != nil {
		return Result{}, err
	}
	result = Result{PlanDigest: plan.Digest, State: FailedBeforeChange}
	if plan.SchemaVersion != core.ExecutablePlanSchemaVersion {
		return result, errors.New("plan execution: signed v2 executable plan required")
	}
	if err := validateShape(plan); err != nil {
		return result, err
	}
	release, err := store.lockTargets(plan)
	if err != nil {
		return result, err
	}
	defer func() {
		release(result.State == FailedBeforeChange || result.State == Succeeded || result.State == RolledBack)
	}()
	if err := ctx.Err(); err != nil {
		return result, err
	}
	prepared := make([]Prepared, len(plan.Actions))
	for i, action := range plan.Actions {
		if action.Execution == nil || action.Execution.AdapterID != adapter.ID() {
			return result, fmt.Errorf("preflight action %d: local adapter does not match signed contract", i)
		}
		observation, err := adapter.Observe(ctx, action)
		if err != nil || !validDigest(observation.Digest) || observation.Digest != action.Execution.ObservationDigest {
			return result, fmt.Errorf("preflight action %d: %w", i, nonNil(err, ErrDrift))
		}
		prepared[i], err = adapter.Prepare(ctx, action, observation)
		if err != nil || prepared[i].BaselineDigest != observation.Digest ||
			prepared[i].CompensationRef == "" || !validDigest(prepared[i].ProofDigest) {
			return result, fmt.Errorf("prepare action %d: %w", i, nonNil(err, ErrUnprepared))
		}
	}
	if err := authorizer.Authorize(ctx, plan, prepared); err != nil {
		return result, fmt.Errorf("plan authorization: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	journal, err := store.Begin(plan.Digest)
	if err != nil {
		return result, err
	}
	defer journal.Close()
	for i, action := range plan.Actions {
		if err := journal.Append(Event{Type: "prepared", ActionIndex: i, FindingID: action.FindingID,
			BaselineDigest: prepared[i].BaselineDigest, CompensationRef: prepared[i].CompensationRef,
			ProofDigest: prepared[i].ProofDigest}); err != nil {
			return result, err
		}
	}
	for i, action := range plan.Actions {
		if err := ctx.Err(); err != nil {
			return rollback(ctx, result, journal, adapter, plan.Actions, prepared, i-1, err)
		}
		observation, err := adapter.Observe(ctx, action)
		if err != nil || observation.Digest != prepared[i].BaselineDigest {
			return rollback(ctx, result, journal, adapter, plan.Actions, prepared, i-1, ErrDrift)
		}
		// Observation may block long enough for cancellation or plan expiry.
		// Recheck both at the mutation boundary, even if an adapter ignores ctx.
		if err := ctx.Err(); err != nil {
			return rollback(ctx, result, journal, adapter, plan.Actions, prepared, i-1, err)
		}
		if _, err := core.VerifySignedPlan(raw, publicKey, organizationID, planID, now.Add(time.Since(started))); err != nil {
			return rollback(ctx, result, journal, adapter, plan.Actions, prepared, i-1, err)
		}
		if err := journal.Append(Event{Type: "apply_started", ActionIndex: i, FindingID: action.FindingID}); err != nil {
			if result.Applied > 0 {
				result.State = ManualInterventionRequired
			}
			return result, err
		}
		// Apply may mutate before returning an error. Include the current action
		// in compensation for both Apply and verification failures.
		// Keep ownership even if an adapter panics or exits its goroutine.
		result.State = ManualInterventionRequired
		applyErr := adapter.Apply(ctx, action, prepared[i])
		if applyErr == nil {
			applyErr = adapter.VerifyApplied(ctx, action, prepared[i])
		}
		if applyErr != nil {
			return rollback(ctx, result, journal, adapter, plan.Actions, prepared, i, applyErr)
		}
		result.Applied++
		if err := journal.Append(Event{Type: "apply_verified", ActionIndex: i, FindingID: action.FindingID}); err != nil {
			result.State = ManualInterventionRequired
			return result, fmt.Errorf("action changed but journal failed: %w", err)
		}
	}
	if err := journal.Append(Event{Type: "succeeded"}); err != nil {
		result.State = ManualInterventionRequired
		return result, fmt.Errorf("completion journal failed: %w", err)
	}
	result.State = Succeeded
	return result, nil
}

func validateShape(plan core.Plan) error {
	// The current signed-plan format has no dependency DAG. Until it does,
	// one plan may target each resource at most once and has a bounded blast
	// radius. Multiple actions on one target need explicit ordering semantics.
	if len(plan.Actions) > 100 {
		return errors.New("plan execution: more than 100 actions require a smaller plan")
	}
	targets := make(map[string]struct{}, len(plan.Actions))
	for _, action := range plan.Actions {
		if _, exists := targets[action.CRN]; exists {
			return errors.New("plan execution: multiple actions on one target require dependency semantics")
		}
		targets[action.CRN] = struct{}{}
	}
	return nil
}

func rollback(ctx context.Context, result Result, journal *Journal, adapter LocalAdapter,
	actions []core.PlanAction, prepared []Prepared, last int, cause error) (Result, error) {
	if last < 0 {
		if err := journal.Append(Event{Type: "failed_before_change"}); err != nil {
			result.State = ManualInterventionRequired
			return result, errors.Join(cause, err)
		}
		return result, cause
	}
	result.State = RolledBack
	// The caller may be cancelled. Compensation gets a bounded independent
	// context so cancellation does not abandon a partially changed plan.
	recoveryCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	var recoveryErrors error
	for i := last; i >= 0; i-- {
		action := actions[i]
		if err := journal.Append(Event{Type: "compensation_started", ActionIndex: i, FindingID: action.FindingID}); err != nil {
			result.State = ManualInterventionRequired
			return result, errors.Join(cause, err)
		}
		if err := adapter.Compensate(recoveryCtx, action, prepared[i]); err != nil {
			result.State = RollbackFailed
			if journalErr := journal.Append(Event{Type: "compensation_failed", ActionIndex: i, FindingID: action.FindingID}); journalErr != nil {
				result.State = ManualInterventionRequired
				return result, errors.Join(cause, recoveryErrors, err, journalErr)
			}
			recoveryErrors = errors.Join(recoveryErrors, err)
			continue
		}
		observed, err := adapter.Observe(recoveryCtx, action)
		if err != nil || observed.Digest != prepared[i].BaselineDigest {
			result.State = RollbackFailed
			if journalErr := journal.Append(Event{Type: "compensation_unverified", ActionIndex: i, FindingID: action.FindingID}); journalErr != nil {
				result.State = ManualInterventionRequired
				return result, errors.Join(cause, recoveryErrors, nonNil(err, ErrDrift), journalErr)
			}
			recoveryErrors = errors.Join(recoveryErrors, nonNil(err, ErrDrift))
			continue
		}
		result.Compensated++
		if err := journal.Append(Event{Type: "compensation_verified", ActionIndex: i, FindingID: action.FindingID}); err != nil {
			result.State = ManualInterventionRequired
			return result, errors.Join(cause, recoveryErrors, err)
		}
	}
	terminal := "rolled_back"
	if result.State == RollbackFailed {
		terminal = "rollback_failed"
	}
	if err := journal.Append(Event{Type: terminal}); err != nil {
		result.State = ManualInterventionRequired
		return result, errors.Join(cause, recoveryErrors, err)
	}
	return result, errors.Join(cause, recoveryErrors)
}

func nonNil(err, fallback error) error {
	if err != nil {
		return err
	}
	return fallback
}
