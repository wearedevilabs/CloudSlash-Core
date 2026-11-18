// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package phases

import (
	"context"
	"testing"
)

func TestScanningPhase_Name(t *testing.T) {
	phase := NewScanningPhase(&ScanningConfig{})
	if phase.Name() != "Scanning" {
		t.Errorf("expected phase name 'Scanning', got '%s'", phase.Name())
	}
}

func TestScanningPhase_ShouldExecute(t *testing.T) {
	phase := NewScanningPhase(&ScanningConfig{})

	// Empty input should not execute
	emptyInput := &PhaseInput{}
	if phase.ShouldExecute(emptyInput) {
		t.Error("expected ShouldExecute to be false for empty input")
	}

	// Providers with regions should execute
	validInput := &PhaseInput{
		Providers: map[string]interface{}{"aws": struct{}{}},
		Regions:   []string{"us-east-1"},
	}
	if !phase.ShouldExecute(validInput) {
		t.Error("expected ShouldExecute to be true for valid input")
	}
}

func TestScanningPhase_Validation(t *testing.T) {
	phase := NewScanningPhase(&ScanningConfig{})
	ctx := context.Background()

	// No providers
	out, err := phase.Execute(ctx, &PhaseInput{Regions: []string{"us-east-1"}})
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if out.Success {
		t.Error("expected failure for missing providers")
	}

	// No regions
	out, err = phase.Execute(ctx, &PhaseInput{Providers: map[string]interface{}{"aws": struct{}{}}})
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if out.Success {
		t.Error("expected failure for missing regions")
	}
}

func TestPhaseRunner(t *testing.T) {
	runner := NewPhaseRunner()
	phase := NewScanningPhase(&ScanningConfig{})
	runner.Add(phase)

	if len(runner.phases) != 1 {
		t.Errorf("expected 1 phase, got %d", len(runner.phases))
	}
}
