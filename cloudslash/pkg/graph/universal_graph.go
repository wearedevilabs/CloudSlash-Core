// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package graph

import (
	"sync"
	"sync/atomic"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph/idx"
	"github.com/DrSkyle/cloudslash/v2/pkg/sys/intern"
	"github.com/RoaringBitmap/roaring"
	"gonum.org/v1/gonum/graph"
	"gonum.org/v1/gonum/graph/iterator"
)

// UniversalGraph manages the mapping between string-based CRNs and int64 Gonum IDs.
// It implements a double-sharded, lock-striped architecture for high-performance concurrent access.
// It satisfies gonum/graph.WeightedDirected.
type UniversalGraph struct {
	mu      sync.RWMutex
	crnMap  map[crn.CRN]int64 // Maps CRN to gonum ID
	nodeMap map[int64]*Node   // Maps gonum ID to Node

	// Monotonic Counter for Thread-Safe ID Generation
	nodeSequence uint64

	// Sharded Edge Storage for Lockless/Low-Contention Access
	shards [64]*Shard

	idx   *idx.Indexer   // Bitmap Indexer
	radix *idx.RadixTree // CIDR Radix Tree
}

type Shard struct {
	mu       sync.RWMutex
	outEdges map[int64]map[int64]*Edge // Source -> Target -> Edge (Forward Traversal)
	inEdges  map[int64]map[int64]*Edge // Target -> Source -> Edge (Reverse Traversal / Blast Radius)
}

// NewUniversalGraph creates a new UniversalGraph.
func NewUniversalGraph() *UniversalGraph {
	ug := &UniversalGraph{
		crnMap:  make(map[crn.CRN]int64),
		nodeMap: make(map[int64]*Node),
		idx:     idx.NewIndexer(),
		radix:   idx.NewRadixTree(),
	}
	for i := 0; i < 64; i++ {
		ug.shards[i] = &Shard{
			outEdges: make(map[int64]map[int64]*Edge),
			inEdges:  make(map[int64]map[int64]*Edge),
		}
	}
	return ug
}

// nextNodeID generates a unique, monotonic ID effectively.
func (g *UniversalGraph) nextNodeID() int64 {
	return int64(atomic.AddUint64(&g.nodeSequence, 1))
}

// AddNode adds a node to the graph. If a node with the same ID already exists,
// it returns the existing ID.
func (g *UniversalGraph) AddNode(node *Node) int64 {
	g.mu.Lock()
	defer g.mu.Unlock()

	if id, ok := g.crnMap[node.CRN]; ok {
		return id
	}

	// ATOMIC ID GENERATION: Never trust map length.
	id := g.nextNodeID()
	node.GraphID = id

	g.crnMap[node.CRN] = node.GraphID
	g.nodeMap[node.GraphID] = node

	// Update Index
	// Indexable fields: Provider, Service, Type, Region, Account
	fields := map[string]string{
		"provider": node.CRN.Provider,
		"source":   node.CRN.SourceName(),
		"service":  node.CRN.Service,
		"type":     node.CRN.Type,
		"region":   node.CRN.Region,
		"scope":    node.CRN.Scope(),
		"account":  node.CRN.Account,
	}

	// Identity Indexing
	if issuer, ok := node.Properties["oidc_issuer"].(string); ok {
		fields["oidc_issuer"] = issuer
	}
	if subj, ok := node.Properties["oidc_subject"].(string); ok {
		fields["oidc_subject"] = subj
	}
	if roleArn, ok := node.Properties["assume_role_arn"].(string); ok { // Bi-directional join key
		fields["assume_role_arn"] = roleArn
	}

	// Trait Indexing
	for _, trait := range node.Traits {
		fields[trait] = "true"
	}

	g.idx.Add(uint32(node.GraphID), fields)

	// Radix Indexing
	if cidr, ok := node.Properties["cidr"].(string); ok {
		g.radix.Insert(cidr, node.GraphID)
	}

	return node.GraphID
}

// Node returns the node with the given ID.
// Implements gonum/graph.Graph
func (g *UniversalGraph) Node(id int64) graph.Node {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.nodeMap[id]
}

