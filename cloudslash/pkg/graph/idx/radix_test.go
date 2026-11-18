// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package idx

import (
	"reflect"
	"testing"
)

func TestRadixTree(t *testing.T) {
	rt := NewRadixTree()

	// Insert CIDRs
	rt.Insert("10.0.0.0/16", 1)    // VNet A
	rt.Insert("10.0.1.0/24", 2)    // Subnet A1 (Inside VNet A)
	rt.Insert("192.168.1.0/24", 3) // VNet B

	tests := []struct {
		name     string
		ip       string
		expected []int64
	}{
		{
			name:     "Match VNet A",
			ip:       "10.0.5.5",
			expected: []int64{1},
		},
		{
			name:     "Match Subnet A1 (Longest Prefix)",
			ip:       "10.0.1.50",
			expected: []int64{2}, // Should prefer /24 over /16
		},
		{
			name:     "Match VNet B",
			ip:       "192.168.1.10", // Corrected IP
			expected: []int64{3},
		},
		{
			name:     "No Match",
			ip:       "8.8.8.8",
			expected: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := rt.LongestPrefixMatch(tt.ip)

			// Sort for deterministic comparison if needed (though implementation returns specific slice)
			// Implementation returns slice from the node.
			// Currently implementation returns only the values at the longest matching node.
			if !reflect.DeepEqual(got, tt.expected) {
				t.Errorf("LongestPrefixMatch(%s) = %v, want %v", tt.ip, got, tt.expected)
			}
		})
	}
}

func TestRadixTree_IPv6(t *testing.T) {
	rt := NewRadixTree()
	rt.Insert("2001:db8::/32", 10)
	rt.Insert("2001:db8:1::/48", 20)

	got := rt.LongestPrefixMatch("2001:db8:1::1")
	expected := []int64{20}

	if !reflect.DeepEqual(got, expected) {
		t.Errorf("IPv6 LongestPrefixMatch = %v, want %v", got, expected)
	}
}
