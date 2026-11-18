// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package graph

import (
	"gonum.org/v1/gonum/graph"
)

// WeightedEdge acts as a directed, weighted edge for Gonum.
type WeightedEdge struct {
	F, T graph.Node
	W    float64

	// Original Edge data
	Type     EdgeType
	Metadata map[string]interface{}

	// Temporal Fields
	ValidFrom int64
	ValidTo   int64
}

// From returns the from-node of the edge.
func (e WeightedEdge) From() graph.Node { return e.F }

// To returns the to-node of the edge.
func (e WeightedEdge) To() graph.Node { return e.T }

// ReversedEdge returns a new Edge with the end points reversed.
func (e WeightedEdge) ReversedEdge() graph.Edge {
	return WeightedEdge{F: e.T, T: e.F, W: e.W, Type: e.Type, Metadata: e.Metadata}
}

// Weight returns the weight of the edge.
func (e WeightedEdge) Weight() float64 { return e.W }
