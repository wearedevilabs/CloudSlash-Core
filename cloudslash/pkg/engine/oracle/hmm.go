// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package oracle provides probabilistic models for predicting cloud resource
// state changes, particularly AWS Spot instance termination events.
//
// HMM: Hidden states represent latent capacity pool conditions (healthy,
// degraded, exhausted). Observed symbols are discretised API latency / Spot
// price signals. Baum-Welch trains the model; Viterbi decodes the most likely
// hidden state sequence for real-time termination risk scoring.
package oracle

import "math"

// HMM is a Hidden Markov Model with discrete observations.
type HMM struct {
	NumStates   int
	NumObserved int
	Initial     []float64   // π[i]  — initial state distribution
	Transition  [][]float64 // A[i][j] = P(state j | state i)
	Emission    [][]float64 // B[i][k] = P(obs k   | state i)
}

// Viterbi returns the most likely hidden state sequence for obs using the
// log-space Viterbi algorithm (avoids underflow on long sequences).
func (h *HMM) Viterbi(obs []int) []int {
	T := len(obs)
	if T == 0 {
		return nil
	}
	S := h.NumStates

	viterbi := make([][]float64, T)
	backptr := make([][]int, T)
	for t := range viterbi {
		viterbi[t] = make([]float64, S)
		backptr[t] = make([]int, S)
	}

	// Initialise t=0
	for s := 0; s < S; s++ {
		viterbi[0][s] = math.Log(h.Initial[s]+1e-300) + math.Log(h.Emission[s][obs[0]]+1e-300)
	}

	// Recursion
	for t := 1; t < T; t++ {
		for s := 0; s < S; s++ {
			best := math.Inf(-1)
			bestPrev := 0
			for prev := 0; prev < S; prev++ {
				score := viterbi[t-1][prev] + math.Log(h.Transition[prev][s]+1e-300)
				if score > best {
					best = score
					bestPrev = prev
				}
			}
			viterbi[t][s] = best + math.Log(h.Emission[s][obs[t]]+1e-300)
			backptr[t][s] = bestPrev
		}
	}

	// Backtrack
	states := make([]int, T)
	best := math.Inf(-1)
	for s := 0; s < S; s++ {
		if viterbi[T-1][s] > best {
			best = viterbi[T-1][s]
			states[T-1] = s
		}
	}
	for t := T - 2; t >= 0; t-- {
		states[t] = backptr[t+1][states[t+1]]
	}
	return states
}

// Forward computes the log-likelihood of the observation sequence using the
// scaled forward algorithm to prevent numerical underflow.
func (h *HMM) Forward(obs []int) float64 {
	S := h.NumStates
	alpha := make([]float64, S)
	logScale := 0.0

	for s := 0; s < S; s++ {
		alpha[s] = h.Initial[s] * h.Emission[s][obs[0]]
	}
	logScale += logNormalise(alpha)

	for t := 1; t < len(obs); t++ {
		next := make([]float64, S)
		for s := 0; s < S; s++ {
			sum := 0.0
			for prev := 0; prev < S; prev++ {
				sum += alpha[prev] * h.Transition[prev][s]
			}
			next[s] = sum * h.Emission[s][obs[t]]
		}
		logScale += logNormalise(next)
		alpha = next
	}

	total := 0.0
	for _, v := range alpha {
		total += v
	}
	if total <= 0 {
		return math.Inf(-1)
	}
	return logScale + math.Log(total)
}

