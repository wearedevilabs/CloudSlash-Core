// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package graph

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/sys/intern"
	"gonum.org/v1/gonum/graph/topo"
)

var ErrGraphClosed = errors.New("graph is closed")

type EdgeType string

const (
	EdgeTypeAttachedTo EdgeType = "AttachedTo"
	EdgeTypeSecuredBy  EdgeType = "SecuredBy"
	EdgeTypeContains   EdgeType = "Contains"
	EdgeTypeRuns       EdgeType = "Runs" // Container orchestration.
	EdgeTypeFlowsTo    EdgeType = "FlowsTo"
	EdgeTypeGrants     EdgeType = "Grants" // IAM permission/assumption.
	EdgeTypeUses       EdgeType = "Uses"   // Dependency.
	EdgeTypeUnknown    EdgeType = "Unknown"
	EdgeTypePeer       EdgeType = "Peer" // Cross-cloud peer relationship via CRN tags.
)

// ReachabilityState is defined in cloud_node.go

type Edge struct {
	SourceID int64 // Critical for Reverse Lookups
	TargetID int64
	Type     EdgeType
	Weight   int
	// Friction is the egress cost in $/GB — set by rosetta.HydratePhysics() based on AZ topology.
	Friction float64
	Metadata map[string]interface{}

	// Temporal Fields
	ValidFrom int64
	ValidTo   int64
}

type GraphMetadata struct {
	Partial      bool
	FailedScopes []ScopeError
}

type ScopeError struct {
	Scope string
	Error string
}

type GraphOp struct {
	Kind      string  // "Node" or "Edge"
	ID        crn.CRN // For Node ops, the CRN
	Type      string  // For Node ops, the string Type (Resource Type from CRN? Or internal type?)
	Props     map[string]interface{}
	TypedData interface{} // For Node ops
	Traits    []string    // Semantic Traits
	SourceID  crn.CRN     // For Edge ops
	TargetID  crn.CRN     // For Edge ops
	EdgeType  EdgeType
	Weight    int
	// SyncDone is closed by the op consumer when a Sync op is fully processed,
	// allowing the caller to safely await completion.
	SyncDone chan struct{}
}

type Graph struct {
	Mu       sync.RWMutex
	Store    GraphStore
	Metadata GraphMetadata

	// Pipeline
	opChan    chan GraphOp
	buildDone chan struct{}
	quitChan  chan struct{}
	closed    bool
}

// NewGraph initializes a new graph with the default in-memory store.
func NewGraph() *Graph {
	return NewGraphWithStore(NewUniversalGraph())
}

// NewGraphWithStore initializes a new graph with a specific store backend.
func NewGraphWithStore(store GraphStore) *Graph {
	g := &Graph{
		Store:     store,
		Metadata:  GraphMetadata{Partial: false},
		opChan:    make(chan GraphOp, 10000),
		buildDone: make(chan struct{}),
		quitChan:  make(chan struct{}),
		closed:    false,
	}

	// Start builder goroutine
	go g.builderLoop()
	return g
}

// CloseAndWait finalizes the graph.
// It uses a sentinel value to stop the builder loop safely without closing the channel,
// preventing panics in concurrent writers.
func (g *Graph) CloseAndWait() {
	g.Mu.Lock()
	if g.closed {
		g.Mu.Unlock()
		return
	}
	g.closed = true
	g.Mu.Unlock()

	// Signal exit via dedicated channel (non-blocking)
	close(g.quitChan)
	<-g.buildDone
}

// Sync blocks until all currently queued operations are processed.
// Useful for testing.
func (g *Graph) Sync() {
	g.Mu.Lock()
	if g.closed {
		g.Mu.Unlock()
		return
	}
	g.Mu.Unlock()

	// Send a sync op
	done := make(chan struct{})
	g.opChan <- GraphOp{
		Kind:     "Sync",
		SyncDone: done,
	}
	<-done
}

