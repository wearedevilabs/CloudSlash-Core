// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package benchmark

import (
	"math"
	"testing"
)

func TestComputeStats(t *testing.T) {
	samples := []float64{10.0, 20.0, 30.0, 40.0, 50.0}
	stats := computeStats(samples)

	expectedMean := 30.0
	if math.Abs(stats.Mean-expectedMean) > 0.001 {
		t.Errorf("expected mean %.2f, got %.2f", expectedMean, stats.Mean)
	}

	expectedMedian := 30.0
	if math.Abs(stats.Median-expectedMedian) > 0.001 {
		t.Errorf("expected median %.2f, got %.2f", expectedMedian, stats.Median)
	}

	if stats.Min != 10.0 {
		t.Errorf("expected min 10.0, got %.2f", stats.Min)
	}

	if stats.Max != 50.0 {
		t.Errorf("expected max 50.0, got %.2f", stats.Max)
	}
}

func TestValidateConfig(t *testing.T) {
	goodConfig := BenchmarkConfig{
		StatisticalSamples:  5,
		RegressionThreshold: 20,
		MaxErrors:           0,
	}
	if err := validateConfig(goodConfig); err != nil {
		t.Errorf("expected valid config, got error: %v", err)
	}

	badSamples := BenchmarkConfig{
		StatisticalSamples:  0,
		RegressionThreshold: 20,
	}
	if err := validateConfig(badSamples); err == nil {
		t.Error("expected error for 0 statistical samples")
	}

	badThreshold := BenchmarkConfig{
		StatisticalSamples:  5,
		RegressionThreshold: 0,
	}
	if err := validateConfig(badThreshold); err == nil {
		t.Error("expected error for 0 regression threshold")
	}
}

func TestPercentileAndMedian(t *testing.T) {
	empty := []float64{}
	if p := percentile(empty, 50); p != 0 {
		t.Errorf("expected 0 for empty percentile, got %.2f", p)
	}
	if m := median(empty); m != 0 {
		t.Errorf("expected 0 for empty median, got %.2f", m)
	}

	even := []float64{10.0, 20.0, 30.0, 40.0}
	if m := median(even); m != 25.0 {
		t.Errorf("expected median 25.0, got %.2f", m)
	}
}
