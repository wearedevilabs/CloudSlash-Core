// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package graph

// universalNodeIterator wraps a snapshot of IDs to allow safe iteration.
// Since UniversalGraph is in-memory and map iteration handles deletes safely but adds are random,
// taking a snapshot of IDs (int64) is a balanced approach: O(N) memory for IDs (80MB for 10M nodes),
// but ensures consistent view for the iterator session.
type universalNodeIterator struct {
	g    *UniversalGraph
	ids  []int64
	idx  int
	curr *Node
}

// Next advances the iterator.
func (it *universalNodeIterator) Next() bool {
	if it.idx >= len(it.ids) {
		return false
	}
	// Lazy load node
	id := it.ids[it.idx]
	it.curr = it.g.GetNode(id) // Thread-safe get
	it.idx++
	// If node was deleted after snapshot, curr might be nil?
	// GetNode returns nil if not found.
	// If nil, we should probably skip or return nil?
	// Iterator contract says Node() returns *Node.
	// If we encounter a deleted node, we should ideally skip it.
	if it.curr == nil {
		return it.Next() // Recurse to find next valid
	}
	return true
}

// Node returns the current node.
func (it *universalNodeIterator) Node() *Node {
	return it.curr
}

// Close cleans up resources.
func (it *universalNodeIterator) Close() {
	it.ids = nil
	it.curr = nil
}

// GetNodeIterator returns a NodeIterator for the graph.
func (g *UniversalGraph) GetNodeIterator() NodeIterator {
	g.mu.RLock()
	defer g.mu.RUnlock()

	ids := make([]int64, 0, len(g.nodeMap))
	for id := range g.nodeMap {
		ids = append(ids, id)
	}

	return &universalNodeIterator{
		g:   g,
		ids: ids,
		idx: 0,
	}
}
