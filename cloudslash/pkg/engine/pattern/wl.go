// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package pattern

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// ComputeHashes runs the 1-dimensional Weisfeiler-Lehman graph hashing algorithm.
// It returns a map of NodeID -> Topological Hash.
// k: Number of iterations (hops). k=0 is just the node type. k=2 is usually sufficient for local context.
func ComputeHashes(g *graph.Graph, k int) map[int64]string {
	// 1. Initialize labels based on Node Type
	// We lock the graph once to read structure
	g.Mu.RLock()
	var nodes []*graph.Node
	for n := range g.GetNodes() {
		nodes = append(nodes, n)
	}
	g.Mu.RUnlock()

	labels := make(map[int64]string)

	for _, n := range nodes {
		// Initial label: Hash of Type (and maybe key properties?)
		// For structural isomorphism, Type is the most important.
		labels[n.GraphID] = hash(n.TypeStr())
	}

	// 2. Iterate k times
	for i := 0; i < k; i++ {
		nextLabels := make(map[int64]string)

		for _, n := range nodes {
			// Context: Current Label + Sorted Incoming Labels + Sorted Outgoing Labels

			// Outgoing Neighbors
			outgoing := g.GetEdges(n.GraphID)
			var outLabels []string
			for _, e := range outgoing {
				if l, ok := labels[e.TargetID]; ok {
					outLabels = append(outLabels, l)
				}
			}
			sort.Strings(outLabels)

			// Incoming Neighbors
			incoming := g.GetReverseEdges(n.GraphID)
			var inLabels []string
			for _, e := range incoming {
				if l, ok := labels[e.TargetID]; ok { // e.TargetID in ReverseEdges is the Source node
					inLabels = append(inLabels, l)
				}
			}
			sort.Strings(inLabels)

			// Construct signature string
			// Format: "CurrentLabel|(In:L1,L2...)|(Out:L1,L2...)"
			sig := fmt.Sprintf("%s|(In:%s)|(Out:%s)",
				labels[n.GraphID],
				strings.Join(inLabels, ","),
				strings.Join(outLabels, ","))

			nextLabels[n.GraphID] = hash(sig)
		}
		labels = nextLabels
	}

	return labels
}

func hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}
