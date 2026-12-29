// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package resolver

import (
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	_ "github.com/DrSkyle/cloudslash/v2/pkg/sys/intern" // Mock or use real
)

// Mock intern if needed, or just use strings if UniversalGraph supports it.
// UniversalGraph uses intern internally for AddNode?
// No, AddNode takes graph.Node which has properties. UniversalGraph.AddNode calculates ID?
// UniversalGraph checks crnMap using Node.CRN.
// So we just need valid CRNs.

func TestResolveBoundary_Network(t *testing.T) {
	g := graph.NewUniversalGraph()

	// 1. Create Destination Node (Subnet) with CIDR
	// Format: crn:devi:<provider>:<region>:<service>:<type>:<account>:<id>
	subnetCRN, err := crn.Parse("crn:devi:aws:us-east-1:ec2:subnet:123456789012:subnet-1")
	if err != nil {
		t.Fatalf("Invalid CRN: %v", err)
	}

	subnetNode := &graph.Node{
		CRN:  subnetCRN,
		Type: 1, // Mock
		Properties: map[string]interface{}{
			"cidr": "10.0.1.0/24",
		},
	}
	g.AddNode(subnetNode)

	// 2. Create Source Node (Route) targeting IP in Subnet
	routeCRN, err := crn.Parse("crn:devi:aws:us-east-1:ec2:route-table:123456789012:rtb-1")
	if err != nil {
		t.Fatalf("Invalid CRN: %v", err)
	}

	routeNode := &graph.Node{
		CRN:  routeCRN,
		Type: 2,
		Properties: map[string]interface{}{
			"target_ip": "10.0.1.50",
		},
	}
	g.AddNode(routeNode)

	// 3. Resolve
	ResolveBoundary(g, routeNode)

	// 4. Verify Edge
	// Edge should be route -> subnet
	edges := g.GetEdges(routeNode.GraphID)
	if len(edges) != 1 {
		t.Fatalf("Expected 1 edge, got %d", len(edges))
	}

	edge := edges[0]
	if edge.TargetID != subnetNode.GraphID {
		t.Errorf("Edge target = %d, want %d", edge.TargetID, subnetNode.GraphID)
	}
	if edge.Type != graph.EdgeTypeFlowsTo {
		t.Errorf("Edge type = %s, want %s", edge.Type, graph.EdgeTypeFlowsTo)
	}
}

func TestResolveBoundary_Identity(t *testing.T) {
	g := graph.NewUniversalGraph()

	// 1. Create Target Node (GCP Service Account)
	saCRN, err := crn.Parse("crn:devi:gcp:global:iam:service-account:project-id:my-sa")
	if err != nil {
		t.Fatalf("Invalid CRN: %v", err)
	}

	saNode := &graph.Node{
		CRN:  saCRN,
		Type: 3,
		Properties: map[string]interface{}{
			"oidc_issuer":  "https://token.actions.githubusercontent.com",
			"oidc_subject": "repo:org/repo:ref:refs/heads/main",
		},
	}
	g.AddNode(saNode)

	// 2. Create Source Node (AWS Role) trusting that issuer/subject
	roleCRN, err := crn.Parse("crn:devi:aws:us-east-1:iam:role:123456789012:my-role")
	if err != nil {
		t.Fatalf("Invalid CRN: %v", err)
	}

	roleNode := &graph.Node{
		CRN:  roleCRN,
		Type: 4,
		Properties: map[string]interface{}{
			"trusted_issuer":  "https://token.actions.githubusercontent.com",
			"trusted_subject": "repo:org/repo:ref:refs/heads/main",
		},
	}
	g.AddNode(roleNode)

	// 3. Resolve
	ResolveBoundary(g, roleNode)

	// 4. Verify Edge
	// Edge should be Role -> SA (Grants)
	edges := g.GetEdges(roleNode.GraphID)
	if len(edges) != 1 {
		t.Fatalf("Expected 1 edge, got %d", len(edges))
	}

	edge := edges[0]
	if edge.TargetID != saNode.GraphID {
		t.Errorf("Edge target = %d, want %d", edge.TargetID, saNode.GraphID)
	}
	if edge.Type != graph.EdgeTypeGrants {
		t.Errorf("Edge type = %s, want %s", edge.Type, graph.EdgeTypeGrants)
	}
}
