// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package idx

import (
	"net"
	"sync"
)

// RadixTree implements a thread-safe binary trie (Patricia Trie variant)
// optimized for IP CIDR lookups.
type RadixTree struct {
	mu   sync.RWMutex
	root *node
}

type node struct {
	// children[0] is the '0' bit, children[1] is the '1' bit
	children [2]*node
	// values stores the node IDs that exactly match this prefix
	values []int64
}

// NewRadixTree creates a new RadixTree.
func NewRadixTree() *RadixTree {
	return &RadixTree{
		root: &node{},
	}
}

// Insert adds a node ID to the tree under the given CIDR.
func (t *RadixTree) Insert(cidr string, id int64) {
	_, ipNet, err := net.ParseCIDR(cidr)
	if err != nil {
		// Try parsing as single IP, default to /32 or /128
		ip := net.ParseIP(cidr)
		if ip == nil {
			return
		}
		if ip.To4() != nil {
			_, ipNet, _ = net.ParseCIDR(cidr + "/32")
		} else {
			_, ipNet, _ = net.ParseCIDR(cidr + "/128")
		}
	}
	if ipNet == nil {
		return
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	n := t.root

	// Normalize to 16-byte (128-bit) representation
	// If IPv4, To16() returns IPv4-mapped IPv6 address (::ffff:x.x.x.x)
	// which is exactly what we want for unification.
	ip := ipNet.IP.To16()
	if ip == nil {
		return // Should not happen for valid IPNet
	}

	ones, bits := ipNet.Mask.Size()

	// Adjust mask for IPv4: /24 (in 32 bits) becomes /120 (96 + 24 in 128 bits)
	// IPv4-mapped addresses start with 80 bits of zeros, then 16 bits of ones (ffff), then 32 bits of IPv4.
	// Typical mapped is ::ffff:1.2.3.4.
	// Prefix ::ffff:0:0/96 is correct? No.
	// RFC 4291: ::ffff:0:0/96 is the IPv4-mapped prefix.
	// So if we have 10.0.0.0/8. Mapped is ::ffff:10.0.0.0.
	// The variable bits are the last 32 bits. The first 96 bits are FIXED.
	// So we always traverse/match the first 96 bits. Then we match 'ones' bits of the v4 part.
	// So total depth = 96 + ones.

	if bits == 32 {
		ones += 96
	}

	for i := 0; i < ones; i++ {
		// i / 8 gives byte index (0-15)
		// i % 8 gives bit index (0-7)
		byteIdx := i / 8
		bitIdx := 7 - (i % 8)
		bit := (ip[byteIdx] >> bitIdx) & 1

		if n.children[bit] == nil {
			n.children[bit] = &node{}
		}
		n = n.children[bit]
	}

	// We are at the node representing this CIDR
	n.values = append(n.values, id)
}

// LongestPrefixMatch returns the values associated with the most specific CIDR
// that contains the given IP.
// Optimized: Uses unified 128-bit space, zero branching for v4/v6 checks inside the loop.
func (t *RadixTree) LongestPrefixMatch(ipStr string) []int64 {
	ipParsed := net.ParseIP(ipStr)
	if ipParsed == nil {
		return nil
	}

	// Normalize to 128-bit (IPv4-mapped IPv6 if v4)
	ip := ipParsed.To16()
	if ip == nil {
		return nil
	}

	t.mu.RLock()
	defer t.mu.RUnlock()

	n := t.root
	var bestMatch []int64

	// Always traverse 128 bits
	for i := 0; i < 128; i++ {
		// Capture match at current level if exists
		if len(n.values) > 0 {
			bestMatch = n.values
		}

		byteIdx := i / 8
		bitIdx := 7 - (i % 8)
		bit := (ip[byteIdx] >> bitIdx) & 1

		if n.children[bit] == nil {
			// No more specific path
			break
		}
		n = n.children[bit]
	}

	// Check leaf
	if len(n.values) > 0 {
		bestMatch = n.values
	}

	if len(bestMatch) == 0 {
		return nil
	}
	// Copy to be thread-safe on return
	out := make([]int64, len(bestMatch))
	copy(out, bestMatch)
	return out
}
