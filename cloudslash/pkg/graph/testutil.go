// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package graph

import (
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
)

// MustCRN builds a deterministic CRN for test scenarios.
// Panics on invalid input so tests fail fast with a clear stack trace.
func MustCRN(provider, region, service, rtype, id string) crn.CRN {
	return crn.New(provider, region, service, rtype, "test", id)
}

// NewTestGraph constructs an empty graph and registers cleanup with the test harness.
func NewTestGraph(t testing.TB) *Graph {
	t.Helper()
	g := NewGraph()
	t.Cleanup(func() { g.CloseAndWait() })
	return g
}

// AddTestNode inserts a node with cost and waste flags into a test graph.
func AddTestNode(g *Graph, c crn.CRN, cost float64, isWaste bool, props map[string]interface{}) {
	if props == nil {
		props = map[string]interface{}{}
	}
	_ = g.AddNode(c, props)
	g.Sync()
	if n := g.GetNode(c); n != nil {
		n.Cost = cost
		n.IsWaste = isWaste
	}
}
