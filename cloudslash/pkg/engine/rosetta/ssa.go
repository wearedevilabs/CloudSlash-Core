// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package rosetta

// CostVersion is one immutable record in the SSA cost mutation log.
// The infrastructure cost history is a monotonically growing, append-only
// list — never mutated in place. This is the infrastructure equivalent of
// Static Single Assignment form.
type CostVersion struct {
	Version int
	Delta   float64 // marginal cost change (positive = increase)
	Reason  string
}

// SSAResource tracks a resource's cost through its immutable mutation history.
// Each call to RecordCostMutation appends a new CostVersion; CurrentCost()
// is the running sum from v0.
type SSAResource struct {
	Address  string
	Versions []CostVersion
}

// NewSSAResource creates a resource at v0 with the given base cost.
func NewSSAResource(address string, baseCost float64) *SSAResource {
	return &SSAResource{
		Address: address,
		Versions: []CostVersion{
			{Version: 0, Delta: baseCost, Reason: "initial"},
		},
	}
}

// RecordCostMutation appends a new SSA version with the given delta and reason.
func (r *SSAResource) RecordCostMutation(delta float64, reason string) {
	next := CostVersion{
		Version: len(r.Versions),
		Delta:   delta,
		Reason:  reason,
	}
	r.Versions = append(r.Versions, next)
}

// CurrentCost returns the total cost as the sum of all deltas from v0.
func (r *SSAResource) CurrentCost() float64 {
	total := 0.0
	for _, v := range r.Versions {
		total += v.Delta
	}
	return total
}
