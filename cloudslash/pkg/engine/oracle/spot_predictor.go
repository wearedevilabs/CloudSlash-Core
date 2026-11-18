// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package oracle

import (
	"math"
	"sync"
	"time"
)

// CapacityObservation is a single time-step sample for one AZ.
type CapacityObservation struct {
	AZ           string
	LatencyP99Ms float64
	// APIErrorRate is the fraction of calls returning throttle/5xx errors (0–1).
	APIErrorRate float64
	// SpotPlacementScore is an optional provider capacity score in [1, 10] (10 = abundant).
	SpotPlacementScore int
	ObservedAt         time.Time
}

// SpotPredictor maintains a sliding window of observations per AZ and decodes
// the HMM hidden state sequence in real time, augmented by distribution-free
// Conformal Prediction intervals for calibrated risk bounds.
type SpotPredictor struct {
	hmm       *HMM
	window    time.Duration
	conformal *ConformalPredictor

	mu        sync.Mutex
	obs       map[string][]int // AZ → discretised observation sequence
	lastSPS   map[string]int   // AZ → latest SpotPlacementScore (1–10)
}

// NewSpotPredictor wraps a pre-trained HMM with a sliding window length.
func NewSpotPredictor(hmm *HMM, window time.Duration) *SpotPredictor {
	return &SpotPredictor{
		hmm:       hmm,
		window:    window,
		conformal: NewConformalPredictor(256),
		obs:       make(map[string][]int),
		lastSPS:   make(map[string]int),
	}
}

// Observe appends one observation for the given AZ.
// Latency, API error rate, and Spot Placement Score are fused into a discrete emission symbol.
func (p *SpotPredictor) Observe(o CapacityObservation) {
	symbol := discretiseObservation(o)
	p.mu.Lock()
	p.obs[o.AZ] = append(p.obs[o.AZ], symbol)
	if o.SpotPlacementScore > 0 {
		p.lastSPS[o.AZ] = o.SpotPlacementScore
	}
	p.mu.Unlock()

	// Calibrate non-conformity score against empirical stress proxy
	empiricalStress := float64(symbol) / 2.0
	predicted := p.TerminationRisk(o.AZ)
	p.conformal.RecordCalibration(predicted, empiricalStress)
}

// TerminationRisk returns a risk score in [0, 1] for the given AZ.
// Score > 0.7 signals that S.A.U. should initiate the IP-migration saga.
func (p *SpotPredictor) TerminationRisk(az string) float64 {
	p.mu.Lock()
	seq := p.obs[az]
	sps := p.lastSPS[az]
	p.mu.Unlock()

	if len(seq) == 0 {
		return 0
	}

	states := p.hmm.Viterbi(seq)
	if len(states) == 0 {
		return 0
	}

	// Count fraction of recent steps in the highest-numbered state (exhaustion proxy).
	stressed := 0
	look := min(len(states), 5) // last 5 observations are the most relevant
	for _, s := range states[len(states)-look:] {
		if s == p.hmm.NumStates-1 {
			stressed++
		}
	}
	baseRisk := float64(stressed) / float64(look)

	// Incorporate provider Spot Placement Score (1=scarce, 10=abundant) if present
	if sps >= 1 && sps <= 10 {
		spsRisk := float64(10-sps) / 9.0
		baseRisk = 0.7*baseRisk + 0.3*spsRisk
	}

	return math.Max(0, math.Min(1, baseRisk))
}

// ConformalRiskInterval returns the point risk estimate and the distribution-free
// (1 - alpha) conformal upper risk bound for the given AZ (e.g., alpha = 0.05 for 95% coverage).
func (p *SpotPredictor) ConformalRiskInterval(az string, alpha float64) (point float64, upperBound float64) {
	point = p.TerminationRisk(az)
	q := p.conformal.Quantile(alpha)
	upperBound = math.Min(1.0, point+q)
	return point, upperBound
}

func discretiseObservation(o CapacityObservation) int {
	if o.APIErrorRate >= 0.15 || (o.SpotPlacementScore > 0 && o.SpotPlacementScore <= 2) {
		return 2
	}
	if o.APIErrorRate >= 0.05 || (o.SpotPlacementScore > 0 && o.SpotPlacementScore <= 5) {
		if o.LatencyP99Ms >= 200 {
			return 2
		}
		return 1
	}
	return discretise(o.LatencyP99Ms)
}

func discretise(latencyMs float64) int {
	switch {
	case latencyMs < 50:
		return 0
	case latencyMs < 200:
		return 1
	default:
		return 2
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
