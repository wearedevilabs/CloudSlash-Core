// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package oracle

import (
	"math"
	"math/rand"
	"sort"
	"sync"
)

// ConformalPredictor implements distribution-free Split Conformal Prediction
// over a sliding window of non-conformity residuals s_i = |y_hat_i - y_i|.
// For any miscoverage level alpha in (0, 1), Quantile(alpha) returns the
// finite-sample corrected empirical quantile ceiling((n+1)*(1-alpha))/n,
// guaranteeing P(Y_{n+1} <= Y_hat_{n+1} + q) >= 1 - alpha under exchangeability.
type ConformalPredictor struct {
	mu        sync.RWMutex
	maxWindow int
	residuals []float64
}

func NewConformalPredictor(maxWindow int) *ConformalPredictor {
	if maxWindow <= 0 {
		maxWindow = 256
	}
	return &ConformalPredictor{
		maxWindow: maxWindow,
		residuals: make([]float64, 0, maxWindow),
	}
}

// RecordCalibration appends a new non-conformity score |predicted - actual|.
func (c *ConformalPredictor) RecordCalibration(predicted, actual float64) {
	score := math.Abs(predicted - actual)
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.residuals) >= c.maxWindow {
		copy(c.residuals, c.residuals[1:])
		c.residuals[len(c.residuals)-1] = score
	} else {
		c.residuals = append(c.residuals, score)
	}
}

// Quantile computes the finite-sample conformal radius q_{1-alpha}.
func (c *ConformalPredictor) Quantile(alpha float64) float64 {
	if alpha <= 0 {
		alpha = 0.05
	}
	if alpha >= 1 {
		return 0
	}

	c.mu.RLock()
	n := len(c.residuals)
	if n == 0 {
		c.mu.RUnlock()
		return 0
	}
	sorted := make([]float64, n)
	copy(sorted, c.residuals)
	c.mu.RUnlock()

	sort.Float64s(sorted)

	// Finite-sample conformal rank: ceil((n + 1) * (1 - alpha)) - 1 (0-indexed)
	rank := int(math.Ceil(float64(n+1)*(1.0-alpha))) - 1
	if rank < 0 {
		rank = 0
	}
	if rank >= n {
		rank = n - 1
	}
	return sorted[rank]
}

// InstancePoolArm represents a candidate (AZ, InstanceType) pool in the
// Thompson Sampling Multi-Armed Bandit allocator.
type InstancePoolArm struct {
	PoolID       string // e.g., "us-east-1a:m6i.xlarge"
	HourlyCost   float64
	AlphaSuccess float64 // Beta distribution alpha (unescaped survival windows + prior)
	BetaFailure  float64 // Beta distribution beta (interruptions + prior)
}

// ThompsonBanditAllocator diversifies and selects instance pools using
// Thompson Sampling over Beta(alpha, beta) survival posteriors weighted by cost.
type ThompsonBanditAllocator struct {
	mu   sync.RWMutex
	arms map[string]*InstancePoolArm
	rng  *rand.Rand
}

func NewThompsonBanditAllocator(seed int64) *ThompsonBanditAllocator {
	return &ThompsonBanditAllocator{
		arms: make(map[string]*InstancePoolArm),
		rng:  rand.New(rand.NewSource(seed)),
	}
}

// RegisterPool initializes or updates a candidate instance pool arm with Beta(1, 1) uniform prior.
func (b *ThompsonBanditAllocator) RegisterPool(poolID string, hourlyCost float64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if existing, ok := b.arms[poolID]; ok {
		existing.HourlyCost = hourlyCost
		return
	}
	b.arms[poolID] = &InstancePoolArm{
		PoolID:       poolID,
		HourlyCost:   hourlyCost,
		AlphaSuccess: 1.0,
		BetaFailure:  1.0,
	}
}

// RecordOutcome updates the Beta posterior for a pool arm.
func (b *ThompsonBanditAllocator) RecordOutcome(poolID string, survived bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	arm, ok := b.arms[poolID]
	if !ok {
		arm = &InstancePoolArm{PoolID: poolID, HourlyCost: 1.0, AlphaSuccess: 1.0, BetaFailure: 1.0}
		b.arms[poolID] = arm
	}
	if survived {
		arm.AlphaSuccess += 1.0
	} else {
		arm.BetaFailure += 1.0
	}
}

// SelectOptimalPool samples survival probability theta_k ~ Beta(alpha_k, beta_k)
// for each registered pool and returns the pool maximizing (theta_k / cost_k).
func (b *ThompsonBanditAllocator) SelectOptimalPool() (string, float64) {
	b.mu.Lock()
	defer b.mu.Unlock()

	bestPool := ""
	bestUtility := -1.0

	for id, arm := range b.arms {
		theta := sampleBeta(b.rng, arm.AlphaSuccess, arm.BetaFailure)
		cost := arm.HourlyCost
		if cost <= 0 {
			cost = 0.01
		}
		utility := theta / cost
		if utility > bestUtility {
			bestUtility = utility
			bestPool = id
		}
	}
	return bestPool, bestUtility
}

// sampleBeta draws a sample from Beta(a, b) using two independent Gamma variates (Marsaglia-Tsang).
func sampleBeta(rng *rand.Rand, a, b float64) float64 {
	x := sampleGamma(rng, a)
	y := sampleGamma(rng, b)
	if x+y <= 0 {
		return 0.5
	}
	return x / (x + y)
}

func sampleGamma(rng *rand.Rand, alpha float64) float64 {
	if alpha <= 0 {
		return 0
	}
	if alpha < 1.0 {
		u := rng.Float64()
		return sampleGamma(rng, alpha+1.0) * math.Pow(u, 1.0/alpha)
	}
	d := alpha - 1.0/3.0
	c := 1.0 / math.Sqrt(9.0*d)
	for {
		x := rng.NormFloat64()
		v := 1.0 + c*x
		if v <= 0 {
			continue
		}
		v = v * v * v
		u := rng.Float64()
		if u < 1.0-0.0331*(x*x)*(x*x) {
			return d * v
		}
		if math.Log(u) < 0.5*x*x+d*(1.0-v+math.Log(v)) {
			return d * v
		}
	}
}
