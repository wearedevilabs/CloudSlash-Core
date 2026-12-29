// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package graph

import (
	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
)

// ImpactReport details removal impact.
type ImpactReport struct {
	TargetNode      *Node
	DirectImpact    []*Node // Nodes directly depending on this
	CascadingImpact []*Node // Nodes reachable through this node.
	TotalRiskScore  int
}

// AnalyzeImpact quantifies breakage risk.
func (g *Graph) AnalyzeImpact(nodeID crn.CRN) *ImpactReport {
	g.Mu.RLock()
	defer g.Mu.RUnlock()

	// Lookup node index.
	targetIdx, ok := g.Store.GetNodeID(crn.CRN(nodeID))
	if !ok {
		return nil
	}
	targetNode := g.Store.GetNode(targetIdx)

	report := &ImpactReport{
		TargetNode: targetNode,
	}

	// Identify direct dependencies.
	directEdges := g.Store.GetEdges(targetIdx) // Targets
	for _, edge := range directEdges {
		node := g.Store.GetNode(edge.TargetID)
		if node != nil {
			report.DirectImpact = append(report.DirectImpact, node)
			report.TotalRiskScore += node.RiskScore
		}
	}

	// Calculate cascading impact via BFS.
	visited := make(map[int64]bool)
	queue := []int64{}

	// Initialize queue.
	for _, child := range report.DirectImpact {
		visited[child.GraphID] = true
		queue = append(queue, child.GraphID)
	}

	// Mark processed.
	visited[targetIdx] = true

	for len(queue) > 0 {
		currentIdx := queue[0]
		queue = queue[1:]

		// Add to cascading.

		children := g.Store.GetEdges(currentIdx)
		for _, childEdge := range children {
			if !visited[childEdge.TargetID] {
				visited[childEdge.TargetID] = true
				queue = append(queue, childEdge.TargetID)

				node := g.Store.GetNode(childEdge.TargetID)
				if node != nil {
					report.CascadingImpact = append(report.CascadingImpact, node)
				}
			}
		}
	}

	return report
}

// TwoHopIndex stores 2-Hop Reachability labels (L_out and L_in) over sorted node IDs,
// enabling fast transitive dependency and blast-radius queries via sorted slice intersection.
type TwoHopIndex struct {
	OutLabels map[int64][]int64
	InLabels  map[int64][]int64
	graph     *Graph
}

// BuildTwoHopIndex constructs a 2-Hop reachability index over the current graph.
func (g *Graph) BuildTwoHopIndex() *TwoHopIndex {
	g.Mu.RLock()
	defer g.Mu.RUnlock()

	idx := &TwoHopIndex{
		OutLabels: make(map[int64][]int64),
		InLabels:  make(map[int64][]int64),
		graph:     g,
	}

	for n := range g.Store.GetAllNodes() {
		if n == nil {
			continue
		}
		u := n.GraphID
		// Forward BFS from u to populate OutLabels[u] and InLabels[v]
		visited := map[int64]bool{u: true}
		queue := []int64{u}
		for len(queue) > 0 {
			curr := queue[0]
			queue = queue[1:]
			idx.OutLabels[u] = insertSortedUnique(idx.OutLabels[u], curr)
			idx.InLabels[curr] = insertSortedUnique(idx.InLabels[curr], u)

			for _, edge := range g.Store.GetEdges(curr) {
				if !visited[edge.TargetID] {
					visited[edge.TargetID] = true
					queue = append(queue, edge.TargetID)
				}
			}
		}
	}
	return idx
}

// CanReach returns true if targetCRN is transitively reachable from sourceCRN
// using 2-Hop sorted label intersection.
func (idx *TwoHopIndex) CanReach(sourceCRN, targetCRN crn.CRN) bool {
	u, okU := idx.graph.Store.GetNodeID(sourceCRN)
	v, okV := idx.graph.Store.GetNodeID(targetCRN)
	if !okU || !okV {
		return false
	}
	outU := idx.OutLabels[u]
	inV := idx.InLabels[v]
	i, j := 0, 0
	for i < len(outU) && j < len(inV) {
		if outU[i] == inV[j] {
			return true
		}
		if outU[i] < inV[j] {
			i++
		} else {
			j++
		}
	}
	return false
}

func insertSortedUnique(slice []int64, val int64) []int64 {
	i := 0
	for i < len(slice) && slice[i] < val {
		i++
	}
	if i < len(slice) && slice[i] == val {
		return slice
	}
	slice = append(slice, 0)
	copy(slice[i+1:], slice[i:])
	slice[i] = val
	return slice
}
