// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package temporal

import (
	"strings"
	"sync"
	"sync/atomic"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/RoaringBitmap/roaring"
	gonum "gonum.org/v1/gonum/graph"
	"gonum.org/v1/gonum/graph/iterator"
)

// OverlayGraph implements a Copy-on-Write layer over the UniversalGraph.
// It serves as the "Future State" simulator for Pull Requests.
// It satisfies the graph.GraphStore interface.
type OverlayGraph struct {
	Base graph.GraphStore

	mu sync.RWMutex

	// Local Mutations
	// nodes contains both NEW and MODIFIED nodes.
	// If a node exists in Base but is in nodes, the local version takes precedence.
	nodes map[int64]*graph.Node

	// deletedNodes tracks IDs that have been destroyed in this simulation.
	deletedNodes map[int64]bool

	// edges tracks NEW or MODIFIED edges.
	// SourceID -> TargetID -> Edge
	edges map[int64]map[int64]graph.Edge

	// inEdges tracks NEW or MODIFIED edges for O(1) reverse lookup.
	// TargetID -> SourceID -> Edge
	inEdges map[int64]map[int64]graph.Edge

	// deletedEdges tracks destroyed edges.
	// SourceID -> TargetID -> bool
	deletedEdges map[int64]map[int64]bool

	// Local ID Generator (starts high to avoid collision or mocks base)
	// In reality, we probably want to reserve space or use a distinct range.
	// For Wasm/Single-Tenant, we can just increment.
	nodeHighWaterMark uint64
}

// NewOverlayGraph creates a new temporal overlay on top of a base graph.
func NewOverlayGraph(base graph.GraphStore) *OverlayGraph {
	// For simplicity, we assume we can just increment.
	// Ideally we'd read the atomic counter from base, but that's private.
	// We'll use a high offset that likely won't conflict for short-lived simulations,
	// or relies on the fact that existing Global IDs are stable.
	// Let's assume we can cast pointers or use a naive counter for now.
	// Better: Use a dedicated "Local" range (e.g. implicitly negative if int64 allowed,
	// But Roaring Bitmap handles uint32.
	// Let's just track locally.
	return &OverlayGraph{
		Base:              base,
		nodes:             make(map[int64]*graph.Node),
		deletedNodes:      make(map[int64]bool),
		edges:             make(map[int64]map[int64]graph.Edge),
		inEdges:           make(map[int64]map[int64]graph.Edge),
		deletedEdges:      make(map[int64]map[int64]bool),
		nodeHighWaterMark: 1000000000, // Arbitrary high start for local nodes?
	}
}

// --- Node Operations ---

func (o *OverlayGraph) AddNode(node *graph.Node) int64 {
	o.mu.Lock()
	defer o.mu.Unlock()

	// Check if exists in Base to preserve ID
	if id, ok := o.Base.GetNodeID(node.CRN); ok && !o.deletedNodes[id] {
		node.GraphID = id
	} else {
		// New Node
		if node.GraphID == 0 {
			// Generate Local ID
			node.GraphID = int64(atomic.AddUint64(&o.nodeHighWaterMark, 1))
		}
	}

	o.nodes[node.GraphID] = node
	// If it was marked deleted (undestroy?), unmark it
	delete(o.deletedNodes, node.GraphID)

	// Also need to maintain mapping for GetNodeID
	// But we don't have a separate crnMap here, we iterate or rely on node's CRN field?
	// GetNodeID will need to search.
	// Efficiency: We should probably maintain a local crnMap.

	return node.GraphID
}

func (o *OverlayGraph) GetNode(id int64) *graph.Node {
	o.mu.RLock()
	defer o.mu.RUnlock()

	// 1. Check Deleted
	if o.deletedNodes[id] {
		return nil
	}

	// 2. Check Local
	if n, ok := o.nodes[id]; ok {
		return n
	}

	// 3. Fallback to Base
	return o.Base.GetNode(id)
}

func (o *OverlayGraph) GetNodeID(id crn.CRN) (int64, bool) {
	o.mu.RLock()
	defer o.mu.RUnlock()

	// 1. Search Local Nodes (O(N_local) - slow if many local nodes, should optmize with map if needed)
	// For simulation, N is small (<1000). Iteration is fine.
	for _, n := range o.nodes {
		if n.CRN == id {
			return n.GraphID, true
		}
	}

	// 2. Check Base
	gid, ok := o.Base.GetNodeID(id)
	if ok {
		// 3. Ensure not deleted
		if o.deletedNodes[gid] {
			return 0, false
		}
		return gid, true
	}

	return 0, false
}

func (o *OverlayGraph) GetNodeByCRN(id crn.CRN) *graph.Node {
	gid, ok := o.GetNodeID(id)
	if !ok {
		return nil
	}
	return o.GetNode(gid)
}

