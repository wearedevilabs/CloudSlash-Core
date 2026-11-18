// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package oracle_test

import (
	"testing"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/oracle"
)

func newTestHMM() *oracle.HMM {
	// 2 hidden states: 0=healthy, 1=stressed
	// 2 observations: 0=low_latency, 1=high_latency
	return &oracle.HMM{
		NumStates:   2,
		NumObserved: 2,
		Initial:     []float64{0.8, 0.2},
		Transition:  [][]float64{{0.7, 0.3}, {0.4, 0.6}},
		Emission:    [][]float64{{0.9, 0.1}, {0.2, 0.8}},
	}
}

func TestViterbi_DecodesHiddenStates(t *testing.T) {
	hmm := newTestHMM()
	obs := []int{0, 0, 1, 1, 1} // low, low, high, high, high
	states := hmm.Viterbi(obs)

	if len(states) != len(obs) {
		t.Fatalf("expected %d states, got %d", len(obs), len(states))
	}
	// After sustained high-latency, the model should decode the stressed state.
	if states[4] != 1 {
		t.Fatalf("Viterbi failed: expected state 1 (stressed) at t=4, got %d", states[4])
	}
}

func TestViterbi_AllLowLatency_StaysHealthy(t *testing.T) {
	hmm := newTestHMM()
	obs := []int{0, 0, 0, 0, 0}
	states := hmm.Viterbi(obs)

	stressed := 0
	for _, s := range states {
		if s == 1 {
			stressed++
		}
	}
	if stressed > 1 {
		t.Fatalf("expected mostly healthy states for consistent low latency, got %d stressed", stressed)
	}
}

func TestForward_ReturnsFiniteLogLikelihood(t *testing.T) {
	hmm := newTestHMM()
	obs := []int{0, 1, 0, 1}
	ll := hmm.Forward(obs)
	if ll == 0.0 {
		t.Fatal("forward log-likelihood must not be zero")
	}
}

func TestBaumWelch_ConvergesWithoutPanic(t *testing.T) {
	hmm := newTestHMM()
	sequences := [][]int{
		{0, 0, 1, 1},
		{0, 1, 1, 1},
		{0, 0, 0, 1},
	}
	hmm.BaumWelch(sequences, 5)

	// After training, each transition row must still sum to ~1.
	for i, row := range hmm.Transition {
		sum := 0.0
		for _, v := range row {
			sum += v
		}
		if sum < 0.99 || sum > 1.01 {
			t.Fatalf("transition row %d does not sum to 1 after BaumWelch: %f", i, sum)
		}
	}
}
