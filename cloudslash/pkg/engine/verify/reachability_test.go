// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package verify

import (
	"github.com/stretchr/testify/assert"
	"testing"
)

// MockNetworkGraph for testing pure reachability logic without complex graph adapter.
type MockNetworkGraph struct {
	Nodes       map[string]*NetworkNode
	Edges       map[string][]string
	Constraints map[string][]Constraint // key: "from|to"
}

func (m *MockNetworkGraph) GetNode(id string) *NetworkNode {
	return m.Nodes[id]
}

func (m *MockNetworkGraph) GetNeighbors(id string) []string {
	return m.Edges[id]
}

func (m *MockNetworkGraph) GetConstraints(from, to string) []Constraint {
	key := from + "|" + to
	return m.Constraints[key]
}

func TestVerifyReachability_PathExists(t *testing.T) {
	// Topology: Internet -> IGW -> Subnet -> Instance
	mockNet := &MockNetworkGraph{
		Nodes: map[string]*NetworkNode{
			"internet": {ID: "internet", Type: "external"},
			"igw":      {ID: "igw", Type: "igw"},
			"subnet":   {ID: "subnet", Type: "subnet"},
			"instance": {ID: "instance", Type: "instance"},
		},
		Edges: map[string][]string{
			"internet": {"igw"},
			"igw":      {"subnet"},
			"subnet":   {"instance"},
		},
		Constraints: make(map[string][]Constraint),
	}

	// Test: Can Internet reach Instance on Port 443?
	proof, err := VerifyReachability(mockNet, "internet", "instance", 443)
	assert.NoError(t, err)
	assert.True(t, proof.Reachable)
	assert.Equal(t, []string{"internet", "igw", "subnet", "instance"}, proof.Path)
}

func TestVerifyReachability_BlockedByConstraint(t *testing.T) {
	// Topology: Internet -> IGW -> Subnet -[Blocked Port 80]-> Instance
	mockNet := &MockNetworkGraph{
		Nodes: map[string]*NetworkNode{
			"internet": {ID: "internet", Type: "external"},
			"igw":      {ID: "igw", Type: "igw"},
			"subnet":   {ID: "subnet", Type: "subnet"},
			"instance": {ID: "instance", Type: "instance"},
		},
		Edges: map[string][]string{
			"internet": {"igw"},
			"igw":      {"subnet"},
			"subnet":   {"instance"},
		},
		Constraints: map[string][]Constraint{
			"subnet|instance": {
				{Type: "deny", PortRange: [2]int{80, 80}, Description: "Block HTTP"},
			},
		},
	}

	// Test: Can Internet reach Instance on Port 80?
	proof, err := VerifyReachability(mockNet, "internet", "instance", 80)
	assert.NoError(t, err)
	assert.False(t, proof.Reachable)

	// Test: Can Internet reach Instance on Port 443? (Should pass)
	proof2, err := VerifyReachability(mockNet, "internet", "instance", 443)
	assert.NoError(t, err)
	assert.True(t, proof2.Reachable)
}