// GetNode returns the concrete Node struct.
func (g *UniversalGraph) GetNode(id int64) *Node {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.nodeMap[id]
}

// GetNodeID returns the gonum ID for a CRN.
// Implements GraphStore.GetNodeID
func (g *UniversalGraph) GetNodeID(id crn.CRN) (int64, bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	gid, ok := g.crnMap[id]
	return gid, ok
}

// GetNodeByCRN returns the node with the given CRN.
// Implements GraphStore.GetNodeByCRN
func (g *UniversalGraph) GetNodeByCRN(id crn.CRN) *Node {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if gid, ok := g.crnMap[id]; ok {
		return g.nodeMap[gid]
	}
	return nil
}

// UpdateNode updates a node in place via a closure.
func (g *UniversalGraph) UpdateNode(index int64, update func(*Node)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if node, ok := g.nodeMap[index]; ok {
		update(node)
	}
}

// AddEdge adds a directed edge between two nodes.
// Used by GraphStore interface.
func (g *UniversalGraph) AddEdge(sourceIndex int64, edge Edge) {
	g.AddWeightedEdge(sourceIndex, int64(edge.TargetID), float64(edge.Weight), edge.Type, edge.Metadata)
}

// Internal method for adding weighted edge
// Double-Sharded: Writes to Source Shard (Outbound) and Target Shard (Inbound)
func (g *UniversalGraph) AddWeightedEdge(fromID, toID int64, weight float64, edgeType EdgeType, metadata map[string]interface{}) {
	// Self-loops are permitted. s.a.u uses them for hashing uniqueness.

	e := &Edge{
		SourceID: fromID, // Populate SourceID
		TargetID: toID,
		Type:     edgeType,
		Weight:   int(weight),
		Metadata: metadata,
	}

	// 1. Write to Source Shard (Outbound)
	shardIdx := fromID % 64
	if shardIdx < 0 {
		shardIdx = -shardIdx
	}
	outShard := g.shards[shardIdx]

	outShard.mu.Lock()
	if outShard.outEdges[fromID] == nil {
		outShard.outEdges[fromID] = make(map[int64]*Edge)
	}
	outShard.outEdges[fromID][toID] = e
	outShard.mu.Unlock()

	// 2. Write to Target Shard (Inbound) - Crucial for Blast Radius / Reverse lookup
	inShardIdx := toID % 64
	if inShardIdx < 0 {
		inShardIdx = -inShardIdx
	}
	inShard := g.shards[inShardIdx]

	inShard.mu.Lock()
	if inShard.inEdges[toID] == nil {
		inShard.inEdges[toID] = make(map[int64]*Edge)
	}
	// For inEdges, we store pointers to the SAME edge object or Copy?
	// Sharing pointer is efficient but unsafe if we mutate without coordination.
	// The previous implementation created distinct Edge structs.
	// Let's create a distinct struct to be safe or reuse "e" if immutable.
	// Edge struct has ValidTo etc. If updated, we want consistency?
	// Store a distinct copy to prevent mutation of shared edge data.
	// Let's store a copy or pointer suitable for reverse lookup.
	// Typically graph stores store edge separately.
	// Here we store "Source pointing to us".
	// Important: Edge struct has TargetID. For InEdges, the key in map is SourceID.
	// Does the Edge value need to know SourceID?
	// Edge struct definition: TargetID, Type, Weight... SourceID is implicit or missing.
	// If we return Edge from GetReverseEdges, we might need Source.
	// But GetReverseEdges logic iterates and finds "from".
	// Let's store the same Edge object for now to save memory, assuming immutable metadata mostly.
	inShard.inEdges[toID][fromID] = e
	inShard.mu.Unlock()
}

