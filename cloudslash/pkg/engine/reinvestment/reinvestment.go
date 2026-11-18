// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package reinvestment turns projected savings into a concrete reinvestment
// plan, advising how recovered cloud spend should be redeployed.
package reinvestment

// Recommendation is a single reinvestment suggestion.
type Recommendation struct {
	Bucket        string  `json:"bucket"`
	AllocationPct float64 `json:"allocation_pct"`
	AmountUSD     float64 `json:"amount_usd"`
}

// Report is the output of Advise.
type Report struct {
	MonthlySavings  float64          `json:"monthly_savings"`
	AnnualSavings   float64          `json:"annual_savings"`
	Recommendations []Recommendation `json:"recommendations"`
}

// Benchmarks describe the target split of reinvested savings.
type Benchmarks struct {
	ReservePct    float64 // % set aside for reserved/committed capacity
	EfficiencyPct float64 // % spent on FinOps tooling / automation
	GrowthPct     float64 // % returned to product/engineering
}

// DefaultBenchmarks returns the standard reinvestment split.
func DefaultBenchmarks() Benchmarks {
	return Benchmarks{
		ReservePct:    40,
		EfficiencyPct: 20,
		GrowthPct:     40,
	}
}

// Advise allocates monthlySavings across the benchmark buckets and returns a
// report. A nil or negative savings figure yields no recommendations.
func Advise(monthlySavings float64, b Benchmarks) *Report {
	r := &Report{
		MonthlySavings: monthlySavings,
		AnnualSavings:  monthlySavings * 12,
	}
	if monthlySavings <= 0 {
		return r
	}

	r.Recommendations = []Recommendation{
		{
			Bucket:        "reserved_capacity",
			AllocationPct: b.ReservePct,
			AmountUSD:     monthlySavings * b.ReservePct / 100,
		},
		{
			Bucket:        "finops_efficiency",
			AllocationPct: b.EfficiencyPct,
			AmountUSD:     monthlySavings * b.EfficiencyPct / 100,
		},
		{
			Bucket:        "product_growth",
			AllocationPct: b.GrowthPct,
			AmountUSD:     monthlySavings * b.GrowthPct / 100,
		},
	}
	return r
}
