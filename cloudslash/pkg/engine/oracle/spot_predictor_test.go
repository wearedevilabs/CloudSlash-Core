// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package oracle_test

import (
	"testing"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/oracle"
)

func preTrainedHMM() *oracle.HMM {
	return &oracle.HMM{
		NumStates:   2,
		NumObserved: 3,
		Initial:     []float64{0.9, 0.1},
		Transition:  [][]float64{{0.8, 0.2}, {0.3, 0.7}},
		Emission:    [][]float64{{0.85, 0.10, 0.05}, {0.1, 0.2, 0.7}},
	}
}

func TestSpotPredictor_PredictTermination(t *testing.T) {
	hmm := preTrainedHMM()
	p := oracle.NewSpotPredictor(hmm, 10*time.Minute)

	for i := 0; i < 8; i++ {
		p.Observe(oracle.CapacityObservation{AZ: "us-east-1a", LatencyP99Ms: 12.0})
	}
	for i := 0; i < 5; i++ {
		p.Observe(oracle.CapacityObservation{AZ: "us-east-1a", LatencyP99Ms: 850.0})
	}

	risk := p.TerminationRisk("us-east-1a")
	if risk < 0.5 {
		t.Fatalf("expected high termination risk after latency spikes, got %f", risk)
	}
}

func TestSpotPredictor_HealthyAZ_LowRisk(t *testing.T) {
	hmm := preTrainedHMM()
	p := oracle.NewSpotPredictor(hmm, 10*time.Minute)

	for i := 0; i < 10; i++ {
		p.Observe(oracle.CapacityObservation{AZ: "us-east-1b", LatencyP99Ms: 8.0})
	}

	risk := p.TerminationRisk("us-east-1b")
	if risk > 0.4 {
		t.Fatalf("expected low termination risk for healthy AZ, got %f", risk)
	}
}

func TestSpotPredictor_NoObservations_ZeroRisk(t *testing.T) {
	hmm := preTrainedHMM()
	p := oracle.NewSpotPredictor(hmm, 10*time.Minute)
	if risk := p.TerminationRisk("us-west-2a"); risk != 0 {
		t.Fatalf("expected zero risk with no observations, got %f", risk)
	}
}

func TestSpotPredictor_ConformalRiskIntervalAndSPS(t *testing.T) {
	hmm := preTrainedHMM()
	p := oracle.NewSpotPredictor(hmm, 10*time.Minute)

	for i := 0; i < 10; i++ {
		p.Observe(oracle.CapacityObservation{
			AZ:                 "us-east-1c",
			LatencyP99Ms:       180.0,
			APIErrorRate:       0.12,
			SpotPlacementScore: 2,
		})
	}

	point, upper := p.ConformalRiskInterval("us-east-1c", 0.05)
	if point <= 0.5 {
		t.Fatalf("expected elevated risk with low SpotPlacementScore=2, got %f", point)
	}
	if upper < point || upper > 1.0 {
		t.Fatalf("expected valid conformal upper bound in [point, 1.0], got point=%f upper=%f", point, upper)
	}
}

func TestThompsonBanditAllocator_SelectsStableLowCostPool(t *testing.T) {
	bandit := oracle.NewThompsonBanditAllocator(42)
	bandit.RegisterPool("us-east-1a:c6i.large", 0.08)
	bandit.RegisterPool("us-east-1b:c6a.large", 0.07)

	// Pool 1a experiences frequent interruptions; Pool 1b consistently survives
	for i := 0; i < 30; i++ {
		bandit.RecordOutcome("us-east-1a:c6i.large", false)
		bandit.RecordOutcome("us-east-1b:c6a.large", true)
	}

	wins1b := 0
	for i := 0; i < 20; i++ {
		pool, _ := bandit.SelectOptimalPool()
		if pool == "us-east-1b:c6a.large" {
			wins1b++
		}
	}
	if wins1b < 18 {
		t.Fatalf("expected Thompson Sampling to strongly favor stable low-cost pool us-east-1b:c6a.large, won %d/20", wins1b)
	}
}