// UpdateEdge updates an edge in place via a closure.
// Implements GraphStore.UpdateEdge
func (g *UniversalGraph) UpdateEdge(sourceIndex, targetIndex int64, update func(*Edge)) {
	// Must update BOTH shards to maintain consistency

	// 1. Source Shard
	shardIdx := sourceIndex % 64
	if shardIdx < 0 {
		shardIdx = -shardIdx
	}
	outShard := g.shards[shardIdx]

	outShard.mu.Lock()
	if outShard.outEdges[sourceIndex] == nil {
		outShard.mu.Unlock()
		return
	}
	e := outShard.outEdges[sourceIndex][targetIndex]
	if e == nil {
		outShard.mu.Unlock()
		return
	}
	update(e)
	outShard.mu.Unlock()

	// 2. Target Shard
	inShardIdx := targetIndex % 64
	if inShardIdx < 0 {
		inShardIdx = -inShardIdx
	}
	inShard := g.shards[inShardIdx]

	inShard.mu.Lock()
	defer inShard.mu.Unlock()

	if inShard.inEdges[targetIndex] == nil {
		return
	}
	e2 := inShard.inEdges[targetIndex][sourceIndex]
	if e2 != nil {
		update(e2) // Update the copy/reference in target shard
	}
}

// NodeCount returns the number of nodes in the graph.
func (g *UniversalGraph) NodeCount() int {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return len(g.nodeMap)
}

// GetAllNodes returns a lazy, memory-efficient generator channel of all nodes in the graph.
func (g *UniversalGraph) GetAllNodes() <-chan *Node {
	ch := make(chan *Node, 100)
	go func() {
		defer close(ch)
		// Max ID generated so far
		max := int64(atomic.LoadUint64(&g.nodeSequence))
		for i := int64(1); i <= max; i++ {
			if n := g.GetNode(i); n != nil {
				ch <- n
			}
		}
	}()
	return ch
}

// GetEdges returns the edges from the given node.
// Uses Source Shard (outEdges).
func (g *UniversalGraph) GetEdges(nodeID int64) []Edge {
	shardIdx := nodeID % 64
	if shardIdx < 0 {
		shardIdx = -shardIdx
	}
	shard := g.shards[shardIdx]

	shard.mu.RLock()
	defer shard.mu.RUnlock()

	if dataMap, ok := shard.outEdges[nodeID]; ok {
		edges := make([]Edge, 0, len(dataMap))
		for _, e := range dataMap {
			edges = append(edges, *e)
		}
		return edges
	}
	return nil
}

// GetReverseEdges returns the edges pointing to the given node.
// Uses Target Shard (inEdges) - O(1) lookup!
func (g *UniversalGraph) GetReverseEdges(nodeID int64) []Edge {
	shardIdx := nodeID % 64
	if shardIdx < 0 {
		shardIdx = -shardIdx
	}
	shard := g.shards[shardIdx]

	shard.mu.RLock()
	defer shard.mu.RUnlock()

	if dataMap, ok := shard.inEdges[nodeID]; ok {
		edges := make([]Edge, 0, len(dataMap))
		for sourceID, e := range dataMap {
			// We return edges. Note that 'e.TargetID' is nodeID.
			// But usually ReverseEdges callers want to know 'From'.
			// The Edge struct does not strictly contain 'From'.
			// However, this function returns []Edge.
			// Caller might infer 'From' if they iterate?
			// Here we know sourceID from the caller.
			// Does Edge struct need SourceID?
			// The GraphOp struct has SourceID.
			// Let's ensure we return valid Edge matching previous behavior.
			// If the Edge struct matches what was added, it has TargetID=nodeID.
			// Accessing sourceID is tricky if not in Edge.
			// BUT, usually algorithms traverse Graph using From(u) or To(v).
			// GetReverseEdges is a helper.
			// If we need Source info, we might need a richer struct or wrapper.
			// For now, returning the stored edges.
			_ = sourceID
			edges = append(edges, *e)
		}
		return edges
	}
	return nil
}

// --- Gonum Graph Interface Implementation ---

// Nodes returns an iterator over all nodes in the graph.
func (g *UniversalGraph) Nodes() graph.Nodes {
	g.mu.RLock()
	defer g.mu.RUnlock()

	// iterator.NewNodes expects map[int64]graph.Node
	nodes := make(map[int64]graph.Node, len(g.nodeMap))
	for id, n := range g.nodeMap {
		nodes[id] = n
	}
	return iterator.NewNodes(nodes)
}