func (o *OverlayGraph) UpdateNode(index int64, update func(*graph.Node)) {
	o.mu.Lock()
	defer o.mu.Unlock()

	// Ensure node is in local map before updating (Copy-on-Write)
	if _, ok := o.nodes[index]; !ok {
		// Fetch from Base
		baseNode := o.Base.GetNode(index)
		if baseNode == nil {
			return // Can't update non-existent
		}
		// Deep Copy
		copyNode := *baseNode
		// Deep copy maps/slices if necessary
		// Assuming Node struct is mostly value or we rely on Shallow Copy for now?
		// Base Node implementation:
		// Properties map[string]interface{}
		// Traits []string
		// We MUST deep copy these.
		if baseNode.Properties != nil {
			copyNode.Properties = make(map[string]interface{})
			for k, v := range baseNode.Properties {
				copyNode.Properties[k] = v
			}
		}
		if baseNode.Traits != nil {
			copyNode.Traits = make([]string, len(baseNode.Traits))
			copy(copyNode.Traits, baseNode.Traits)
		}

		o.nodes[index] = &copyNode
	}

	if n, ok := o.nodes[index]; ok {
		update(n)
	}
}

func (o *OverlayGraph) NodeCount() int {
	// Approximation: Base + Local - Deleted
	// Accurate count requires handling overlap.
	// For now, return Base count as approximation + local count.
	return o.Base.NodeCount() + len(o.nodes)
}

func (o *OverlayGraph) GetAllNodes() <-chan *graph.Node {
	ch := make(chan *graph.Node, 100)
	go func() {
		defer close(ch)

		o.mu.RLock()
		var locals []*graph.Node
		seen := make(map[int64]bool)
		for _, n := range o.nodes {
			locals = append(locals, n)
			seen[n.GraphID] = true
		}

		deleted := make(map[int64]bool)
		for k, v := range o.deletedNodes {
			deleted[k] = v
		}
		o.mu.RUnlock()

		for _, n := range locals {
			ch <- n
		}

		baseCh := o.Base.GetAllNodes()
		for n := range baseCh {
			if !seen[n.GraphID] && !deleted[n.GraphID] {
				ch <- n
			}
		}
	}()
	return ch
}

func (o *OverlayGraph) GetNodeIterator() graph.NodeIterator {
	nodes := o.GetAllNodes()
	return &channelIterator{nodes: nodes}
}

// --- Edge Operations ---

func (o *OverlayGraph) AddEdge(sourceIndex int64, edge graph.Edge) {
	o.mu.Lock()
	defer o.mu.Unlock()

	if o.edges[sourceIndex] == nil {
		o.edges[sourceIndex] = make(map[int64]graph.Edge)
	}
	o.edges[sourceIndex][int64(edge.TargetID)] = edge

	if o.inEdges[int64(edge.TargetID)] == nil {
		o.inEdges[int64(edge.TargetID)] = make(map[int64]graph.Edge)
	}
	o.inEdges[int64(edge.TargetID)][sourceIndex] = edge

	// Unmark deletion if exists
	if o.deletedEdges[sourceIndex] != nil {
		delete(o.deletedEdges[sourceIndex], int64(edge.TargetID))
	}
}

func (o *OverlayGraph) GetEdges(sourceIndex int64) []graph.Edge {
	o.mu.RLock()
	defer o.mu.RUnlock()

	// Base Edges
	baseEdges := o.Base.GetEdges(sourceIndex)

	// Merge Logic
	result := make([]graph.Edge, 0, len(baseEdges))
	baseMap := make(map[int64]bool)

	// 1. Process Base Edges
	for _, e := range baseEdges {
		target := int64(e.TargetID)

		// If locally deleted, skip
		if delMap, ok := o.deletedEdges[sourceIndex]; ok && delMap[target] {
			continue
		}

		// If locally modified/overwritten, skip (will define in step 2)
		if localMap, ok := o.edges[sourceIndex]; ok {
			if _, exists := localMap[target]; exists {
				continue
			}
		}

		result = append(result, e)
		baseMap[target] = true
	}

	// 2. Add Local Edges
	if localMap, ok := o.edges[sourceIndex]; ok {
		for _, e := range localMap {
			result = append(result, e)
		}
	}

	return result
}

func (o *OverlayGraph) GetReverseEdges(targetIndex int64) []graph.Edge {
	// 1. Get Base Reverse Edges
	baseRev := o.Base.GetReverseEdges(targetIndex)

	o.mu.RLock()
	defer o.mu.RUnlock()

	result := make([]graph.Edge, 0, len(baseRev))

	// Filter Base
	for _, e := range baseRev {
		// Use e.SourceID
		if delMap, ok := o.deletedEdges[e.SourceID]; ok && delMap[targetIndex] {
			continue
		}

		// Skip base if locally modified/overwritten
		if localMap, ok := o.edges[e.SourceID]; ok {
			if _, exists := localMap[targetIndex]; exists {
				continue
			}
		}

		result = append(result, e)
	}

	// Add Local incoming edges O(1)
	if incoming, ok := o.inEdges[targetIndex]; ok {
		for _, e := range incoming {
			result = append(result, e)
		}
	}

	return result
}