// BaumWelch runs the EM algorithm to train HMM parameters from observation
// sequences. Mutates h.Initial, h.Transition, h.Emission in place.
func (h *HMM) BaumWelch(sequences [][]int, maxIter int) {
	S := h.NumStates
	O := h.NumObserved

	for range maxIter {
		expInit := make([]float64, S)
		expTrans := make([][]float64, S)
		expEmit := make([][]float64, S)
		for s := 0; s < S; s++ {
			expTrans[s] = make([]float64, S)
			expEmit[s] = make([]float64, O)
		}

		for _, obs := range sequences {
			T := len(obs)
			alpha, scales := forwardScaled(h, obs)
			beta := backwardScaled(h, obs, scales)

			gamma := make([][]float64, T)
			for t := range gamma {
				gamma[t] = make([]float64, S)
				sum := 0.0
				for s := 0; s < S; s++ {
					gamma[t][s] = alpha[t][s] * beta[t][s]
					sum += gamma[t][s]
				}
				if sum > 0 {
					for s := 0; s < S; s++ {
						gamma[t][s] /= sum
					}
				}
			}

			for t := 0; t < T-1; t++ {
				denom := 0.0
				for i := 0; i < S; i++ {
					for j := 0; j < S; j++ {
						denom += alpha[t][i] * h.Transition[i][j] * h.Emission[j][obs[t+1]] * beta[t+1][j]
					}
				}
				for i := 0; i < S; i++ {
					for j := 0; j < S; j++ {
						if denom > 0 {
							expTrans[i][j] += (alpha[t][i] * h.Transition[i][j] * h.Emission[j][obs[t+1]] * beta[t+1][j]) / denom
						}
					}
				}
			}

			for s := 0; s < S; s++ {
				expInit[s] += gamma[0][s]
			}
			for t := 0; t < T; t++ {
				for s := 0; s < S; s++ {
					expEmit[s][obs[t]] += gamma[t][s]
				}
			}
		}

		// M-step: re-estimate
		normaliseSlice(expInit)
		copy(h.Initial, expInit)
		for i := 0; i < S; i++ {
			normaliseSlice(expTrans[i])
			copy(h.Transition[i], expTrans[i])
			normaliseSlice(expEmit[i])
			copy(h.Emission[i], expEmit[i])
		}
	}
}

// --- internal helpers ---

func logNormalise(v []float64) float64 {
	sum := 0.0
	for _, x := range v {
		sum += x
	}
	if sum == 0 {
		return 0
	}
	for i := range v {
		v[i] /= sum
	}
	return math.Log(sum)
}

func normaliseSlice(v []float64) {
	sum := 0.0
	for _, x := range v {
		sum += x
	}
	if sum == 0 {
		return
	}
	for i := range v {
		v[i] /= sum
	}
}

func forwardScaled(h *HMM, obs []int) ([][]float64, []float64) {
	T := len(obs)
	S := h.NumStates
	alpha := make([][]float64, T)
	scales := make([]float64, T)

	alpha[0] = make([]float64, S)
	for s := 0; s < S; s++ {
		alpha[0][s] = h.Initial[s] * h.Emission[s][obs[0]]
		scales[0] += alpha[0][s]
	}
	if scales[0] > 0 {
		for s := 0; s < S; s++ {
			alpha[0][s] /= scales[0]
		}
	}

	for t := 1; t < T; t++ {
		alpha[t] = make([]float64, S)
		for s := 0; s < S; s++ {
			sum := 0.0
			for prev := 0; prev < S; prev++ {
				sum += alpha[t-1][prev] * h.Transition[prev][s]
			}
			alpha[t][s] = sum * h.Emission[s][obs[t]]
			scales[t] += alpha[t][s]
		}
		if scales[t] > 0 {
			for s := 0; s < S; s++ {
				alpha[t][s] /= scales[t]
			}
		}
	}
	return alpha, scales
}

func backwardScaled(h *HMM, obs []int, scales []float64) [][]float64 {
	T := len(obs)
	S := h.NumStates
	beta := make([][]float64, T)
	beta[T-1] = make([]float64, S)
	for s := 0; s < S; s++ {
		beta[T-1][s] = 1.0
	}
	for t := T - 2; t >= 0; t-- {
		beta[t] = make([]float64, S)
		for i := 0; i < S; i++ {
			for j := 0; j < S; j++ {
				beta[t][i] += h.Transition[i][j] * h.Emission[j][obs[t+1]] * beta[t+1][j]
			}
			if scales[t+1] > 0 {
				beta[t][i] /= scales[t+1]
			}
		}
	}
	return beta
}