func (g *Graph) builderLoop() {
	defer close(g.buildDone)

	// Buffer configuration
	const batchSize = 5000
	const flushInterval = 50 * time.Millisecond

	buffer := make([]GraphOp, 0, batchSize)
	ticker := time.NewTicker(flushInterval)
	defer ticker.Stop()

	flush := func() {
		if len(buffer) == 0 {
			return
		}

		g.Mu.Lock()
		defer g.Mu.Unlock()

		var pendingNodes []*Node
		var edgeOps []EdgeOp

		flushNodes := func() {
			if len(pendingNodes) > 0 {
				g.Store.BatchWrite(pendingNodes, nil)
				pendingNodes = pendingNodes[:0]
			}
		}

		for _, op := range buffer {
			if op.Kind == "Node" {
				if idx, ok := g.Store.GetNodeID(op.ID); ok {
					flushNodes()
					g.Store.UpdateNode(idx, func(n *Node) {
						n.Properties = op.Props
						n.TypedData = op.TypedData
						n.Traits = op.Traits
						if cost, ok := op.Props["cost"].(float64); ok {
							n.Cost = cost
						} else if costInt, ok := op.Props["cost"].(int); ok {
							n.Cost = float64(costInt)
						}
						if isWaste, ok := op.Props["is_waste"].(bool); ok {
							n.IsWaste = isWaste
						}
						if reason, ok := op.Props["waste_reason"].(string); ok {
							n.WasteReason = reason
						} else if reason, ok := op.Props["risk_reason"].(string); ok {
							n.WasteReason = reason
						}
						if score, ok := op.Props["risk_score"].(int); ok {
							n.RiskScore = score
						}
					})
				} else {
					resourceType := intern.Get(op.Type)
					n := &Node{
						CRN:        op.ID,
						ResourceID: intern.Get(op.ID.String()),
						Type:       resourceType,
						Properties: op.Props,
						TypedData:  op.TypedData,
						Traits:     op.Traits,
						Phase:      PhaseActive,
					}
					if cost, ok := op.Props["cost"].(float64); ok {
						n.Cost = cost
					} else if costInt, ok := op.Props["cost"].(int); ok {
						n.Cost = float64(costInt)
					}
					if isWaste, ok := op.Props["is_waste"].(bool); ok {
						n.IsWaste = isWaste
					}
					if reason, ok := op.Props["waste_reason"].(string); ok {
						n.WasteReason = reason
					} else if reason, ok := op.Props["risk_reason"].(string); ok {
						n.WasteReason = reason
					}
					if score, ok := op.Props["risk_score"].(int); ok {
						n.RiskScore = score
					}
					pendingNodes = append(pendingNodes, n)
				}

			} else if op.Kind == "Edge" {
				flushNodes()

				// Helper to resolve or create node
				resolve := func(id crn.CRN) int64 {
					if idx, ok := g.Store.GetNodeID(id); ok {
						return idx
					}
					// Auto-vivify missing node (Stub)
					n := &Node{
						CRN:        id,
						ResourceID: intern.Get(id.String()),
						Type:       intern.Get("Unknown"),
						Properties: map[string]interface{}{"Synthesized": true},
						Phase:      PhaseActive,
					}
					g.Store.BatchWrite([]*Node{n}, nil)

					// Retrieve ID again
					if idx, ok := g.Store.GetNodeID(id); ok {
						return idx
					}
					return -1 // Should not happen
				}

				srcIdx := resolve(op.SourceID)
				dstIdx := resolve(op.TargetID)

				if srcIdx != -1 && dstIdx != -1 {
					edgeOps = append(edgeOps, EdgeOp{
						SourceIndex: srcIdx,
						Edge: Edge{
							SourceID: srcIdx, // Populate SourceID
							TargetID: dstIdx,
							Type:     op.EdgeType,
							Weight:   op.Weight,
						},
					})
				} else {
					// Log critical failure
					fmt.Printf("Critical: Failed to auto-vivify nodes for edge %s -> %s\n", op.SourceID, op.TargetID)
				}
			} else if op.Kind == "Sync" {
				flushNodes()
				if len(edgeOps) > 0 {
					g.Store.BatchWrite(nil, edgeOps)
					edgeOps = edgeOps[:0]
				}
				if op.SyncDone != nil {
					close(op.SyncDone)
				}
			}
		}

		flushNodes()
		if len(edgeOps) > 0 {
			g.Store.BatchWrite(nil, edgeOps)
		}

		buffer = buffer[:0]
	}

	for {
		select {
		case <-g.quitChan:
			// Drain remaining ops
			for {
				select {
				case op := <-g.opChan:
					buffer = append(buffer, op)
				default:
					// Channel empty
					goto CLOSED
				}
			}
		CLOSED:
			flush()
			return
		case <-ticker.C:
			flush()
		case op := <-g.opChan:
			buffer = append(buffer, op)
			if len(buffer) >= batchSize {
				flush()
			}
		}
	}
}

func (g *Graph) AddError(scope string, err error) {
	// Lock required.
	g.Mu.Lock()
	defer g.Mu.Unlock()

	g.Metadata.FailedScopes = append(g.Metadata.FailedScopes, ScopeError{
		Scope: scope,
		Error: err.Error(),
	})
}

func (g *Graph) AddNode(id crn.CRN, props map[string]interface{}) error {
	return g.AddTypedNode(id, props, nil)
}