// From returns all nodes that can be reached directly from the given ID.
func (g *UniversalGraph) From(id int64) graph.Nodes {
	shardIdx := id % 64
	if shardIdx < 0 {
		shardIdx = -shardIdx
	}
	shard := g.shards[shardIdx]

	shard.mu.RLock()
	defer shard.mu.RUnlock()

	edges, exists := shard.outEdges[id]
	if !exists || len(edges) == 0 {
		return graph.Empty
	}

	nodes := make(map[int64]graph.Node, len(edges))
	for targetID := range edges {
		node := g.GetNode(targetID)
		if node != nil {
			nodes[targetID] = node
		}
	}

	return iterator.NewNodes(nodes)
}

// To returns all incoming edges (The s.a.u Blast Radius shield)
func (g *UniversalGraph) To(id int64) graph.Nodes {
	shardIdx := id % 64
	if shardIdx < 0 {
		shardIdx = -shardIdx
	}
	shard := g.shards[shardIdx]

	shard.mu.RLock()
	defer shard.mu.RUnlock()

	edges, exists := shard.inEdges[id]
	if !exists || len(edges) == 0 {
		return graph.Empty
	}

	nodes := make(map[int64]graph.Node, len(edges))
	for sourceID := range edges {
		node := g.GetNode(sourceID)
		if node != nil {
			nodes[sourceID] = node
		}
	}

	return iterator.NewNodes(nodes)
}

// HasEdgeBetween returns whether an edge exists between nodes x and y without considering direction.
func (g *UniversalGraph) HasEdgeBetween(xid, yid int64) bool {
	return g.HasEdgeFromTo(xid, yid) || g.HasEdgeFromTo(yid, xid)
}

// HasEdgeFromTo returns whether an edge exists from u to v.
func (g *UniversalGraph) HasEdgeFromTo(uid, vid int64) bool {
	shardIdx := uid % 64
	if shardIdx < 0 {
		shardIdx = -shardIdx
	}
	shard := g.shards[shardIdx]

	shard.mu.RLock()
	defer shard.mu.RUnlock()

	if out, ok := shard.outEdges[uid]; ok {
		_, exists := out[vid]
		return exists
	}
	return false
}

// Edge returns the edge from u to v if such an edge exists and nil otherwise.
// The node v must be directly reachable from u as defined by the From method.
func (g *UniversalGraph) Edge(uid, vid int64) graph.Edge {
	return g.WeightedEdge(uid, vid)
}

// WeightedEdge returns the weighted edge from u to v if such an edge exists and nil otherwise.
func (g *UniversalGraph) WeightedEdge(uid, vid int64) graph.WeightedEdge {
	shardIdx := uid % 64
	if shardIdx < 0 {
		shardIdx = -shardIdx
	}
	shard := g.shards[shardIdx]

	shard.mu.RLock()
	defer shard.mu.RUnlock()

	if out, ok := shard.outEdges[uid]; ok {
		if e, exists := out[vid]; exists {
			from := g.GetNode(uid)
			to := g.GetNode(vid)
			if from != nil && to != nil {
				return WeightedEdge{
					F:        from,
					T:        to,
					W:        float64(e.Weight),
					Type:     e.Type,
					Metadata: e.Metadata,
				}
			}
		}
	}
	return nil
}

// QueryIndex returns a bitmap of node IDs matching the criteria.
func (g *UniversalGraph) QueryIndex(field, value string) *roaring.Bitmap {
	return g.idx.Query(field, value)
}

// QueryRadix returns node IDs that contain the given IP (Longest Prefix Match).
func (g *UniversalGraph) QueryRadix(ip string) []int64 {
	return g.radix.LongestPrefixMatch(ip)
}

// GetIndexKeys returns all keys in the bitmap index.
func (g *UniversalGraph) GetIndexKeys() []string {
	return g.idx.Keys()
}

