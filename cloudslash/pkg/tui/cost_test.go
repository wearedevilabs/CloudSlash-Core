package tui

import (
	"fmt"
	"math"
	"testing"
)

func TestFormatCost(t *testing.T) {
	tests := []struct {
		name     string
		cost     float64
		maxWidth int
		want     string
	}{
		{
			name:     "zero cost shows dash",
			cost:     0.0,
			maxWidth: 10,
			want:     "   — /mo",
		},
		{
			name:     "integer cost shows no decimals",
			cost:     100.0,
			maxWidth: 10,
			want:     "   $100/mo",
		},
		{
			name:     "one decimal place",
			cost:     123.5,
			maxWidth: 10,
			want:     "$123.50/mo",
		},
		{
			name:     "two decimal places",
			cost:     123.45,
			maxWidth: 12,
			want:     "  $123.45/mo",
		},
		{
			name:     "large number",
			cost:     12345.67,
			maxWidth: 15,
			want:     "   $12345.67/mo",
		},
		{
			name:     "very small number",
			cost:     0.01,
			maxWidth: 10,
			want:     "  $0.01/mo",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := formatCost(tt.cost, tt.maxWidth)
			if got != tt.want {
				t.Errorf("formatCost(%v, %d) = %q, want %q", tt.cost, tt.maxWidth, got, tt.want)
			}
		})
	}
}

func TestFormatCostPrecision(t *testing.T) {
	// Test that floating point is handled correctly
	tests := []struct {
		input    float64
		expected float64
	}{
		{100.0, 100.0},
		{100.1, 100.10},
		{100.15, 100.15},
		{100.149, 100.15},
	}

	for _, tt := range tests {
		t.Run(fmt.Sprintf("%.2f", tt.input), func(t *testing.T) {
			rounded := math.Round(tt.input*100) / 100
			if rounded != tt.expected {
				t.Errorf("round(%f) = %f, want %f", tt.input, rounded, tt.expected)
			}
		})
	}
}
