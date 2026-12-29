// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package graph

import (
	"testing"
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/stretchr/testify/assert"
)

func TestGraphRejectsInvalidCRNBeforeQueueing(t *testing.T) {
	g := NewGraph()
	defer g.CloseAndWait()
	valid := crn.New("custom", "", "svc", "kind", "", "id")
	invalid := crn.New("custom", "", "svc", "kind", "", "")
	if err := g.AddNode(invalid, nil); err == nil {
		t.Fatal("invalid node was queued")
	}
	if err := g.AddEdge(valid, invalid); err == nil {
		t.Fatal("invalid edge was queued")
	}
	if _, exists := g.GetID(invalid); exists {
		t.Fatal("invalid node entered the graph")
	}
}

func TestAddNode(t *testing.T) {
	g := NewGraph()
	id := MustParse("crn:devi:mock:global:test:node:0:test-node")
	props := map[string]interface{}{"foo": "bar"}

	err := g.AddNode(id, props)
	assert.NoError(t, err)

	g.Sync()

	node := g.GetNode(id)
	assert.NotNil(t, node)
	assert.Equal(t, id, node.CRN)
	assert.Equal(t, "bar", node.Properties["foo"])
}

func TestAddEdge(t *testing.T) {
	g := NewGraph()
	src := MustParse("crn:devi:mock:global:test:node:0:src")
	dst := MustParse("crn:devi:mock:global:test:node:0:dst")

	g.AddNode(src, nil)
	g.AddNode(dst, nil) // Explicitly add dst for test clarity, though AddEdge auto-vivifies

	err := g.AddEdge(src, dst)
	assert.NoError(t, err)

	// Check connectivity
	// Wait for async builder? No, direct store access in tests relies on builder completing.
	// But current implementation of AddNode puts op in channel.
	// We need to wait for graph to process ops.
	g.CloseAndWait()

	nodeId, ok := g.Store.GetNodeID(src)
	assert.True(t, ok)
	edges := g.Store.GetEdges(nodeId)
	assert.Len(t, edges, 1)

	targetNode := g.Store.GetNode(edges[0].TargetID)
	assert.Equal(t, dst, targetNode.CRN)
}

func TestMarkWaste(t *testing.T) {
	g := NewGraph()
	id := MustParse("crn:devi:mock:global:test:node:0:waste")
	g.AddNode(id, nil)
	g.CloseAndWait()

	g.MarkWaste(id, 100)

	node := g.GetNode(id)
	assert.Equal(t, PhaseQuarantined, node.Phase)
	assert.Equal(t, 100, node.RiskScore)
}

func TestGetConnectedComponent(t *testing.T) {
	g := NewGraph()
	n1 := MustParse("crn:devi:mock:global:test:node:0:n1")
	n2 := MustParse("crn:devi:mock:global:test:node:0:n2")
	n3 := MustParse("crn:devi:mock:global:test:node:0:n3")

	g.AddNode(n1, nil)
	g.AddNode(n2, nil)
	g.AddNode(n3, nil)
	g.AddEdge(n1, n2)

	g.CloseAndWait()

	comp := g.GetConnectedComponent(n1)
	assert.Len(t, comp, 2) // n1 and n2

	comp3 := g.GetConnectedComponent(n3)
	assert.Len(t, comp3, 1) // n3 only
}

func TestMockFactoryUsage(t *testing.T) {
	mf := NewMockFactory()
	mf.AddInstance("arn:instance-1", "running", 1*time.Hour)
	mf.Graph.CloseAndWait()

	node := mf.Graph.GetNode(MustParse("arn:instance-1"))
	assert.NotNil(t, node)
	assert.Equal(t, "running", node.Properties["State"])
}