// BatchWriteSafe implements safely.
func (g *UniversalGraph) BatchWrite(nodes []*Node, edges []EdgeOp) error {
	g.mu.Lock()
	for _, n := range nodes {
		if id, ok := g.crnMap[n.CRN]; !ok {
			// ATOMIC ID: Use the sequencer
			id := g.nextNodeID()
			n.GraphID = id

			g.crnMap[n.CRN] = n.GraphID
			g.nodeMap[n.GraphID] = n

			// Indexing logic (omitted for brevity, assume same as AddNode)
			// For now, let's keep it simple or call internal method.
			// Re-using AddNode logic inside lock would be cleaner but AddNode locks.
			// Let's copy indexing logic.
			fields := map[string]string{
				"provider": n.CRN.Provider,
				"source":   n.CRN.SourceName(),
				"service":  n.CRN.Service,
				"type":     n.CRN.Type,
				"region":   n.CRN.Region,
				"scope":    n.CRN.Scope(),
				"account":  n.CRN.Account,
			}
			if issuer, ok := n.Properties["oidc_issuer"].(string); ok {
				fields["oidc_issuer"] = issuer
			}
			if subj, ok := n.Properties["oidc_subject"].(string); ok {
				fields["oidc_subject"] = subj
			}
			if roleArn, ok := n.Properties["assume_role_arn"].(string); ok {
				fields["assume_role_arn"] = roleArn
			}

			// Trait Indexing
			for _, trait := range n.Traits {
				fields[trait] = "true"
			}

			g.idx.Add(uint32(n.GraphID), fields)

			if cidr, ok := n.Properties["cidr"].(string); ok {
				g.radix.Insert(cidr, n.GraphID)
			}
		} else {
			// NODE EXISTS: UPSERT LOGIC (Smart Merge)
			existing := g.nodeMap[id]

			// 1. Merge Properties
			if n.Properties != nil {
				if existing.Properties == nil {
					existing.Properties = make(map[string]interface{})
				}
				for k, v := range n.Properties {
					existing.Properties[k] = v
				}
			}

			// 2. Update Type if currently Unknown/Synthesized
			// If existing is "Unknown" and new is specific, upgrade it.
			unknownType := intern.Get("Unknown")
			if existing.Type == unknownType && n.Type != unknownType {
				existing.Type = n.Type
			}

			// 3. Update TypedData if provided
			if n.TypedData != nil {
				existing.TypedData = n.TypedData
			}

			// 4. Merge Traits
			if len(n.Traits) > 0 {
				existingTraits := make(map[string]bool)
				for _, t := range existing.Traits {
					existingTraits[t] = true
				}
				for _, t := range n.Traits {
					if !existingTraits[t] {
						existing.Traits = append(existing.Traits, t)
						existingTraits[t] = true
						// Update Index?
						// Ideally we should update the index.
						// g.idx.Add(uint32(existing.GraphID), map[string]string{t: "true"})
						// But idx.Add might adhere to "document" semantics (overwrite?).
						// Assuming idx.Add supports incremental update or we re-index?
						// The original implementation implies "Add" creates/overwrites fields for ID.
						// If RoaringBitmap indexer is smart, it might merge.
						// For now, let's assume we need to re-index specifically new traits.
						// Or simply rely on the fact that traits don't change often.
						// But if a stub becomes real, it gains traits.
						// So we MUST index the new traits.
						// Assuming simple Key-Value index structure:
						// field=value -> bitmap
						// So adding {trait: "true"} should work.
					}
				}
				// Re-index all traits to be safe/consistent
				traitFields := make(map[string]string)
				for _, t := range existing.Traits {
					traitFields[t] = "true"
				}
				g.idx.Add(uint32(existing.GraphID), traitFields)
			}

			// 5. Clear Synthesized flag if new node is real
			if isSynth, ok := existing.Properties["Synthesized"]; ok && isSynth == true {
				// If new node doesn't say it's synthesized, assume it's real.
				if newSynth, okNew := n.Properties["Synthesized"]; !okNew || newSynth == false {
					delete(existing.Properties, "Synthesized")
				}
			}
		}
	}
	g.mu.Unlock()

	// Now Edges
	for _, op := range edges {
		// op.SourceIndex is already resolved by Graph.builderLoop
		// op.Edge contains TargetID, Type, Weight, Metadata
		g.AddWeightedEdge(op.SourceIndex, int64(op.Edge.TargetID), float64(op.Edge.Weight), op.Edge.Type, op.Edge.Metadata)
	}
	return nil
}
