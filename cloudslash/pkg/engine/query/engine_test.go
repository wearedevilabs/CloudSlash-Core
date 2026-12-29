// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package query

import (
	"fmt"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/stretchr/testify/assert"
)

func TestQueryEngine(t *testing.T) {
	// Setup graph
	g := graph.NewGraph()

	// Node 1: Expensive AWS Instance
	id1 := crn.CRN{Provider: "aws", Service: "ec2", Type: "instance", ID: "i-1"}
	g.AddNode(id1, map[string]interface{}{"Tags": map[string]string{"Env": "Prod"}})

	// Sync to ensure node exists
	g.Sync()

	// Hackily set cost
	idx1, ok := g.GetID(id1)
	if !ok {
		t.Fatalf("Node 1 not found after sync")
	}
	g.Store.UpdateNode(idx1, func(n *graph.Node) { n.Cost = 1000.0 })

	// Verify Update
	n1 := g.GetNodeByID(idx1)
	if n1.Cost != 1000.0 {
		t.Fatalf("Failed to update node 1 cost. Got %f", n1.Cost)
	}

	// Node 2: Cheap Azure VM
	id2 := crn.CRN{Provider: "azure", Service: "compute", Type: "vm", ID: "vm-1"}
	g.AddNode(id2, map[string]interface{}{"Tags": map[string]string{"Env": "Dev"}})

	g.Sync()

	idx2, ok := g.GetID(id2)
	if !ok {
		t.Fatalf("Node 2 not found")
	}
	g.Store.UpdateNode(idx2, func(n *graph.Node) { n.Cost = 50.0 })

	// ValidFrom timestamps (Mock)
	// The previous test logic might have added them, but here we just use the engine logic.

	// Connect 1 -> 2
	g.AddEdge(id1, id2)
	g.Sync() // Sync edges
	// Connect 2 (No outgoing)

	// Init Engine
	qe, err := NewEngine(g)
	assert.NoError(t, err)

	tests := []struct {
		name     string
		query    string
		expected int
	}{
		{
			name:     "Provider Filter",
			query:    "crn.provider == 'aws'",
			expected: 1,
		},
		{
			name:     "Cost Filter",
			query:    "cost > 500.0",
			expected: 1,
		},
		{
			name:     "High Cost OR Azure",
			query:    "cost > 500.0 || crn.provider == 'azure'",
			expected: 2,
		},
		{
			name:     "Tags",
			query:    "tags['Env'] == 'Dev'",
			expected: 1,
		},
		{
			name:     "Edges Outgoing",
			query:    "edges.outgoing > 0",
			expected: 1, // Node 1
		},
		{
			name:     "Edges Incoming",
			query:    "edges.incoming > 0",
			expected: 1, // Node 2
		},
		{
			name:  "Orphaned (No Incoming or Outgoing)",
			query: "edges.incoming == 0 && edges.outgoing == 0",
			// Node 1 has outgoing. Node 2 has incoming. Neither is orphaned.
			expected: 0,
		},
		{
			name:     "Print Node Costs",
			query:    "cost >= 0.0",
			expected: 2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			nodes, err := qe.Execute(tt.query)
			assert.NoError(t, err)
			if tt.name == "Print Node Costs" {
				for _, n := range nodes {
					fmt.Printf("Node %s Cost: %f\n", n.IDStr(), n.Cost)
				}
			}
			assert.Equal(t, tt.expected, len(nodes))
		})
	}
}
