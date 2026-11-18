// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package linker

import (
	"context"
	"fmt"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// Linker finds hidden connections across providers using Roaring Bitmap exact-match
// bridges and a CIDR Radix Trie for O(32)/O(128) subnet containment discovery.
type Linker struct {
	Graph *graph.UniversalGraph
}

// NewLinker creates a new Linker.
func NewLinker(g *graph.UniversalGraph) *Linker {
	return &Linker{Graph: g}
}

// ScanGhostConnections identifies nodes sharing global identifiers or IP-to-CIDR containment and links them.
func (l *Linker) ScanGhostConnections(ctx context.Context) error {
	// 1. Identify "Bridge Fields"
	bridgeFields := []string{"dns_name", "cname", "ip_address", "pk_id", "email"}

	// 2. Iterate all Index Keys
	keys := l.Graph.GetIndexKeys()

	for _, key := range keys {
		parts := strings.SplitN(key, ":", 2)
		if len(parts) != 2 {
			continue
		}
		field, value := parts[0], parts[1]

		isBridge := false
		for _, bf := range bridgeFields {
			if field == bf {
				isBridge = true
				break
			}
		}
		if !isBridge {
			continue
		}

		bitmap := l.Graph.QueryIndex(field, value)
		if bitmap.GetCardinality() < 2 {
			continue
		}

		iterator := bitmap.Iterator()
		var nodeIDs []int64
		for iterator.HasNext() {
			nodeIDs = append(nodeIDs, int64(iterator.Next()))
		}

		for i := 0; i < len(nodeIDs); i++ {
			for j := i + 1; j < len(nodeIDs); j++ {
				source := nodeIDs[i]
				target := nodeIDs[j]

				edgeType := graph.EdgeType("GHOST_CONNECTION")
				meta := map[string]interface{}{
					"reason": fmt.Sprintf("Shared %s: %s", field, value),
					"source": "linker",
				}

				l.Graph.AddWeightedEdge(source, target, 0.5, edgeType, meta)
				l.Graph.AddWeightedEdge(target, source, 0.5, edgeType, meta)
			}
		}
	}

	// 3. CIDR Radix Trie subnet containment discovery
	trie := NewCIDRRadixTrie()
	var nodes []*graph.Node
	for n := range l.Graph.GetAllNodes() {
		if n != nil {
			nodes = append(nodes, n)
		}
	}
	cidrKeys := []string{"cidr", "cidr_block", "subnet_cidr"}
	ipKeys := []string{"ip_address", "private_ip", "public_ip"}

	for _, n := range nodes {
		if n == nil || n.Properties == nil {
			continue
		}
		for _, ck := range cidrKeys {
			if raw, ok := n.Properties[ck].(string); ok && raw != "" {
				trie.Insert(raw, n.GraphID)
			}
		}
	}

	for _, n := range nodes {
		if n == nil || n.Properties == nil {
			continue
		}
		for _, ik := range ipKeys {
			rawIP, ok := n.Properties[ik].(string)
			if !ok || rawIP == "" {
				continue
			}
			matches := trie.LookupContainingSubnets(rawIP)
			for _, m := range matches {
				if m.NodeID == n.GraphID {
					continue
				}
				edgeType := graph.EdgeType("GHOST_CONNECTION")
				meta := map[string]interface{}{
					"reason": fmt.Sprintf("CIDR containment: %s in %s", rawIP, m.CIDR),
					"source": "linker_cidr_trie",
				}
				l.Graph.AddWeightedEdge(n.GraphID, m.NodeID, 0.7, edgeType, meta)
				l.Graph.AddWeightedEdge(m.NodeID, n.GraphID, 0.7, edgeType, meta)
			}
		}
	}

	return nil
}
