// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package reinvestment

import "testing"

func TestDefaultBenchmarks(t *testing.T) {
	b := DefaultBenchmarks()
	total := b.ReservePct + b.EfficiencyPct + b.GrowthPct
	if total != 100 {
		t.Errorf("default benchmarks sum to %.0f, want 100", total)
	}
}

func TestAdviseAllocatesAcrossBuckets(t *testing.T) {
	b := Benchmarks{ReservePct: 40, EfficiencyPct: 20, GrowthPct: 40}
	r := Advise(100, b)

	if r.MonthlySavings != 100 {
		t.Errorf("MonthlySavings = %v, want 100", r.MonthlySavings)
	}
	if r.AnnualSavings != 1200 {
		t.Errorf("AnnualSavings = %v, want 1200", r.AnnualSavings)
	}
	if len(r.Recommendations) != 3 {
		t.Fatalf("Recommendations len = %d, want 3", len(r.Recommendations))
	}

	// Sum of allocations must match the full monthly savings.
	var total float64
	buckets := make(map[string]float64, len(r.Recommendations))
	for _, rec := range r.Recommendations {
		total += rec.AmountUSD
		buckets[rec.Bucket] = rec.AmountUSD
	}
	if total != 100 {
		t.Errorf("allocations sum to %v, want 100", total)
	}

	if got := buckets["reserved_capacity"]; got != 40 {
		t.Errorf("reserved_capacity = %v, want 40", got)
	}
	if got := buckets["finops_efficiency"]; got != 20 {
		t.Errorf("finops_efficiency = %v, want 20", got)
	}
	if got := buckets["product_growth"]; got != 40 {
		t.Errorf("product_growth = %v, want 40", got)
	}
}

func TestAdviseNegativeSavingsYieldsNoRecommendations(t *testing.T) {
	r := Advise(-50, DefaultBenchmarks())
	if len(r.Recommendations) != 0 {
		t.Errorf("negative savings produced %d recommendations, want 0", len(r.Recommendations))
	}
	if r.MonthlySavings != -50 {
		t.Errorf("MonthlySavings = %v, want -50 (preserved)", r.MonthlySavings)
	}
}

func TestAdviseZeroSavingsYieldsNoRecommendations(t *testing.T) {
	r := Advise(0, DefaultBenchmarks())
	if len(r.Recommendations) != 0 {
		t.Errorf("zero savings produced %d recommendations, want 0", len(r.Recommendations))
	}
}

func TestAdviseNonstandardBenchmarks(t *testing.T) {
	b := Benchmarks{ReservePct: 10, EfficiencyPct: 10, GrowthPct: 10}
	r := Advise(500, b)
	// 10% of 500 = 50 per bucket regardless of split totals.
	for _, rec := range r.Recommendations {
		if rec.AmountUSD != 50 {
			t.Errorf("bucket %q AmountUSD = %v, want 50", rec.Bucket, rec.AmountUSD)
		}
	}
}
