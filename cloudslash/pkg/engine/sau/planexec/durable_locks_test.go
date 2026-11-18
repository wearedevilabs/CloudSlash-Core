package planexec

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DrSkyle/cloudslash/v2/pkg/core"
)

func TestUnresolvedTargetSurvivesProcessLockRelease(t *testing.T) {
	store := &FileStore{Dir: filepath.Join(t.TempDir(), "journal")}
	plan := core.Plan{Digest: "sha256:" + strings.Repeat("a", 64), Actions: []core.PlanAction{{CRN: "target-one"}}}
	release, err := store.lockTargets(plan)
	if err != nil {
		t.Fatal(err)
	}
	// Closing the kernel lock without reconciliation models process exit.
	release(false)
	other := plan
	other.Digest = "sha256:" + strings.Repeat("b", 64)
	for _, candidate := range []core.Plan{other, plan} {
		if unlock, err := (&FileStore{Dir: store.Dir}).lockTargets(candidate); !errors.Is(err, ErrTargetBusy) {
			if unlock != nil {
				unlock(false)
			}
			t.Fatalf("unresolved target admitted a new execution: %v", err)
		}
	}
	recover, err := store.lockTargets(plan, true)
	if err != nil {
		t.Fatal(err)
	}
	recover(true)
	unlock, err := store.lockTargets(other)
	if err != nil {
		t.Fatalf("reconciled target remained unavailable: %v", err)
	}
	unlock(true)
}

type panickingAdapter struct {
	*testAdapter
	duringRecovery bool
}

func (a *panickingAdapter) Apply(ctx context.Context, action core.PlanAction, prepared Prepared) error {
	_ = a.testAdapter.Apply(ctx, action, prepared)
	panic("interrupted after mutation")
}

func (a *panickingAdapter) Compensate(ctx context.Context, action core.PlanAction, prepared Prepared) error {
	if a.duringRecovery {
		panic("interrupted compensation")
	}
	return a.testAdapter.Compensate(ctx, action, prepared)
}

func TestAdapterPanicRetainsOwnership(t *testing.T) {
	for _, recovery := range []bool{false, true} {
		t.Run(fmt.Sprint("recovery=", recovery), func(t *testing.T) {
			raw, key, plan, now := signedFixture(t)
			store := &FileStore{Dir: filepath.Join(t.TempDir(), "journal")}
			adapter := &panickingAdapter{testAdapter: newAdapter(), duringRecovery: recovery}
			if recovery {
				interruptedJournal(t, store, plan)
			}
			func() {
				defer func() {
					if recover() == nil {
						t.Fatal("expected adapter panic")
					}
				}()
				if recovery {
					_, _ = RecoverSigned(context.Background(), raw, key, "org-a", "plan-a", adapter, testAuthorizer{}, store)
				} else {
					_, _ = RunSigned(context.Background(), raw, key, "org-a", "plan-a", now, adapter, testAuthorizer{}, store)
				}
			}()
			other := plan
			other.Digest = changedDigest
			unlock, err := store.lockTargets(other)
			if unlock != nil {
				unlock(false)
			}
			if !errors.Is(err, ErrTargetBusy) {
				t.Fatalf("panic released unresolved ownership: %v", err)
			}
		})
	}
}
