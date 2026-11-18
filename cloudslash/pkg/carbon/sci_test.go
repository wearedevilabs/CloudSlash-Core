// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package carbon

import (
	"testing"
)

func TestGridCarbonIntensity(t *testing.T) {
	tests := []struct {
		region   string
		expected float64
	}{
		{"us-east-1", 360.0},
		{"eu-north-1", 25.0},
		{"ap-southeast-1", 410.0},
		{"unknown-region", 390.0},
	}

	for _, tt := range tests {
		actual := GridCarbonIntensity(tt.region)
		if actual != tt.expected {
			t.Errorf("GridCarbonIntensity(%q) = %v; want %v", tt.region, actual, tt.expected)
		}
	}
}

func TestEstimateComputeCarbon(t *testing.T) {
	hourlyKg, annualKg := EstimateComputeCarbon("eu-north-1", 4, 16.0, 50.0)
	if hourlyKg <= 0 || annualKg <= 0 {
		t.Fatalf("EstimateComputeCarbon should return positive emissions, got hourly=%v, annual=%v", hourlyKg, annualKg)
	}

	// Clean grid (eu-north-1) should produce lower emissions than fossil-heavy grid (us-east-1)
	_, euAnnual := EstimateComputeCarbon("eu-north-1", 4, 16.0, 50.0)
	_, usAnnual := EstimateComputeCarbon("us-east-1", 4, 16.0, 50.0)
	if euAnnual >= usAnnual {
		t.Errorf("eu-north-1 annual carbon (%v) should be less than us-east-1 (%v)", euAnnual, usAnnual)
	}
}
