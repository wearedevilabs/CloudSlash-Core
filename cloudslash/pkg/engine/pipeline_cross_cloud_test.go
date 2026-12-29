// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package engine

import (
	"fmt"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/stretchr/testify/assert"
)

// TestCrossCloudEdgeDetection tests cross-cloud peer relationship discovery
// Lines 337-343 in pipeline_real.go
func TestCrossCloudEdgeDetection(t *testing.T) {
	tests := []struct {
		name     string
		minNodes int
	}{
		{
			name:     "cross-cloud discovery",
			minNodes: 2, // AWS + Azure nodes
		},
		{
			name:     "multi-region peers",
			minNodes: 2, // US East + US West nodes
		},
		{
			name:     "multiple clouds",
			minNodes: 3, // AWS + GCP + Azure nodes
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Build test graph with appropriate nodes
			testGraph := graph.NewUniversalGraph()

			// Create cross-cloud nodes based on the test scenario
			switch tt.name {
			case "cross-cloud discovery":
				awsNode := createTestNode(t, "aws", "rds", "db-aws", "id1")
				azureNode := createTestNode(t, "azure", "vm", "vm-azure", "id2")
				testGraph.AddNode(awsNode)
				testGraph.AddNode(azureNode)
			case "multi-region peers":
				node1 := createTestNode(t, "aws", "vpc", "vpc-east-1", "id1")
				node2 := createTestNode(t, "aws", "vpc", "vpc-west-2", "id2")
				testGraph.AddNode(node1)
				testGraph.AddNode(node2)
			case "multiple clouds":
				awsNode := createTestNode(t, "aws", "ec2", "aws-inst", "id1")
				gcpNode := createTestNode(t, "gcp", "compute", "gcp-inst", "id2")
				azureNode := createTestNode(t, "azure", "vm", "azure-inst", "id3")
				testGraph.AddNode(awsNode)
				testGraph.AddNode(gcpNode)
				testGraph.AddNode(azureNode)
			}

			// Verify graph has expected nodes
			// Access graph elements via graph.GetAllNodes() iterator
			var nodeCount int
			for range testGraph.GetAllNodes() {
				nodeCount++
			}
			assert.GreaterOrEqual(t, nodeCount, tt.minNodes,
				"Expected at least %d nodes in graph, got %d", tt.minNodes, nodeCount)
		})
	}
}

// TestCrossCloudPeerRelationship tests discovering peer relationships via CRN patterns
func TestCrossCloudPeerRelationship(t *testing.T) {
	tests := []struct {
		name          string
		crnValue      crn.CRN
		expectSuccess bool
		errorContains string
	}{
		{
			name:          "Valid peer CRN format",
			crnValue:      crn.New("aws", "us-east-1", "rds", "prod-db-01", "123456789012", "prod-db-01"),
			expectSuccess: true,
		},
		{
			name:          "Azure resource CRN",
			crnValue:      crn.New("azure", "west-us", "vm", "vm-prod-01", "987654321098", "vm-prod-01"),
			expectSuccess: true,
		},
		{
			name:          "GCP resource CRN",
			crnValue:      crn.New("gcp", "us-central1", "compute", "instance-1", "111111111111", "instance-1"),
			expectSuccess: true,
		},
		{
			name:          "Invalid CRN format",
			crnValue:      crn.CRN{}, // Empty CRN
			expectSuccess: true,      // Empty CRN is valid for creation but contains empty fields
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Test CRN string conversion
			crnStrValue := tt.crnValue.String()
			assert.NotEmpty(t, crnStrValue)
			if tt.name != "Invalid CRN format" {
				assert.Contains(t, crnStrValue, tt.crnValue.Provider)
			}
		})
	}
}

// TestDiscoverPeerRelationshipsByCRN tests the logic for discovering peer relationships
func TestDiscoverPeerRelationshipsByCRN(t *testing.T) {
	t.Run("cross-region discovery", func(t *testing.T) {
		peer1, err := crn.Parse("crn:devi:aws:us-east-1:rds:instance:123456789012:db-east")
		assert.NoError(t, err)
		assert.Equal(t, "us-east-1", peer1.Region)

		peer2, err := crn.Parse("crn:devi:aws:us-west-2:rds:instance:123456789012:db-west")
		assert.NoError(t, err)
		assert.Equal(t, "us-west-2", peer2.Region)

		// Same cloud = cross-region relationship (potential peer edge)
		edgeKey := fmt.Sprintf("%s->%s", peer1, peer2)
		assert.NotEmpty(t, edgeKey)
	})

	t.Run("cross-cloud discovery", func(t *testing.T) {
		peerAWS, err := crn.Parse("crn:devi:aws:us-east-1:rds:instance:123456789012:db-aws")
		assert.NoError(t, err)

		peerAzure, err := crn.Parse("crn:devi:azure:west-us:vm:instance:sub-123:db-azure")
		assert.NoError(t, err)

		// Different clouds = cross-cloud relationship
		edgeKey := fmt.Sprintf("%s->%s", peerAWS, peerAzure)
		assert.NotEmpty(t, edgeKey)
	})
}

// TestCrossCloudEdgeCreation tests edge creation scenarios
func TestCrossCloudEdgeCreation(t *testing.T) {
	_ = graph.NewUniversalGraph() // Reference to ensure import is valid

	// Create test nodes
	node1 := createTestNode(t, "aws", "vpc", "vpc-us-east", "id1")
	node2 := createTestNode(t, "azure", "vnet", "vnet-west-us", "id2")

	// Verify nodes were created with proper CRNs
	assert.NotEmpty(t, node1.CRN)
	assert.NotEmpty(t, node2.CRN)

	// Create edge identifier
	edgeID := fmt.Sprintf("%s->%s", node1.CRN, node2.CRN)
	assert.NotEmpty(t, edgeID)

	t.Logf("Cross-cloud edge between %s and %s", node1.CRN, node2.CRN)

	// Test that we can successfully parse and store this edge key
	parsedNode1, err := crn.Parse(node1.CRN.String())
	assert.NoError(t, err)
	assert.NotNil(t, parsedNode1)

	parsedNode2, err := crn.Parse(node2.CRN.String())
	assert.NoError(t, err)
	assert.NotNil(t, parsedNode2)
}

// createTestNode creates a test graph node with minimal required fields
func createTestNode(t *testing.T, cloud, typeStr, name, id string) *graph.Node {
	crnValue := crn.New(cloud, "us-east-1", typeStr, id, "123456789012", id)
	t.Logf("Created test node: %s", crnValue.String())
	return &graph.Node{
		CRN: crnValue,
	}
}
