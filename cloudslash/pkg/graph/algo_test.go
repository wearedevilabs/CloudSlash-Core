// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package graph

import (
	"github.com/stretchr/testify/assert"
	"testing"
)

func TestTopologicalSort(t *testing.T) {
	g := NewGraph()
	// A -> B -> C
	a := MustParse("arn:a")
	b := MustParse("arn:b")
	c := MustParse("arn:c")

	g.AddNode(a, nil)
	g.AddNode(b, nil)
	g.AddNode(c, nil)

	g.AddEdge(a, b)
	g.AddEdge(b, c)

	g.CloseAndWait()

	sorted, err := g.TopologicalSort(nil)
	assert.NoError(t, err)
	assert.Len(t, sorted, 3)

	// Since topo sort order isn't unique for all graphs, check dependencies
	// Index of A < Index of B < Index of C
	idxMap := make(map[string]int)
	for i, n := range sorted {
		idxMap[n.IDStr()] = i
	}

	assert.Less(t, idxMap[a.String()], idxMap[b.String()])
	assert.Less(t, idxMap[b.String()], idxMap[c.String()])
}

func TestAreConnected(t *testing.T) {
	g := NewGraph()
	a := MustParse("arn:a")
	b := MustParse("arn:b")
	c := MustParse("arn:c")

	g.AddNode(a, nil)
	g.AddNode(b, nil)
	g.AddNode(c, nil)

	g.AddEdge(a, b)

	g.CloseAndWait()

	assert.True(t, g.AreConnected(a, b))
	assert.False(t, g.AreConnected(b, a)) // Directed
	assert.False(t, g.AreConnected(a, c))
}

func TestGetDownstream(t *testing.T) {
	g := NewGraph()
	root := MustParse("arn:root")
	child1 := MustParse("arn:child1")
	child2 := MustParse("arn:child2")

	g.AddNode(root, nil)
	g.AddNode(child1, nil)
	g.AddNode(child2, nil)

	g.AddEdge(root, child1)
	g.AddEdge(root, child2)

	g.CloseAndWait()

	downstream := g.GetDownstream(root)
	assert.Len(t, downstream, 2)
	assert.Contains(t, downstream, child1)
	assert.Contains(t, downstream, child2)
}
