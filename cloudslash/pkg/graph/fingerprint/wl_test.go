// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package fingerprint

import (
	"testing"
	// "sort" removed
	// "fmt" removed

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/DrSkyle/cloudslash/v2/pkg/sys/intern"
)

// Helper to create a simple in-memory graph
func createTestGraph() *graph.Graph {
	return graph.NewGraph()
}

func addNode(g *graph.Graph, idStr string, typeStr string, props map[string]interface{}) {
	c, _ := crn.Parse(idStr)
	node := &graph.Node{
		CRN:        c,
		ResourceID: intern.Get(c.ID),
		Type:       intern.Get(typeStr),
		Properties: props,
		Phase:      graph.PhaseActive,
	}
	g.Store.AddNode(node) // Use Store directly for injection
}

func addEdge(g *graph.Graph, srcStr, dstStr string, edgeType string) {
	s, _ := crn.Parse(srcStr)
	d, _ := crn.Parse(dstStr)

	// Use public API on Graph
	g.AddTypedEdge(s, d, graph.EdgeType(edgeType), 1)
}

func TestWLHasher_Determinism(t *testing.T) {
	// Scenario: Two identical graphs must have identical hashes.

	buildGraph := func() *graph.Graph {
		g := createTestGraph()
		addNode(g, "crn:devi:aws:us-east-1:ec2:instance:123:i-abc", "aws_instance", map[string]interface{}{"InstanceType": "t3.micro"})
		addNode(g, "crn:devi:aws:us-east-1:ec2:sg:123:sg-1", "aws_security_group", nil)
		addEdge(g, "crn:devi:aws:us-east-1:ec2:instance:123:i-abc", "crn:devi:aws:us-east-1:ec2:sg:123:sg-1", "AttachedTo")
		g.Sync() // Ensure edges are processed from channel
		return g
	}

	g1 := buildGraph()
	g2 := buildGraph()

	h1 := NewWLHasher(g1.Store, 2)
	sig1, err1 := h1.Compute()

	h2 := NewWLHasher(g2.Store, 2)
	sig2, err2 := h2.Compute()

	if err1 != nil || err2 != nil {
		t.Fatalf("Compute failed: %v %v", err1, err2)
	}

	if sig1 != sig2 {
		t.Errorf("Determinism failed! H(G1) != H(G2)\n%s\nvs\n%s", sig1, sig2)
	}
}

func TestWLHasher_Sensitivity(t *testing.T) {
	// Scenario: Change one property -> Hash must change.

	g1 := createTestGraph()
	addNode(g1, "crn:devi:aws:global:s3:bucket:123:bucket-a", "aws_s3_bucket", map[string]interface{}{"Versioning": "Enabled"})

	g2 := createTestGraph()
	addNode(g2, "crn:devi:aws:global:s3:bucket:123:bucket-a", "aws_s3_bucket", map[string]interface{}{"Versioning": "Suspended"})

	sig1, _ := NewWLHasher(g1.Store, 1).Compute()
	sig2, _ := NewWLHasher(g2.Store, 1).Compute()

	if sig1 == sig2 {
		t.Errorf("Sensitivity failed! Property change did not alter hash.")
	}
}

func TestWLHasher_TopologySensitivity(t *testing.T) {
	// Scenario: Change topology (Edge Type) -> Hash must change.

	build := func(etype string) *graph.Graph {
		g := createTestGraph()
		addNode(g, "crn:devi:aws:us-east-1:ebs:volume:123:d1", "disk", nil)
		addNode(g, "crn:devi:aws:us-east-1:ec2:instance:123:vm1", "vm", nil)
		addEdge(g, "crn:devi:aws:us-east-1:ebs:volume:123:d1", "crn:devi:aws:us-east-1:ec2:instance:123:vm1", etype)
		g.Sync()
		return g
	}

	sig1, _ := NewWLHasher(build("AttachedTo").Store, 2).Compute()
	sig2, _ := NewWLHasher(build("DetachedFrom").Store, 2).Compute() // Different edge type

	if sig1 == sig2 {
		t.Errorf("Topology Sensitivity failed! Edge type change ignored.")
	}
}

func TestWLHasher_SubgraphBlastRadius(t *testing.T) {
	// Scenario:
	// A -> B -> C
	// D -> E
	// ComputeSubgraph(A) should include hash influence from B and C (dep depth),
	// but D and E should be irrelevant.

	g := createTestGraph()
	addNode(g, "crn:test:reg:svc:type:acc:A", "A", nil)
	addNode(g, "crn:test:reg:svc:type:acc:B", "B", nil)
	addNode(g, "crn:test:reg:svc:type:acc:C", "C", nil)
	addNode(g, "crn:test:reg:svc:type:acc:D", "D", nil) // Disconnected component

	addEdge(g, "crn:test:reg:svc:type:acc:A", "crn:test:reg:svc:type:acc:B", "FlowsTo")
	addEdge(g, "crn:test:reg:svc:type:acc:B", "crn:test:reg:svc:type:acc:C", "FlowsTo")
	g.Sync()

	h := NewWLHasher(g.Store, 2) // Depth 2 should reach C from A

	// Hash A
	rootA, _ := crn.Parse("crn:test:reg:svc:type:acc:A")
	sigA, err := h.ComputeSubgraph(rootA)
	if err != nil {
		t.Fatalf("ComputeSubgraph failed: %v", err)
	}

	// Check stability: Add noise node E connected to D (irrelevant part of universe)
	// The subgraph hash of A should remain identical because D,E are not in A's blast radius.
	addNode(g, "crn:test:reg:svc:type:acc:E", "E", nil)
	addEdge(g, "crn:test:reg:svc:type:acc:D", "crn:test:reg:svc:type:acc:E", "Refers")
	g.Sync()

	sigA_AfterNoise, _ := h.ComputeSubgraph(rootA)

	if sigA != sigA_AfterNoise {
		t.Errorf("Blast Radius Isolation failed! Adding disconnected node altered subgraph hash.")
	}

	// Modify C (which IS in blast radius)
	// Access node C and change prop via UniversalGraph backend (locks needed ideally, but in test we are serial)
	cid, _ := g.Store.GetNodeID(mustParse("crn:test:reg:svc:type:acc:C"))
	g.Store.UpdateNode(cid, func(n *graph.Node) {
		if n.Properties == nil {
			n.Properties = make(map[string]interface{})
		}
		n.Properties["Tainted"] = true
	})

	sigA_AfterTaint, _ := h.ComputeSubgraph(rootA)
	if sigA == sigA_AfterTaint {
		t.Errorf("Blast Radius Verification failed! Modifying dependency C did not alter A's subgraph hash.")
	}
}

func mustParse(s string) crn.CRN {
	c, _ := crn.Parse(s)
	return c
}
