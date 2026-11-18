// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package history

import (
	"math"
	"testing"
)

func TestNormalize(t *testing.T) {
	// Zero vector must be returned unchanged.
	z := Normalize(Vector{0, 0, 0})
	if len(z) != 3 {
		t.Fatalf("zero vector length = %d, want 3", len(z))
	}
	for i, x := range z {
		if x != 0 {
			t.Errorf("zero vector component %d = %v, want 0", i, x)
		}
	}

	// 3-4-5 triangle normalizes to unit length.
	n := Normalize(Vector{3, 4})
	if len(n) != 2 {
		t.Fatalf("normalized length = %d, want 2", len(n))
	}
	if mag := math.Hypot(n[0], n[1]); mag < 1-1e-9 || mag > 1+1e-9 {
		t.Errorf("normalized magnitude = %v, want 1", mag)
	}
}

func TestDotProduct(t *testing.T) {
	// [1,2,3]·[4,5,6] = 4 + 10 + 18 = 32.
	if got := DotProduct(Vector{1, 2, 3}, Vector{4, 5, 6}); got != 32 {
		t.Errorf("DotProduct = %v, want 32", got)
	}
}

func TestDotProductMismatchedLengthIsZero(t *testing.T) {
	if got := DotProduct(Vector{1, 2}, Vector{1}); got != 0 {
		t.Errorf("mismatched-length dot = %v, want 0", got)
	}
}

func TestCosineSimilarity(t *testing.T) {
	// Identical vectors -> 1.
	if got := CosineSimilarity(Vector{1, 2, 3}, Vector{1, 2, 3}); got != 1 {
		t.Errorf("identical cosine = %v, want 1", got)
	}
	// Orthogonal vectors -> 0.
	if got := CosineSimilarity(Vector{1, 0}, Vector{0, 1}); got != 0 {
		t.Errorf("orthogonal cosine = %v, want 0", got)
	}
	// Zero vector -> 0.
	if got := CosineSimilarity(Vector{0, 0}, Vector{1, 1}); got != 0 {
		t.Errorf("zero-vector cosine = %v, want 0", got)
	}
}

func TestClassifyPattern(t *testing.T) {
	tests := []struct {
		name string
		v    Vector
		want string
	}{
		{"uniform scaling pattern", PatternUniformScaling, "SAFE"},
		{"anomaly pattern", PatternAnomaly, "ANOMALY"},
		{"unrelated vector", Vector{1, 0, 0, 0}, "UNKNOWN"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ClassifyPattern(tt.v); got != tt.want {
				t.Errorf("ClassifyPattern = %q, want %q", got, tt.want)
			}
		})
	}
}
