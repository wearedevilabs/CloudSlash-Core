package planexec

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/core"
)

func interruptedJournal(t *testing.T, store *FileStore, plan core.Plan) {
	t.Helper()
	journal, err := store.Begin(plan.Digest)
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()
	for i, action := range plan.Actions {
		if err := journal.Append(Event{Type: "prepared", ActionIndex: i, FindingID: action.FindingID,
			BaselineDigest: action.Execution.ObservationDigest, CompensationRef: action.FindingID, ProofDigest: proofDigest}); err != nil {
			t.Fatal(err)
		}
	}
	for i, action := range plan.Actions {
		if err := journal.Append(Event{Type: "apply_started", ActionIndex: i, FindingID: action.FindingID}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRecoveryRestoresInterruptedMutationsWithoutReplay(t *testing.T) {
	raw, key, plan, _ := signedFixture(t)
	store := &FileStore{Dir: filepath.Join(t.TempDir(), "journal")}
	interruptedJournal(t, store, plan)
	adapter := newAdapter()
	for _, action := range plan.Actions {
		adapter.state[action.FindingID] = changedDigest
	}
	result, err := RecoverSigned(context.Background(), raw, key, "org-a", "plan-a", adapter, testAuthorizer{}, store)
	if err != nil || result.State != RolledBack || result.Compensated != 2 || adapter.applyCount != 0 {
		t.Fatalf("recovery: %+v, %v, apply calls=%d", result, err, adapter.applyCount)
	}
	for i, action := range plan.Actions {
		if adapter.state[action.FindingID] != action.Execution.ObservationDigest {
			t.Fatal("baseline not restored")
		}
		if adapter.order[len(plan.Actions)-1-i] != "compensate:"+action.FindingID {
			t.Fatal("wrong compensation order")
		}
	}
	result, err = RecoverSigned(context.Background(), raw, key, "org-a", "plan-a", adapter, testAuthorizer{}, store)
	if err != nil || result.State != RolledBack || adapter.compCount != 2 {
		t.Fatalf("replayed compensation: %+v, %v", result, err)
	}
}

func TestRecoveryRetriesOnlyFailedCompensation(t *testing.T) {
	raw, key, plan, now := signedFixture(t)
	store := &FileStore{Dir: filepath.Join(t.TempDir(), "journal")}
	adapter := newAdapter()
	adapter.failApply, adapter.failCompensate = 2, 1
	result, err := RunSigned(context.Background(), raw, key, "org-a", "plan-a", now, adapter, testAuthorizer{}, store)
	if err == nil || result.State != RollbackFailed {
		t.Fatalf("fixture: %+v, %v", result, err)
	}
	result, err = RecoverSigned(context.Background(), raw, key, "org-a", "plan-a", adapter, testAuthorizer{}, store)
	if err != nil || result.State != RolledBack || adapter.compCount != 3 || adapter.applyCount != 2 {
		t.Fatalf("retry: %+v, %v, calls=%v", result, err, adapter.order)
	}
	for _, action := range plan.Actions {
		if adapter.state[action.FindingID] != action.Execution.ObservationDigest {
			t.Fatal("baseline not restored")
		}
	}
}

func TestRecoveryRefusesInvalidTerminalHistory(t *testing.T) {
	for _, typ := range []string{"rolled_back", "failed_before_change", "succeeded"} {
		t.Run(typ, func(t *testing.T) {
			raw, key, plan, _ := signedFixture(t)
			store := &FileStore{Dir: filepath.Join(t.TempDir(), "journal")}
			interruptedJournal(t, store, plan)
			journal, _, err := store.resume(plan.Digest)
			if err != nil {
				t.Fatal(err)
			}
			if err := journal.Append(Event{Type: typ}); err != nil {
				t.Fatal(err)
			}
			journal.Close()
			adapter := newAdapter()
			result, err := RecoverSigned(context.Background(), raw, key, "org-a", "plan-a", adapter, testAuthorizer{}, store)
			if err == nil || result.State != ManualInterventionRequired || adapter.compCount != 0 {
				t.Fatalf("invalid history: %+v, %v", result, err)
			}
		})
	}
}

func TestRecoveryRefusesSuccessAndUnauthorizedCaller(t *testing.T) {
	raw, key, plan, now := signedFixture(t)
	store := &FileStore{Dir: filepath.Join(t.TempDir(), "journal")}
	adapter := newAdapter()
	if _, err := RunSigned(context.Background(), raw, key, "org-a", "plan-a", now, adapter, testAuthorizer{}, store); err != nil {
		t.Fatal(err)
	}
	if _, err := RecoverSigned(context.Background(), raw, key, "org-a", "plan-a", adapter, testAuthorizer{}, store); err == nil || adapter.compCount != 0 {
		t.Fatalf("undid success: %v", err)
	}
	other := plan
	other.Digest = changedDigest
	unlock, err := store.lockTargets(other)
	if err != nil {
		t.Fatalf("successful recovery inspection retained target ownership: %v", err)
	}
	unlock(true)
	store = &FileStore{Dir: filepath.Join(t.TempDir(), "journal")}
	interruptedJournal(t, store, plan)
	denied := errors.New("denied")
	if _, err := RecoverSigned(context.Background(), raw, key, "org-a", "plan-a", adapter, testAuthorizer{err: denied}, store); !errors.Is(err, denied) || adapter.compCount != 0 {
		t.Fatalf("unauthorized recovery: %v", err)
	}
	if _, err := RecoverSigned(context.Background(), raw, key, "other-org", "plan-a", adapter, testAuthorizer{}, store); err == nil {
		t.Fatal("wrong organization recovered")
	}
}

func TestTargetLocksRejectConflictingPlansAndRelease(t *testing.T) {
	raw, key, plan, now := signedFixture(t)
	store := &FileStore{Dir: filepath.Join(t.TempDir(), "journal")}
	release, err := store.lockTargets(plan)
	if err != nil {
		t.Fatal(err)
	}
	defer release(true)
	adapter := newAdapter()
	if _, err := RunSigned(context.Background(), raw, key, "org-a", "plan-a", now, adapter, testAuthorizer{}, store); !errors.Is(err, ErrTargetBusy) || adapter.applyCount != 0 {
		t.Fatalf("concurrent mutation: %v", err)
	}
	other := plan
	other.Digest = changedDigest
	if unlock, err := store.lockTargets(other); !errors.Is(err, ErrTargetBusy) {
		if unlock != nil {
			unlock(true)
		}
		t.Fatalf("different plan bypassed target lock: %v", err)
	}
	release(true)
	if _, err := RunSigned(context.Background(), raw, key, "org-a", "plan-a", now, adapter, testAuthorizer{}, store); err != nil {
		t.Fatalf("lock not released: %v", err)
	}
}

type cancelingAdapter struct {
	*testAdapter
	cancel           context.CancelFunc
	recoveryObserved bool
}

func (a *cancelingAdapter) Observe(ctx context.Context, action core.PlanAction) (Observation, error) {
	observation, err := a.testAdapter.Observe(ctx, action)
	if a.applyCount == 1 && a.compCount == 0 {
		a.cancel()
	}
	return observation, err
}

func (a *cancelingAdapter) Compensate(ctx context.Context, action core.PlanAction, prepared Prepared) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if _, ok := ctx.Deadline(); !ok {
		return errors.New("unbounded compensation")
	}
	a.recoveryObserved = true
	return a.testAdapter.Compensate(ctx, action, prepared)
}

func TestCancellationDuringObservationPreventsNextMutationAndRestoresPrior(t *testing.T) {
	raw, key, _, now := signedFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	adapter := &cancelingAdapter{testAdapter: newAdapter(), cancel: cancel}
	result, err := RunSigned(ctx, raw, key, "org-a", "plan-a", now, adapter, testAuthorizer{}, &FileStore{Dir: filepath.Join(t.TempDir(), "journal")})
	if !errors.Is(err, context.Canceled) || result.State != RolledBack || adapter.applyCount != 1 || adapter.compCount != 1 || !adapter.recoveryObserved {
		t.Fatalf("cancellation: %+v, %v, calls=%v", result, err, adapter.order)
	}
}

func TestExpiredPlanCanRecoverButCannotExecute(t *testing.T) {
	raw, key, plan, _ := signedFixtureAt(t, time.Now().UTC().Add(-2*time.Hour))
	store := &FileStore{Dir: filepath.Join(t.TempDir(), "journal")}
	adapter := newAdapter()
	if _, err := RunSigned(context.Background(), raw, key, "org-a", "plan-a", time.Now(), adapter, testAuthorizer{}, store); err == nil || adapter.applyCount != 0 {
		t.Fatalf("expired execution: %v", err)
	}
	interruptedJournal(t, store, plan)
	for _, action := range plan.Actions {
		adapter.state[action.FindingID] = changedDigest
	}
	result, err := RecoverSigned(context.Background(), raw, key, "org-a", "plan-a", adapter, testAuthorizer{}, store)
	if err != nil || result.State != RolledBack || adapter.compCount != 2 {
		t.Fatalf("expired recovery: %+v, %v", result, err)
	}
}
