// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package temporal

import (
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// TemporalStore defines the interface for an event-sourced graph storage.
// It allows saving nodes and edges with validity windows and retrieving
// a graph snapshot at any point in time.
type TemporalStore interface {
	// SaveNode persists a node with its validity window.
	SaveNode(n *graph.Node) error

	// SaveEdge persists an edge with its validity window.
	SaveEdge(e *graph.WeightedEdge) error

	// Snapshot returns a reconstructed UniversalGraph representing
	// the state of the infrastructure at the given time 't'.
	Snapshot(t time.Time) (*graph.UniversalGraph, error)

	// Close closes the underlying storage connection.
	Close() error
}
