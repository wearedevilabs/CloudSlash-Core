// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package pattern

import (
	"fmt"
	"log/slog"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// WLHasher calculates Weisfeiler-Lehman hashes for graph nodes.
type WLHasher struct {
	Logger *slog.Logger
}

// NewWLHasher creates a new hasher.
func NewWLHasher(logger *slog.Logger) *WLHasher {
	return &WLHasher{Logger: logger}
}

// ComputeSubgraphHash computes the hash for the subgraph rooted at rootID.
// It uses k=2 context.
func (h *WLHasher) ComputeSubgraphHash(g *graph.Graph, rootID crn.CRN) (string, error) {
	// 1. Resolve Node using GetNode (Graph wrapper method)
	// Graph struct in dag.go has GetNode(crn)
	node := g.GetNode(rootID)
	if node == nil {
		return "", fmt.Errorf("node not found: %s", rootID)
	}

	// 2. Compute Hashes (k=2)
	// Run generic WL.
	// This is expensive for a single node but correct.
	// Optimization: Filter nodes/edges to 2-hop neighborhood before hashing?
	// ComputeHashes iterates all nodes.
	// For now, use global ComputeHashes as the safest implementation.
	allHashes := ComputeHashes(g, 2)

	if hash, ok := allHashes[node.GraphID]; ok {
		return hash, nil
	}
	return "", fmt.Errorf("hash computation failed for node")
}
