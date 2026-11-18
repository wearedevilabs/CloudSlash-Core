// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tetris

import (
	"math"
	"sort"
)

// Packer implements Multi-Dimensional Vector Bin-Packing (VBP) with Cosine Angle
// Complementarity Matching. Unlike scalar area (CPU * RAM) heuristics that suffer
// from resource stranding, VBP normalizes workload demand vectors against bin
// capacity and maximizes directional alignment (cosine similarity) with each bin's
// residual capacity vector while minimizing post-placement normalized residual L2 norm.
type Packer struct {
	// CosineWeight controls the balance between directional alignment (cosine angle)
	// and residual tightness in [0, 1]. Default is 0.65.
	CosineWeight float64
}

func NewPacker() *Packer {
	return &Packer{CosineWeight: 0.65}
}

// normalizedVector maps a Dimensions struct into a dimensionless [0, 1]^5 vector
// relative to a reference capacity.
func normalizedVector(d, cap Dimensions) [5]float64 {
	var v [5]float64
	if cap.CPU > 0 {
		v[0] = d.CPU / cap.CPU
	}
	if cap.RAM > 0 {
		v[1] = d.RAM / cap.RAM
	}
	if cap.IOPS > 0 {
		v[2] = d.IOPS / cap.IOPS
	}
	if cap.NetBw > 0 {
		v[3] = d.NetBw / cap.NetBw
	}
	if cap.GPU > 0 {
		v[4] = d.GPU / cap.GPU
	}
	return v
}

// CosineSimilarity computes the cosine of the angle between two normalized resource vectors.
// A score of 1.0 means the workload vector is perfectly proportional to the bin's residual vector.
func CosineSimilarity(a, b [5]float64) float64 {
	var dot, normA, normB float64
	for k := 0; k < 5; k++ {
		dot += a[k] * b[k]
		normA += a[k] * a[k]
		normB += b[k] * b[k]
	}
	if normA <= 1e-12 || normB <= 1e-12 {
		return 0
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}

func l2Norm(v [5]float64) float64 {
	var sum float64
	for k := 0; k < 5; k++ {
		sum += v[k] * v[k]
	}
	return math.Sqrt(sum)
}

// Pack executes Multi-Dimensional Vector Bin-Packing (VBP) with Cosine Angle Matching.
func (p *Packer) Pack(items []*Item, binFactory func() *Bin) []*Bin {
	if len(items) == 0 {
		return nil
	}

	refBin := binFactory()
	refCap := refBin.Capacity
	alpha := p.CosineWeight
	if alpha <= 0 || alpha > 1 {
		alpha = 0.65
	}

	// Copy slice before sorting so caller slice order is not unexpectedly mutated,
	// or sort in-place by normalized L2 magnitude (largest multi-dim demand first).
	sort.SliceStable(items, func(i, j int) bool {
		vi := normalizedVector(items[i].Dimensions, refCap)
		vj := normalizedVector(items[j].Dimensions, refCap)
		return l2Norm(vi) > l2Norm(vj)
	})

	var usedBins []*Bin

	for _, item := range items {
		bestFitIndex := -1
		bestScore := -math.MaxFloat64

		for i, bin := range usedBins {
			if canFit(bin, item) {
				residualBefore := bin.Waste()
				vecItem := normalizedVector(item.Dimensions, bin.Capacity)
				vecResidual := normalizedVector(residualBefore, bin.Capacity)

				cosSim := CosineSimilarity(vecItem, vecResidual)

				residualAfter := Dimensions{
					CPU:   residualBefore.CPU - item.Dimensions.CPU,
					RAM:   residualBefore.RAM - item.Dimensions.RAM,
					IOPS:  residualBefore.IOPS - item.Dimensions.IOPS,
					NetBw: residualBefore.NetBw - item.Dimensions.NetBw,
					GPU:   residualBefore.GPU - item.Dimensions.GPU,
				}
				vecAfter := normalizedVector(residualAfter, bin.Capacity)
				tightness := 1.0 - (l2Norm(vecAfter) / math.Sqrt(5.0))

				score := alpha*cosSim + (1.0-alpha)*tightness
				if score > bestScore {
					bestScore = score
					bestFitIndex = i
				}
			}
		}

		if bestFitIndex != -1 {
			usedBins[bestFitIndex].AddItem(item)
		} else {
			newBin := binFactory()
			if !newBin.AddItem(item) {
				continue
			}
			usedBins = append(usedBins, newBin)
		}
	}

	return usedBins
}

func canFit(b *Bin, i *Item) bool {
	return b.CanFit(i)
}
