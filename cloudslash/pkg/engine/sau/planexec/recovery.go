package planexec

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/core"
)

// VerifyRecoveryPlan retains signature and source checks but allows expiration:
// expiration may forbid new actions, never recovery of an interrupted mutation.
func VerifyRecoveryPlan(raw []byte, key ed25519.PublicKey, owner, planID string) (core.Plan, error) {
	var envelope core.SignedPlan
	if len(raw) > 4<<20 || json.Unmarshal(raw, &envelope) != nil || envelope.Attestation.ExpiresAt.IsZero() {
		return core.Plan{}, errors.New("invalid recovery envelope")
	}
	return core.VerifySignedPlan(raw, key, owner, planID, envelope.Attestation.ExpiresAt.Add(-time.Nanosecond))
}

// RecoverSigned compensates an interrupted or failed rollback. It never calls
// Apply, never undoes a terminal success, and never retries completed rollback.
func RecoverSigned(ctx context.Context, raw []byte, key ed25519.PublicKey, owner, planID string,
	adapter LocalAdapter, authorizer Authorizer, store *FileStore) (result Result, recoveryErr error) {
	if adapter == nil || authorizer == nil || store == nil {
		return Result{}, ErrUnavailable
	}
	plan, err := VerifyRecoveryPlan(raw, key, owner, planID)
	if err != nil {
		return Result{}, err
	}
	result = Result{PlanDigest: plan.Digest, State: ManualInterventionRequired}
	if plan.SchemaVersion != core.ExecutablePlanSchemaVersion {
		return result, errors.New("recovery requires an executable v2 plan")
	}
	if err := validateShape(plan); err != nil {
		return result, err
	}
	for _, action := range plan.Actions {
		if action.Execution == nil || action.Execution.AdapterID != adapter.ID() {
			return result, errors.New("recovery adapter mismatch")
		}
	}
	release, err := store.lockTargets(plan, true)
	if err != nil {
		return result, err
	}
	defer func() {
		release(result.State == FailedBeforeChange || result.State == Succeeded || result.State == RolledBack)
	}()
	journal, events, err := store.resume(plan.Digest)
	if err != nil {
		return result, err
	}
	defer journal.Close()
	prepared := make([]Prepared, len(plan.Actions))
	started := make([]bool, len(plan.Actions))
	done := make([]bool, len(plan.Actions))
	verified := make([]bool, len(plan.Actions))
	compensationAttempted := false
	for n, event := range events {
		switch event.Type {
		case "plan_started":
			if n != 0 {
				return result, errors.New("duplicate start event")
			}
		case "prepared", "apply_started", "apply_verified", "compensation_started", "compensation_failed", "compensation_unverified", "compensation_verified":
			if event.Type == "compensation_started" || event.Type == "compensation_failed" || event.Type == "compensation_unverified" || event.Type == "compensation_verified" {
				compensationAttempted = true
			}
			i := event.ActionIndex
			if i < 0 || i >= len(plan.Actions) || event.FindingID != plan.Actions[i].FindingID {
				return result, errors.New("journal action binding mismatch")
			}
			switch event.Type {
			case "prepared":
				if prepared[i].CompensationRef != "" || event.BaselineDigest != plan.Actions[i].Execution.ObservationDigest || !validDigest(event.ProofDigest) || event.CompensationRef == "" {
					return result, errors.New("invalid recovery preparation")
				}
				prepared[i] = Prepared{BaselineDigest: event.BaselineDigest, CompensationRef: event.CompensationRef, ProofDigest: event.ProofDigest}
			case "apply_started":
				if prepared[i].CompensationRef == "" || started[i] {
					return result, errors.New("invalid apply event")
				}
				started[i] = true
			case "apply_verified":
				if !started[i] || verified[i] {
					return result, errors.New("invalid verification event")
				}
				verified[i] = true
				result.Applied++
			case "compensation_verified":
				if !started[i] || done[i] {
					return result, errors.New("invalid compensation event")
				}
				done[i] = true
				result.Compensated++
			default:
				if !started[i] || done[i] {
					return result, errors.New("invalid compensation sequence")
				}
			}
		case "succeeded":
			if n != len(events)-1 || compensationAttempted {
				return result, errors.New("invalid terminal success history")
			}
			for _, applied := range verified {
				if !applied {
					return result, errors.New("terminal success has unverified actions")
				}
			}
			// Nothing may be compensated, but a valid terminal journal also
			// must not leave newly acquired recovery ownership behind.
			result.State = Succeeded
			return result, errors.New("successful plans cannot be recovered as interrupted runs; create a new plan")
		case "rolled_back":
			if n != len(events)-1 {
				return result, errors.New("events after terminal rollback")
			}
			for i := range started {
				if started[i] && !done[i] {
					return result, errors.New("terminal rollback has unverified compensation")
				}
			}
			result.State = RolledBack
			return result, nil
		case "failed_before_change":
			if n != len(events)-1 {
				return result, errors.New("events after terminal failure")
			}
			for _, applied := range started {
				if applied {
					return result, errors.New("failure before change contains attempted mutation")
				}
			}
			result.State = FailedBeforeChange
			return result, nil
		case "rollback_failed", "recovery_started":
		default:
			return result, fmt.Errorf("unsupported journal event %q", event.Type)
		}
	}
	if err := authorizer.Authorize(ctx, plan, prepared); err != nil {
		return result, err
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	if err := journal.Append(Event{Type: "recovery_started"}); err != nil {
		return result, err
	}
	var failures error
	// Retain ownership through adapter panics and until the terminal journal
	// entry has been persisted, even when every compensation appears to work.
	for i := len(plan.Actions) - 1; i >= 0; i-- {
		if !started[i] || done[i] {
			continue
		}
		action := plan.Actions[i]
		if err := journal.Append(Event{Type: "compensation_started", ActionIndex: i, FindingID: action.FindingID}); err != nil {
			result.State = ManualInterventionRequired
			return result, err
		}
		err := adapter.Compensate(ctx, action, prepared[i])
		if err == nil {
			var observed Observation
			observed, err = adapter.Observe(ctx, action)
			if err == nil && observed.Digest != prepared[i].BaselineDigest {
				err = ErrDrift
			}
		}
		typ := "compensation_verified"
		if err != nil {
			typ = "compensation_failed"
			result.State = RollbackFailed
			failures = errors.Join(failures, err)
		} else {
			result.Compensated++
		}
		if err := journal.Append(Event{Type: typ, ActionIndex: i, FindingID: action.FindingID}); err != nil {
			result.State = ManualInterventionRequired
			return result, errors.Join(failures, err)
		}
	}
	terminal := "rolled_back"
	if failures != nil {
		terminal = "rollback_failed"
	}
	if err := journal.Append(Event{Type: terminal}); err != nil {
		result.State = ManualInterventionRequired
		return result, errors.Join(failures, err)
	}
	if failures == nil {
		result.State = RolledBack
	}
	return result, failures
}