func (g *Graph) AddTypedNode(id crn.CRN, props map[string]interface{}, typedData interface{}) error {
	if err := id.Validate(); err != nil {
		return err
	}
	g.Mu.RLock()
	if g.closed {
		g.Mu.RUnlock()
		return ErrGraphClosed
	}
	g.Mu.RUnlock()

	// Describe Traited Resource Interface
	type Traited interface {
		GetTraits() []string
	}

	// Extract Traits from TypedData or Props
	var traits []string
	if t, ok := typedData.(Traited); ok {
		traits = t.GetTraits()
	} else if tSlice, ok := props["Traits"].([]string); ok {
		traits = tSlice
	}

	// Queue operation; safe for concurrent use.
	g.opChan <- GraphOp{
		Kind:      "Node",
		ID:        id,
		Type:      id.Type, // Use CRN Type
		Props:     props,
		TypedData: typedData,
		Traits:    traits,
	}
	return nil
}

func (g *Graph) AddEdge(sourceID, targetID crn.CRN) error {
	return g.AddTypedEdge(sourceID, targetID, EdgeTypeUnknown, 1)
}

func (g *Graph) AddTypedEdge(sourceID, targetID crn.CRN, edgeType EdgeType, weight int) error {
	if err := sourceID.Validate(); err != nil {
		return err
	}
	if err := targetID.Validate(); err != nil {
		return err
	}
	g.Mu.RLock()
	if g.closed {
		g.Mu.RUnlock()
		return ErrGraphClosed
	}
	g.Mu.RUnlock()

	// Queue operation; safe for concurrent use.
	g.opChan <- GraphOp{
		Kind:     "Edge",
		SourceID: sourceID,
		TargetID: targetID,
		EdgeType: edgeType,
		Weight:   weight,
	}
	return nil
}

// GetNodes returns all nodes via channel.
func (g *Graph) GetNodes() <-chan *Node {
	// g.Store.GetAllNodes() manages its own concurrency
	return g.Store.GetAllNodes()
}

// GetID delegates to Store.
func (g *Graph) GetID(id crn.CRN) (int64, bool) {
	// Get ID by CRN string.
	// Store.GetNodeID now accepts crn.CRN
	return g.Store.GetNodeID(id)
}

// GetNode delegates.
func (g *Graph) GetNode(id crn.CRN) *Node {
	return g.Store.GetNodeByCRN(id)
}

// GetNodeByID delegates.
func (g *Graph) GetNodeByID(idx int64) *Node {
	return g.Store.GetNode(idx)
}

func (g *Graph) GetEdges(nodeIdx int64) []Edge {
	return g.Store.GetEdges(nodeIdx)
}

func (g *Graph) GetReverseEdges(nodeIdx int64) []Edge {
	return g.Store.GetReverseEdges(nodeIdx)
}

// GetConnectedComponent uses BFS.
// TODO: Replace with Gonum logic if applicable, currently manual BFS over GraphStore.
func (g *Graph) GetConnectedComponent(startID crn.CRN) []*Node {
	// Use store edges.
	startNode := g.Store.GetNodeByCRN(startID)
	if startNode == nil {
		return nil
	}

	startIdx := startNode.GraphID
	visited := make(map[int64]bool)
	queue := []int64{startIdx}
	var component []*Node

	for len(queue) > 0 {
		currentIdx := queue[0]
		queue = queue[1:]

		if visited[currentIdx] {
			continue
		}
		visited[currentIdx] = true

		node := g.Store.GetNode(currentIdx)
		if node != nil {
			component = append(component, node)
		}

		// Forward
		for _, edge := range g.Store.GetEdges(currentIdx) {
			if !visited[edge.TargetID] {
				queue = append(queue, edge.TargetID)
			}
		}

		// Reverse
		for _, edge := range g.Store.GetReverseEdges(currentIdx) {
			if !visited[edge.TargetID] {
				queue = append(queue, edge.TargetID)
			}
		}
	}
	return component
}

// AreConnected checks connectivity via gonum/topo.
func (g *Graph) AreConnected(id1, id2 crn.CRN) bool {
	// Note: topo.PathExistsIn expects *simple.DirectedGraph or similar.
	// We need access to the underlying graph, or use traverse.
	// Since UniversalGraph hides the backend, we might need to cast.

	// For now, let's assume we can get nodes and check.
	// If UniversalGraph implements graph.Directed, we can use topo.PathExistsIn?
	// topo.PathExistsIn takes (graph.Directed, x, y graph.Node)

	// Let's rely on UniversalGraph being a graph.Directed.

	n1 := g.Store.GetNodeByCRN(id1)
	n2 := g.Store.GetNodeByCRN(id2)

	if n1 == nil || n2 == nil {
		return false
	}

	// We need to cast Store to graph.Directed if possible, or assume UniversalGraph
	if _, ok := g.Store.(interface {
		HasEdgeBetween(xid, yid int64) bool
	}); ok {
		// This is only direct connection.
		// For distinct connection check, we need path finding.
		// Since we don't have direct access to backend here easily without casting:
		if ugT, okT := g.Store.(*UniversalGraph); okT {
			return topo.PathExistsIn(ugT, n1, n2)
		}
	}

	return false
}

