package state

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/crdt"
)

func TestLocalLockHasOneOwnerAndSurvivesReopen(t *testing.T) {
	path := t.TempDir()
	backend, err := NewBadgerBackend(path)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	tokens := make(chan string, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if token, err := backend.Lock(context.Background(), "resource"); err == nil {
				tokens <- token
			}
		}()
	}
	wg.Wait()
	close(tokens)
	var winners []string
	for token := range tokens {
		winners = append(winners, token)
	}
	if len(winners) != 1 {
		t.Fatalf("lock owners = %d", len(winners))
	}
	if err := backend.Unlock(context.Background(), "resource", "wrong-owner"); err == nil {
		t.Fatal("wrong owner released lock")
	}
	if err := backend.Close(); err != nil {
		t.Fatal(err)
	}
	backend, err = NewBadgerBackend(path)
	if err != nil {
		t.Fatal(err)
	}
	defer backend.Close()
	if _, err := backend.Lock(context.Background(), "resource"); err == nil {
		t.Fatal("restart discarded unresolved lock")
	}
	if err := backend.Unlock(context.Background(), "resource", winners[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := backend.Lock(context.Background(), "resource"); err != nil {
		t.Fatal(err)
	}
	// Closing with a retained lock must not dereference a nil transaction.
}

func TestLocalIntentKindsAreIsolatedAndUnknownStatesNeedRecovery(t *testing.T) {
	backend, err := NewLocalBackend(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer backend.Close()
	for kind, status := range map[IntentType]string{IntentTypeSaga: "completed", IntentTypeAction: "rollback_requested"} {
		intent := crdt.NewDeltaState("resource")
		intent.Apply(crdt.Delta{Field: "status", Value: status, TS: time.Now().UnixNano()})
		if err := backend.SaveIntent(context.Background(), kind, "same-id", intent); err != nil {
			t.Fatal(err)
		}
	}
	pending, err := backend.ListPendingIntents(context.Background(), IntentTypeSaga)
	if err != nil || len(pending) != 0 {
		t.Fatalf("completed saga pending: %v %v", pending, err)
	}
	pending, err = backend.ListPendingIntents(context.Background(), IntentTypeAction)
	if err != nil || len(pending) != 1 {
		t.Fatalf("lost recovery intent: %v %v", pending, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := backend.DeleteIntent(ctx, IntentTypeAction, "same-id"); err == nil {
		t.Fatal("ignored cancellation")
	}
	if _, err := backend.LoadIntent(context.Background(), IntentTypeAction, "same-id"); err != nil {
		t.Fatal(err)
	}
}
