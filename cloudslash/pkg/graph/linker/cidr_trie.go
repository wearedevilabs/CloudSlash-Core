// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package linker

import (
	"net"
)

type cidrEntry struct {
	NodeID int64
	CIDR   string
}

type trieNode struct {
	children [2]*trieNode
	entries  []cidrEntry
}

// CIDRRadixTrie is a binary prefix tree (Radix/Patricia Trie) for O(W) IP/CIDR
// containment queries across IPv4 (W=32) and IPv6 (W=128) address spaces.
type CIDRRadixTrie struct {
	rootV4 *trieNode
	rootV6 *trieNode
}

func NewCIDRRadixTrie() *CIDRRadixTrie {
	return &CIDRRadixTrie{
		rootV4: &trieNode{},
		rootV6: &trieNode{},
	}
}

// Insert registers a CIDR prefix (e.g., "10.0.1.0/24") associated with nodeID.
func (t *CIDRRadixTrie) Insert(cidrStr string, nodeID int64) bool {
	_, ipNet, err := net.ParseCIDR(cidrStr)
	if err != nil || ipNet == nil {
		return false
	}

	ones, bits := ipNet.Mask.Size()
	var ipBytes []byte
	var curr *trieNode
	if bits == 32 {
		ipBytes = ipNet.IP.To4()
		curr = t.rootV4
	} else if bits == 128 {
		ipBytes = ipNet.IP.To16()
		curr = t.rootV6
	} else {
		return false
	}
	if ipBytes == nil {
		return false
	}

	for bitIdx := 0; bitIdx < ones; bitIdx++ {
		bytePos := bitIdx / 8
		bitOffset := 7 - (bitIdx % 8)
		bit := (ipBytes[bytePos] >> bitOffset) & 1
		if curr.children[bit] == nil {
			curr.children[bit] = &trieNode{}
		}
		curr = curr.children[bit]
	}

	curr.entries = append(curr.entries, cidrEntry{
		NodeID: nodeID,
		CIDR:   ipNet.String(),
	})
	return true
}

// LookupContainingSubnets returns all registered (NodeID, CIDR) entries whose prefix contains ipStr.
func (t *CIDRRadixTrie) LookupContainingSubnets(ipStr string) []cidrEntry {
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return nil
	}

	var ipBytes []byte
	var curr *trieNode
	var totalBits int

	if v4 := ip.To4(); v4 != nil {
		ipBytes = v4
		curr = t.rootV4
		totalBits = 32
	} else if v6 := ip.To16(); v6 != nil {
		ipBytes = v6
		curr = t.rootV6
		totalBits = 128
	} else {
		return nil
	}

	var matches []cidrEntry
	if len(curr.entries) > 0 {
		matches = append(matches, curr.entries...)
	}

	for bitIdx := 0; bitIdx < totalBits; bitIdx++ {
		bytePos := bitIdx / 8
		bitOffset := 7 - (bitIdx % 8)
		bit := (ipBytes[bytePos] >> bitOffset) & 1
		next := curr.children[bit]
		if next == nil {
			break
		}
		curr = next
		if len(curr.entries) > 0 {
			matches = append(matches, curr.entries...)
		}
	}

	return matches
}