// SeverEdgeTemporally is used by s.a.u to temporarily sever a node's edges
// while preserving the full audit history.
func (g *Graph) SeverEdgeTemporally(sourceID, targetID crn.CRN) error {
	g.Mu.Lock()
	defer g.Mu.Unlock()

	srcIdx, ok1 := g.Store.GetNodeID(sourceID)
	dstIdx, ok2 := g.Store.GetNodeID(targetID)

	if !ok1 || !ok2 {
		return fmt.Errorf("node not found")
	}

	// Instead of deleting the edge, we fetch it and set ValidTo = time.Now()
	// We then convert its EdgeType to "Severed_By_SAU" if we want to change type,
	// or just mark metadata.
	g.Store.UpdateEdge(srcIdx, dstIdx, func(e *Edge) {
		e.ValidTo = time.Now().Unix()
		if e.Metadata == nil {
			e.Metadata = make(map[string]interface{})
		}
		e.Metadata["sau_action"] = "isolate"
	})

	return nil
}

func (g *Graph) MarkWaste(id crn.CRN, score int) {
	// Mutex required for thread-safe store updates during concurrent heuristic analysis.
	g.Mu.Lock()
	defer g.Mu.Unlock()

	idx, ok := g.Store.GetNodeID(id)
	if !ok {
		return
	}

	g.Store.UpdateNode(idx, func(node *Node) {
		// Check for ignore tags.
		if tags, ok := node.Properties["Tags"].(map[string]string); ok {
			if val, ok := tags["cloudslash:ignore"]; ok {
				val = strings.ToLower(strings.TrimSpace(val))

				if val == "true" {
					return
				}

				if strings.HasPrefix(val, "cost<") {
					limitStr := strings.TrimPrefix(val, "cost<")
					if limit, err := strconv.ParseFloat(limitStr, 64); err == nil {
						if node.Cost < limit {
							return
						}
					}
				}

				if strings.HasPrefix(val, "justified:") {
					node.Phase = PhaseQuarantined
					node.Justified = true
					node.Justification = strings.TrimPrefix(val, "justified:")
					node.RiskScore = score
					return
				}

				if ignoreUntil, err := time.Parse("2006-01-02", val); err == nil {
					if time.Now().Before(ignoreUntil) {
						return
					}
				}
			}
		}
		node.Phase = PhaseQuarantined
		node.IsWaste = true
		node.RiskScore = score
	})
}

func (g *Graph) GetDownstream(id crn.CRN) []crn.CRN {
	idx, ok := g.Store.GetNodeID(id)
	if !ok {
		return nil
	}

	var downstream []crn.CRN
	// fmt.Printf("DEBUG: GetDownstream(%s) idx=%d edges=%d\n", id, idx, len(g.Store.GetEdges(idx)))
	for _, e := range g.Store.GetEdges(idx) {
		if node := g.Store.GetNode(e.TargetID); node != nil {
			// fmt.Printf("DEBUG:   -> %s\n", node.CRN)
			downstream = append(downstream, node.CRN)
		}
	}
	return downstream
}

func (g *Graph) GetUpstream(id crn.CRN) []crn.CRN {
	idx, ok := g.Store.GetNodeID(id)
	if !ok {
		return nil
	}

	var upstream []crn.CRN
	for _, e := range g.Store.GetReverseEdges(idx) {
		if node := g.Store.GetNode(e.SourceID); node != nil { // Use SourceID
			upstream = append(upstream, node.CRN)
		}
	}
	return upstream
}

func (g *Graph) DumpStats() string {
	// Basic stats.
	count := g.Store.NodeCount()
	return fmt.Sprintf("Nodes: %d | Storage: Gonum/UniversalGraph", count)
}

// TopologicalSort performs a topological sort on the graph using gonum/topo.
// It returns a list of nodes in topological order (Dependency -> Dependent if edges represent dependency).
// Note: If edges vary in meaning, ensure you interpret the order correctly.
// The `nodes` argument is currently ignored as gonum sorts the entire graph component.
// TODO: If partial sort is needed, extract subgraph.
func (g *Graph) TopologicalSort(nodes []*Node) ([]*Node, error) {
	// Need access to UniversalGraph to treat it as graph.Directed
	// UniversalGraph implements graph.Directed.

	ug, ok := g.Store.(*UniversalGraph)
	if !ok {
		return nil, fmt.Errorf("underlying store is not a gonum graph")
	}

	sorted, err := topo.Sort(ug)
	if err != nil {
		return nil, err
	}

	// Convert back to []*Node
	res := make([]*Node, len(sorted))
	for i, n := range sorted {
		if node, ok := n.(*Node); ok {
			res[i] = node
		} else {
			// Should not happen
			return nil, fmt.Errorf("graph contained non-Node type")
		}
	}
	return res, nil
}
