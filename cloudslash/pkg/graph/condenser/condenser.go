// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package condenser

import (
	"fmt"
	"sort"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// Condenser shrinks a graph by merging identical leaf nodes.
type Condenser struct {
	Original graph.GraphStore
}

func New(store graph.GraphStore) *Condenser {
	return &Condenser{Original: store}
}

// Condense returns a new in-memory graph with SuperNodes.
func (c *Condenser) Condense() (*graph.UniversalGraph, error) {
	out := graph.NewUniversalGraph()

	// 1. Identify "Leaf Candidates" and "Core Nodes"
	// Leaf Candidate: Out-Degree 0 (or specific types?)
	// For cloud infrastructure, a leaf is usually something that doesn't "contain" or "run" other things.
	// However, an EC2 instance might have outgoing edges to a Subnet (AttachedTo).
	// In our Directed Graph, "AttachedTo" might be Outgoing.
	// True "Leaf" in usage often implies symmetry.
	// If two nodes have:
	// - Same Type
	// - Same Properties (ignoring ID/Name)
	// - Same Neighbor Set (Outgoing and Incoming)
	// Then they are isomorphic and can be condensed.

	allNodes := c.Original.GetAllNodes()

	// Grouping Key -> List of NodeIDs
	groups := make(map[string][]int64)

	for n := range allNodes {
		key := c.computeGroupKey(n)
		groups[key] = append(groups[key], n.GraphID)
	}

	// 2. Build Condensed Graph
	// In a real implementation we would need to be careful about edges between groups.
	// But for "fingerprinting", we just need the structural representation.
	// If we merge nodes, we must merge their edges.

	// Mapping: OldID -> NewSuperNodeID
	// oldToNew := make(map[int64]int64)

	var nextID int64 = 1

	for _, ids := range groups {
		// Create SuperNode
		// Representative is the first node
		repNode := c.Original.GetNode(ids[0])

		// Weight = count of nodes in this group
		count := len(ids)

		superNode := &graph.Node{
			GraphID:    nextID,
			CRN:        repNode.CRN,  // Use representative CRN? Or a synthetic one?
			Type:       repNode.Type, // Already interned
			Properties: copyProps(repNode.Properties),
		}
		superNode.Properties["__weight__"] = count
		if count > 1 {
			superNode.Properties["__super_ids__"] = fmt.Sprintf("%d nodes", count)
		}

		out.AddNode(superNode)

		// Add Edges (from representative)
		// Note: This is a simplification. If nodes in group have diff edges, they shouldn't be grouped.
		// computeGroupKey MUST include edge signatures.

		// We re-create edges in the new graph pointing to *other SuperNodes*.
		// This requires 2 passes: 1. Create SuperNodes, 2. Link them.
		nextID++
	}

	// Re-linking is complex O(Groups^2).
	// Let's refine the strategy:
	// The "Fingerprinting" use case allows us to just feed the weighted nodes to WL
	// IF the edges are correctly preserved.
	// But WL relies on edges.
	// If we condense, we need to condense edges too.

	// Revised Strategy:
	// Only condense leaf-like structures (Simplification for now).
	// Or: Just run WL on the original graph?
	// User Prompt: "Graph Condensation ... Before running WL, collapse symmetrical identical leaf nodes... You run WL on the condensed graph".

	// If we group by (Type + Props + Neighbors), we effectively run 1 iteration of Color Refinement.
	// Let's rely on the GroupKey including neighbor info.

	// Pass 2: Linking
	// A mapping from OldID -> SuperNodeID is needed to rewrite edges.
	idMap := make(map[int64]int64)
	nextID = 1
	sortedKeys := make([]string, 0, len(groups))
	for k := range groups {
		sortedKeys = append(sortedKeys, k)
	}
	sort.Strings(sortedKeys) // Deterministic order

	for _, key := range sortedKeys {
		ids := groups[key]
		superID := nextID
		for _, oldID := range ids {
			idMap[oldID] = superID
		}

		// Add Node
		rep := c.Original.GetNode(ids[0])
		sNode := &graph.Node{
			GraphID:    superID,
			CRN:        rep.CRN,
			Type:       rep.Type,
			Properties: copyProps(rep.Properties),
		}
		sNode.Properties["__weight__"] = len(ids)
		out.AddNode(sNode)
		nextID++
	}

	// Add Edges
	// Iterate over super nodes (keys), check representative's edges, remap target to superID.
	// Use 'set' to avoid duplicate edges between same two supernodes (multigraph -> weighted edge?)

	for _, key := range sortedKeys {
		ids := groups[key]
		repID := ids[0]
		superID := idMap[repID]

		// Outgoing
		edges := c.Original.GetEdges(repID)
		seenEdges := make(map[string]bool)

		for _, e := range edges {
			targetSuperID := idMap[e.TargetID]
			edgeKey := fmt.Sprintf("%d-%s", targetSuperID, e.Type)

			if !seenEdges[edgeKey] {
				out.AddWeightedEdge(superID, targetSuperID, float64(e.Weight), e.Type, nil)
				seenEdges[edgeKey] = true
			}
		}
	}

	return out, nil
}

func (c *Condenser) computeGroupKey(n *graph.Node) string {
	// 1. Structural Hash of Node itself
	// We ignore ID and Name-like unique fields usually, but for exact symmetry,
	// we want identical properties except ID.
	// User said: "5000 identical EC2 instance... attached to same Subnet".
	// Identical properties except for unique fields (ID, Name, Arn).

	// Properties to exclude from hash: "Name", "ID", "Arn"?
	// heuristic: Exclude fields that look unique?
	// Or simpler: User logic. "Symmetrical".
	// Let's hash Type + Selected Props.

	var sb strings.Builder
	sb.WriteString(n.TypeStr())
	sb.WriteString("|")

	// Sorted Props
	keys := make([]string, 0, len(n.Properties))
	for k := range n.Properties {
		if isUniqueField(k) {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		sb.WriteString(k)
		sb.WriteString("=")
		sb.WriteString(fmt.Sprintf("%v", n.Properties[k]))
		sb.WriteString(";")
	}

	sb.WriteString("|EDGES:")

	// Neighbors (Outgoing)
	edges := c.Original.GetEdges(n.GraphID)
	// Sort edges by Type + TargetID for deterministic hashing.
	// "Attached to Same Subnet". Subnet has a fixed ID.
	// If the leaf connects to a Core node (Subnet), the Subnet ID is part of the symmetry key.
	// If it connects to another leaf, it's recursive (handled by WL).
	// For condensation Phase 1, we can assume neighbors are "Anchors".

	edgeSig := make([]string, 0, len(edges))
	for _, e := range edges {
		// We use TargetID in signature.
		// If Target is also being condensed, this breaks.
		// But usually we condense Leves pointing to Shared Storage/Net.
		// Shared Storage/Net are likely unique or few.
		// Let's try strictly hashing TargetID.
		edgeSig = append(edgeSig, fmt.Sprintf("%s->%d", e.Type, e.TargetID))
	}
	sort.Strings(edgeSig)
	sb.WriteString(strings.Join(edgeSig, ","))

	return sb.String()
}

func isUniqueField(k string) bool {
	lower := strings.ToLower(k)
	return lower == "name" || lower == "id" || lower == "arn" || lower == "crn" || strings.Contains(lower, "id")
}

func copyProps(m map[string]interface{}) map[string]interface{} {
	cp := make(map[string]interface{})
	for k, v := range m {
		cp[k] = v
	}
	return cp
}
