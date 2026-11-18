// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package phases

import (
	"context"
)

// PhaseInput contains the input data for a phase execution
type PhaseInput struct {
	// Providers is a map of provider name to provider interface
	// The interface{} should be cast to the actual provider type
	Providers map[string]interface{}

	// Regions to scan
	Regions []string

	// Profiles (cloud credentials profiles)
	Profiles []string

	// Config contains phase-specific configuration
	Config map[string]interface{}

	// Metadata contains additional context for the phase
	Metadata map[string]interface{}
}

// PhaseOutput contains the result of a phase execution
type PhaseOutput struct {
	// Resources scanned/discovered in this phase
	Resources interface{}

	// Errors encountered during execution
	Errors []error

	// Metadata about the execution
	Metadata map[string]interface{}

	// Success indicates if the phase completed successfully
	Success bool
}

// Phase defines the interface for pipeline phases.
// Each phase represents a distinct step in the scanning pipeline.
type Phase interface {
	// Name returns the human-readable name of the phase
	Name() string

	// Execute runs the phase with the given input and returns output
	Execute(ctx context.Context, input *PhaseInput) (*PhaseOutput, error)

	// ShouldExecute determines if this phase should run based on input
	ShouldExecute(input *PhaseInput) bool
}

// PhaseRunner orchestrates the execution of multiple phases
type PhaseRunner struct {
	phases []Phase
}

// NewPhaseRunner creates a new PhaseRunner with the given phases
func NewPhaseRunner(phases ...Phase) *PhaseRunner {
	return &PhaseRunner{
		phases: phases,
	}
}

// Run executes all phases in sequence
func (r *PhaseRunner) Run(ctx context.Context, input *PhaseInput) (*PhaseOutput, error) {
	currentInput := input

	for _, phase := range r.phases {
		if !phase.ShouldExecute(currentInput) {
			continue
		}

		output, err := phase.Execute(ctx, currentInput)
		if err != nil {
			return &PhaseOutput{
				Success: false,
				Errors:  []error{err},
			}, err
		}

		if !output.Success && len(output.Errors) > 0 {
			// Phase failed, stop execution
			return output, output.Errors[0]
		}

		// Pass output to next phase as input
		currentInput = &PhaseInput{
			Providers: currentInput.Providers,
			Regions:   currentInput.Regions,
			Profiles:  currentInput.Profiles,
			Config:    currentInput.Config,
			Metadata:  output.Metadata,
		}
	}

	return &PhaseOutput{
		Success:  true,
		Metadata: currentInput.Metadata,
	}, nil
}

// Add adds a phase to the runner
func (r *PhaseRunner) Add(phase Phase) {
	r.phases = append(r.phases, phase)
}