func (o *OverlayGraph) UpdateEdge(sourceIndex, targetIndex int64, update func(*graph.Edge)) {
	o.mu.Lock()
	defer o.mu.Unlock()

	// Copy-on-Write
	if o.edges[sourceIndex] == nil {
		o.edges[sourceIndex] = make(map[int64]graph.Edge)
	}

	if _, ok := o.edges[sourceIndex][targetIndex]; !ok {
		// Fetch from Base
		baseEdges := o.Base.GetEdges(sourceIndex) // Efficient?
		var found *graph.Edge
		for _, e := range baseEdges {
			if int64(e.TargetID) == targetIndex {
				found = &e
				break
			}
		}
		if found != nil {
			o.edges[sourceIndex][targetIndex] = *found
		}
	}

	if e, ok := o.edges[sourceIndex][targetIndex]; ok {
		// Update (Need pointer)
		// Since map stores value, we need to update and write back.
		// Or update func expects pointer.
		update(&e) // modifies local copy
		o.edges[sourceIndex][targetIndex] = e
	}
}

func (o *OverlayGraph) BatchWrite(nodes []*graph.Node, edges []graph.EdgeOp) error {
	for _, n := range nodes {
		o.AddNode(n)
	}
	for _, op := range edges {
		o.AddEdge(op.SourceIndex, op.Edge)
	}
	return nil
}

// --- Composite Indexing ---

func (o *OverlayGraph) QueryIndex(field, value string) *roaring.Bitmap {
	// 1. Base Query
	baseBM := o.Base.QueryIndex(field, value).Clone()

	o.mu.RLock()
	defer o.mu.RUnlock()

	// 2. Subtract Deleted Nodes
	// 3. Subtract Modified Nodes (because their properties might have changed)
	// Theoretically, we should only subtract if they NO LONGER match.
	// But it's safer/easier to subtract ALL local nodes from Base,
	// and then add back the ones that match from Local.
	// This ensures we use the "Fresh" truth.

	// Collect all local node IDs (Modified + New) AND Deleted
	masked := roaring.New()
	for id := range o.deletedNodes {
		masked.Add(uint32(id))
	}
	for id := range o.nodes {
		masked.Add(uint32(id))
	}

	// Remove masked from Base
	baseBM.AndNot(masked)

	// 4. Add Matching Local Nodes
	lcField := strings.ToLower(field)
	lcValue := strings.ToLower(value)

	for _, n := range o.nodes {
		// Manual Matcher
		match := false

		// Check standard fields
		switch lcField {
		case "provider":
			if strings.ToLower(n.CRN.Provider) == lcValue {
				match = true
			}
		case "service":
			if strings.ToLower(n.CRN.Service) == lcValue {
				match = true
			}
		case "type":
			if strings.ToLower(n.CRN.Type) == lcValue {
				match = true
			}
		case "region":
			if strings.ToLower(n.CRN.Region) == lcValue {
				match = true
			}
		case "account":
			if strings.ToLower(n.CRN.Account) == lcValue {
				match = true
			}
		}

		// Check Properties
		if !match {
			if v, ok := n.Properties[field]; ok {
				if str, okStr := v.(string); okStr && strings.ToLower(str) == lcValue {
					match = true
				}
			}
		}

		// Check Traits
		if !match {
			for _, t := range n.Traits {
				if strings.ToLower(t) == lcField && lcValue == "true" {
					match = true
					break
				}
			}
		}

		if match {
			baseBM.Add(uint32(n.GraphID))
		}
	}

	return baseBM
}

// GetMutations returns the local changes for analysis (e.g. Pricing Delta).
func (o *OverlayGraph) GetMutations() (updated []*graph.Node, deleted []int64) {
	o.mu.RLock()
	defer o.mu.RUnlock()

	updated = make([]*graph.Node, 0, len(o.nodes))
	for _, n := range o.nodes {
		updated = append(updated, n)
	}

	deleted = make([]int64, 0, len(o.deletedNodes))
	for id := range o.deletedNodes {
		deleted = append(deleted, id)
	}

	return updated, deleted
}

// --- Gonum Implementation (Partial) ---

func (o *OverlayGraph) Node(id int64) gonum.Node {
	return o.GetNode(id)
}

func (o *OverlayGraph) Nodes() gonum.Nodes {
	return iterator.NewNodes(nil) // Placeholder, ideally convert GetAllNodes
}

func (o *OverlayGraph) From(id int64) gonum.Nodes {
	// Need to implement efficiently
	edges := o.GetEdges(id)
	res := make(map[int64]gonum.Node)
	for _, e := range edges {
		if n := o.GetNode(int64(e.TargetID)); n != nil {
			res[int64(e.TargetID)] = n
		}
	}
	return iterator.NewNodes(res)
}

func (o *OverlayGraph) HasEdgeBetween(xid, yid int64) bool {
	return false // TODO
}

func (o *OverlayGraph) Edge(xid, yid int64) gonum.Edge {
	return nil // TODO
}

type channelIterator struct {
	nodes <-chan *graph.Node
	curr  *graph.Node
}

func (c *channelIterator) Next() bool {
	n, ok := <-c.nodes
	if !ok {
		return false
	}
	c.curr = n
	return true
}

func (c *channelIterator) Node() *graph.Node {
	return c.curr
}

func (c *channelIterator) Close() {}
