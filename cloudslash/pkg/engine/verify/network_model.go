// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package verify

import (
	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// NetworkNode represents a routable entity in the cloud network.
type NetworkNode struct {
	ID   string
	Type string // "instance", "subnet", "igw", "tgw", "peering"
	CIDR string // For routing logic
}

// Constraint represents a traffic filter (NACL, SG, Route).
type Constraint struct {
	Type        string // "allow", "deny"
	Protocol    string // "tcp", "udp", "all"
	PortRange   [2]int
	SourceCIDR  string
	Description string
}

// Packet represents the data flow we are verifying.
type Packet struct {
	Protocol string
	Port     int
	SrcIP    string // Symbolic or concrete
}

// Proof contains the verification result.
type Proof struct {
	Reachable bool
	Path      []string    // List of Node IDs in the trace
	Blocker   *Constraint // The specific rule that blocked the packet (if reachable=false)
	Trace     []string    // Detailed hop-by-hop log
}

// NetworkGraph abstracts the underlying graph for reachability analysis.
type NetworkGraph interface {
	GetNode(id string) *NetworkNode
	GetNeighbors(id string) []string
	GetConstraints(fromID, toID string) []Constraint
}

// Adapter to wrap UniversalGraph
type GraphAdapter struct {
	G *graph.Graph
}

func (ga *GraphAdapter) GetNode(id string) *NetworkNode {
	// Parse ID or lookup
	// Assuming ID is a CRN string
	crnObj, err := crn.Parse(id)
	if err != nil {
		return nil
	}

	internalID, ok := ga.G.GetID(crnObj)
	if !ok {
		return nil
	}

	node := ga.G.GetNodeByID(internalID)
	if node == nil {
		return nil
	}

	// Naive type inference
	return &NetworkNode{
		ID:   id,
		Type: "unknown", // To be refined
	}
}

func (ga *GraphAdapter) GetNeighbors(id string) []string {
	// Parse CRN
	crnObj, err := crn.Parse(id)
	if err != nil {
		return nil
	}
	internalID, ok := ga.G.GetID(crnObj)
	if !ok {
		return nil
	}

	// Get Outgoing Edges from Graph
	// In a real network, edges are bidirectional for physical links, but routing is directed.
	// Our graph has "Relation" edges (e.g. Subnet -> ACL).
	// The `reachability` engine expects "Packet Flow" edges.
	// We need to infer flow based on relations.
	// E.g. If Instance -> Subnet (is_in), then Instance CAN reach Subnet gateway.
	// For now, let's assume the graph ALREADY contains explicit "can_reach" edges or we traverse structural edges.
	// SIMPLIFICATION: We traverse all outgoing edges as potential paths.

	edges := ga.G.GetEdges(internalID)
	neighbors := make([]string, 0, len(edges))
	for _, edge := range edges {
		// Convert internal ID back to CRN string
		neighborNode := ga.G.GetNodeByID(edge.TargetID)
		if neighborNode != nil {
			neighbors = append(neighbors, neighborNode.CRN.String())
		}
	}
	return neighbors
}

func (ga *GraphAdapter) GetConstraints(fromID, toID string) []Constraint {
	// In a full implementation, we would look up the NACL/SG associated with the nodes/edges.
	// For this prototype/verification, we return empty constraints (allow all)
	// unless nodes have specific "Constraint" properties.
	return []Constraint{}
}
