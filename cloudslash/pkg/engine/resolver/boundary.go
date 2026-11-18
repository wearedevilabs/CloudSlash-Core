// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package resolver

import (
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// ResolveBoundary checks if a node has boundary properties (network or identity)
// that link it to other nodes in the graph, and draws those edges.
func ResolveBoundary(g *graph.UniversalGraph, node *graph.Node) {
	// Optimization: Quick check if node has any relevant properties before locking/querying
	if node.Properties == nil {
		return
	}

	// 1. Network Resolution (Route/DNS -> IP/CIDR)
	// Check if this node targets an IP
	if targetIP, ok := node.Properties["target_ip"].(string); ok && targetIP != "" {
		// A. Exact Match (Bitmap)
		// e.g. DNS Record -> Load Balancer Public IP
		// We assume destination nodes have indexed "public_ip"
		exactMatches := g.QueryIndex("public_ip", targetIP)
		if !exactMatches.IsEmpty() {
			it := exactMatches.Iterator()
			for it.HasNext() {
				targetID := it.Next()
				// Draw Edge: Source -> Target
				targetNode := g.GetNode(int64(targetID))
				if targetNode != nil && targetNode.GraphID != node.GraphID {
					g.AddEdge(node.GraphID, graph.Edge{
						TargetID: targetNode.GraphID,
						Type:     graph.EdgeTypeFlowsTo,
						Weight:   1,
					})
				}
			}
		}

		// B. CIDR Containment (Radix Tree)
		cidrMatches := g.QueryRadix(targetIP)
		for _, targetID := range cidrMatches {
			targetNode := g.GetNode(targetID)
			if targetNode != nil && targetNode.GraphID != node.GraphID {
				g.AddEdge(node.GraphID, graph.Edge{
					TargetID: targetNode.GraphID,
					Type:     graph.EdgeTypeFlowsTo,
					Weight:   1,
				})
			}
		}
	}

	// 2. Identity Resolution
	trustedIssuer, hasIssuer := node.Properties["trusted_issuer"].(string)
	trustedSubj, hasSubj := node.Properties["trusted_subject"].(string)

	if hasIssuer && hasSubj {
		// Query Issuer Index
		issuerBitmap := g.QueryIndex("oidc_issuer", trustedIssuer)

		if issuerBitmap.IsEmpty() {
			return
		}

		// Query Subject Index
		subjBitmap := g.QueryIndex("oidc_subject", trustedSubj)

		if subjBitmap.IsEmpty() {
			return
		}

		// Intersection
		issuerBitmap.And(subjBitmap)

		it := issuerBitmap.Iterator()
		for it.HasNext() {
			targetID := it.Next()
			targetNode := g.GetNode(int64(targetID))

			if targetNode != nil && targetNode.GraphID != node.GraphID {
				g.AddEdge(node.GraphID, graph.Edge{
					TargetID: targetNode.GraphID,
					Type:     graph.EdgeTypeGrants,
					Weight:   1,
				})
			}
		}
	}
}
