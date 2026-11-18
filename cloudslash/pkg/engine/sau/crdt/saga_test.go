// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package crdt_test

import (
	"context"
	"errors"
	"testing"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/crdt"
)

func TestSaga_HappyPath(t *testing.T) {
	saga := crdt.NewSaga("tombstone-i-abc")
	executed := []string{}

	saga.AddStep(
		func(ctx context.Context) error { executed = append(executed, "step1"); return nil },
		func(ctx context.Context) error { executed = append(executed, "step1-comp"); return nil },
	)
	saga.AddStep(
		func(ctx context.Context) error { executed = append(executed, "step2"); return nil },
		func(ctx context.Context) error { executed = append(executed, "step2-comp"); return nil },
	)

	if err := saga.Execute(context.Background()); err != nil {
		t.Fatalf("expected no error on happy path, got %v", err)
	}
	if len(executed) != 2 || executed[0] != "step1" || executed[1] != "step2" {
		t.Fatalf("wrong execution order: %v", executed)
	}
}

func TestSaga_CompensatesOnFailure(t *testing.T) {
	saga := crdt.NewSaga("tombstone-i-abc")
	executed := []string{}

	saga.AddStep(
		func(ctx context.Context) error { executed = append(executed, "step1"); return nil },
		func(ctx context.Context) error { executed = append(executed, "step1-comp"); return nil },
	)
	saga.AddStep(
		func(ctx context.Context) error { return errors.New("simulated failure") },
		func(ctx context.Context) error { executed = append(executed, "step2-comp"); return nil },
	)

	err := saga.Execute(context.Background())
	if err == nil {
		t.Fatal("expected saga to return error")
	}

	// step2 forward failed so step2-comp should NOT run (step2 never succeeded).
	// step1 completed so step1-comp MUST run.
	// Expected: ["step1", "step1-comp"]
	if len(executed) != 2 {
		t.Fatalf("expected 2 executed actions, got %d: %v", len(executed), executed)
	}
	if executed[0] != "step1" || executed[1] != "step1-comp" {
		t.Fatalf("wrong compensation order: %v", executed)
	}
}

func TestSaga_MultiStepReverseCompensation(t *testing.T) {
	saga := crdt.NewSaga("tombstone-i-xyz")
	executed := []string{}

	saga.AddStep(
		func(ctx context.Context) error { executed = append(executed, "s1"); return nil },
		func(ctx context.Context) error { executed = append(executed, "c1"); return nil },
	)
	saga.AddStep(
		func(ctx context.Context) error { executed = append(executed, "s2"); return nil },
		func(ctx context.Context) error { executed = append(executed, "c2"); return nil },
	)
	saga.AddStep(
		func(ctx context.Context) error { return errors.New("fail at 3") },
		func(ctx context.Context) error { executed = append(executed, "c3"); return nil },
	)

	saga.Execute(context.Background()) //nolint:errcheck

	// s3 failed so c3 does not run. s1, s2 completed → c2 then c1 (reverse).
	expected := []string{"s1", "s2", "c2", "c1"}
	if len(executed) != len(expected) {
		t.Fatalf("expected %v, got %v", expected, executed)
	}
	for i, v := range expected {
		if executed[i] != v {
			t.Fatalf("at index %d expected %q, got %q (full: %v)", i, v, executed[i], executed)
		}
	}
}

func TestSagaCancellationStillCompensatesCompletedSteps(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	saga := crdt.NewSaga("cancelled")
	undone := false
	saga.AddStep(func(context.Context) error { cancel(); return nil }, func(ctx context.Context) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		undone = true
		return nil
	})
	saga.AddStep(func(context.Context) error { t.Fatal("forward called after cancellation"); return nil }, func(context.Context) error { return nil })
	if err := saga.Execute(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation: %v", err)
	}
	if !undone {
		t.Fatal("cancelled caller prevented compensation")
	}
}
func TestSagaRejectsIncompleteStepBeforeMutation(t *testing.T) {
	saga := crdt.NewSaga("missing-compensation")
	saga.AddStep(func(context.Context) error { t.Fatal("mutation started without compensation"); return nil }, nil)
	if err := saga.Execute(context.Background()); err == nil {
		t.Fatal("missing compensation accepted")
	}
}
