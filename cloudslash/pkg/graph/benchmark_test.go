// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package graph

import (
	"fmt"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
)

// fastCRN creates a CRN without parsing overhead for benchmarks
func fastCRN(i int) crn.CRN {
	return crn.CRN{
		Provider: "aws",
		Service:  "benchmark",
		Type:     "Node",
		Account:  "bench-acc",
		ID:       fmt.Sprintf("node-%d", i),
	}
}

func BenchmarkAddNode(b *testing.B) {
	g := NewGraph()
	// Pre-generate IDs to exclude string formatting from benchmark
	ids := make([]crn.CRN, b.N)
	for i := 0; i < b.N; i++ {
		ids[i] = fastCRN(i)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		g.AddNode(ids[i], nil)
	}
}

func BenchmarkAddEdge(b *testing.B) {
	g := NewGraph()
	// Pre-populate nodes
	nodes := make([]crn.CRN, b.N+1)
	for i := 0; i <= b.N; i++ {
		nodes[i] = fastCRN(i)
		g.AddNode(nodes[i], nil)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		// Chain edges: node-0 -> node-1, etc.
		g.AddEdge(nodes[i], nodes[i+1])
	}
}

func BenchmarkConnectivity(b *testing.B) {
	g := NewGraph()
	// Create a chain of 1000 nodes
	count := 1000
	nodes := make([]crn.CRN, count)
	for i := 0; i < count; i++ {
		nodes[i] = fastCRN(i)
		g.AddNode(nodes[i], nil)
	}
	for i := 0; i < count-1; i++ {
		g.AddEdge(nodes[i], nodes[i+1])
	}
	g.CloseAndWait()

	start := nodes[0]
	end := nodes[count-1]

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !g.AreConnected(start, end) {
			b.Fatalf("chain should be connected")
		}
	}
}

// Additional benchmarks for graph operations

func BenchmarkGraphTraversal(b *testing.B) {
	g := NewGraph()
	// Create a star topology: one central node connected to many leaf nodes
	center := fastCRN(0)
	g.AddNode(center, nil)

	leafCount := 1000
	leaves := make([]crn.CRN, leafCount)
	for i := 0; i < leafCount; i++ {
		leaves[i] = fastCRN(i + 1)
		g.AddNode(leaves[i], nil)
		g.AddEdge(center, leaves[i])
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		// Traverse all edges from the center node
		centerNode := g.GetNode(center)
		if centerNode == nil {
			b.Fatal("center node should exist")
		}
		edges := g.GetEdges(centerNode.GraphID)
		if len(edges) != leafCount {
			b.Fatalf("expected %d edges, got %d", leafCount, len(edges))
		}
	}
}

func BenchmarkGraphBatchOperations(b *testing.B) {
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		g := NewGraph()

		// Add 1000 nodes in batch
		nodes := make([]*Node, 1000)
		for j := 0; j < 1000; j++ {
			crnObj := fastCRN(j)
			node := &Node{
				CRN: crnObj,
				Properties: map[string]interface{}{
					"name": fmt.Sprintf("node-%d", j),
					"type": "test",
				},
			}
			nodes[j] = node
		}

		// In a real scenario, we'd use BatchWrite, but that function is in UniversalGraph
		// For this benchmark, we'll simulate batch-like operations
		for _, node := range nodes {
			g.AddNode(node.CRN, node.Properties)
		}
	}
}

func BenchmarkGraphConcurrentAccess(b *testing.B) {
	g := NewGraph()

	// Pre-populate graph with nodes
	nodeCount := 1000
	nodes := make([]crn.CRN, nodeCount)
	for i := 0; i < nodeCount; i++ {
		nodes[i] = fastCRN(i)
		g.AddNode(nodes[i], nil)
	}

	// Add some edges to create connections
	for i := 0; i < nodeCount-1; i++ {
		g.AddEdge(nodes[i], nodes[i+1])
	}

	b.ResetTimer()

	// Concurrent read access
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			node := g.GetNode(nodes[i%nodeCount])
			if node == nil {
				b.Fatal("node should exist")
			}
			i++
		}
	})
}

func BenchmarkGraphGetNodeByCRN(b *testing.B) {
	g := NewGraph()

	// Pre-populate graph with nodes
	nodeCount := 10000
	nodes := make([]crn.CRN, nodeCount)
	for i := 0; i < nodeCount; i++ {
		nodes[i] = fastCRN(i)
		g.AddNode(nodes[i], nil)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		node := g.GetNode(nodes[i%nodeCount])
		if node == nil {
			b.Fatal("node should exist")
		}
	}
}

func BenchmarkGraphGetEdges(b *testing.B) {
	g := NewGraph()

	// Create a hub-and-spoke topology
	hub := fastCRN(0)
	g.AddNode(hub, nil)

	spokeCount := 100
	spokes := make([]crn.CRN, spokeCount)
	for i := 0; i < spokeCount; i++ {
		spokes[i] = fastCRN(i + 1)
		g.AddNode(spokes[i], nil)
		g.AddEdge(hub, spokes[i])
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		hubNode := g.GetNode(hub)
		if hubNode == nil {
			b.Fatal("hub node should exist")
		}
		edges := g.GetEdges(hubNode.GraphID)
		if len(edges) != spokeCount {
			b.Fatalf("expected %d edges, got %d", spokeCount, len(edges))
		}
	}
}
