// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package engine

import (
	"log/slog"
	"os"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

func TestCrossCloudEdgeDetector_DetectCrossCloudEdges(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	tests := []struct {
		name          string
		setupNodes    func() *graph.Graph
		expectedEdges int
		expectError   bool
	}{
		{
			name: "single peer edge created",
			setupNodes: func() *graph.Graph {
				g := graph.NewGraph()

				// Source node with peer tag
				sourceCRN, _ := crn.Parse("crn:devi:aws:us-east-1:ec2:instance:123456789:i-123456")
				sourceNode := &graph.Node{
					CRN: sourceCRN,
					Properties: map[string]interface{}{
						"cloudslash:peer": "crn:devi:azure:westeurope:compute:vm:987654321:my-vm",
					},
				}

				// Peer node
				peerCRN, _ := crn.Parse("crn:devi:azure:westeurope:compute:vm:987654321:my-vm")
				peerNode := &graph.Node{
					CRN:        peerCRN,
					Properties: map[string]interface{}{},
				}

				g.Mu.Lock()
				g.Store.AddNode(sourceNode)
				g.Store.AddNode(peerNode)
				g.Mu.Unlock()

				return g
			},
			expectedEdges: 1,
			expectError:   false,
		},
		{
			name: "peer tag in nested Tags structure",
			setupNodes: func() *graph.Graph {
				g := graph.NewGraph()

				// Source node with peer tag in Tags
				sourceCRN, _ := crn.Parse("crn:devi:aws:us-east-1:ec2:instance:123456789:i-123456")
				sourceNode := &graph.Node{
					CRN: sourceCRN,
					Properties: map[string]interface{}{
						"Tags": map[string]interface{}{
							"cloudslash:peer": "crn:devi:gcp:us-central1:compute:instance:my-project:my-instance",
						},
					},
				}

				// Peer node
				peerCRN, _ := crn.Parse("crn:devi:gcp:us-central1:compute:instance:my-project:my-instance")
				peerNode := &graph.Node{
					CRN:        peerCRN,
					Properties: map[string]interface{}{},
				}

				g.Mu.Lock()
				g.Store.AddNode(sourceNode)
				g.Store.AddNode(peerNode)
				g.Mu.Unlock()

				return g
			},
			expectedEdges: 1,
			expectError:   false,
		},
		{
			name: "peer resource not found",
			setupNodes: func() *graph.Graph {
				g := graph.NewGraph()

				// Source node with peer tag pointing to non-existent resource
				sourceCRN, _ := crn.Parse("crn:devi:aws:us-east-1:ec2:instance:123456789:i-123456")
				sourceNode := &graph.Node{
					CRN: sourceCRN,
					Properties: map[string]interface{}{
						"cloudslash:peer": "crn:devi:azure:westeurope:compute:vm:987654321:non-existent",
					},
				}

				g.Mu.Lock()
				g.Store.AddNode(sourceNode)
				g.Mu.Unlock()

				return g
			},
			expectedEdges: 0,
			expectError:   false,
		},
		{
			name: "invalid peer CRN",
			setupNodes: func() *graph.Graph {
				g := graph.NewGraph()

				// Source node with invalid peer CRN
				sourceCRN, _ := crn.Parse("crn:devi:aws:us-east-1:ec2:instance:123456789:i-123456")
				sourceNode := &graph.Node{
					CRN: sourceCRN,
					Properties: map[string]interface{}{
						"cloudslash:peer": "invalid-crn-format",
					},
				}

				g.Mu.Lock()
				g.Store.AddNode(sourceNode)
				g.Mu.Unlock()

				return g
			},
			expectedEdges: 0,
			expectError:   false,
		},
		{
			name: "multiple peer edges",
			setupNodes: func() *graph.Graph {
				g := graph.NewGraph()

				// First source with peer
				sourceCRN1, _ := crn.Parse("crn:devi:aws:us-east-1:ec2:instance:123456789:i-1")
				sourceNode1 := &graph.Node{
					CRN: sourceCRN1,
					Properties: map[string]interface{}{
						"cloudslash:peer": "crn:devi:gcp:us-central1:compute:instance:project1:vm-1",
					},
				}

				// Second source with peer
				sourceCRN2, _ := crn.Parse("crn:devi:aws:us-west-2:ec2:instance:123456789:i-2")
				sourceNode2 := &graph.Node{
					CRN: sourceCRN2,
					Properties: map[string]interface{}{
						"cloudslash:peer": "crn:devi:azure:westeurope:compute:vm:987654321:vm-2",
					},
				}

				// Peer nodes
				peerCRN1, _ := crn.Parse("crn:devi:gcp:us-central1:compute:instance:project1:vm-1")
				peerNode1 := &graph.Node{CRN: peerCRN1, Properties: map[string]interface{}{}}

				peerCRN2, _ := crn.Parse("crn:devi:azure:westeurope:compute:vm:987654321:vm-2")
				peerNode2 := &graph.Node{CRN: peerCRN2, Properties: map[string]interface{}{}}

				g.Mu.Lock()
				g.Store.AddNode(sourceNode1)
				g.Store.AddNode(sourceNode2)
				g.Store.AddNode(peerNode1)
				g.Store.AddNode(peerNode2)
				g.Mu.Unlock()

				return g
			},
			expectedEdges: 2,
			expectError:   false,
		},
		{
			name: "node without peer tag",
			setupNodes: func() *graph.Graph {
				g := graph.NewGraph()

				// Node without peer tag
				sourceCRN, _ := crn.Parse("crn:devi:aws:us-east-1:ec2:instance:123456789:i-123456")
				sourceNode := &graph.Node{
					CRN:        sourceCRN,
					Properties: map[string]interface{}{},
				}

				g.Mu.Lock()
				g.Store.AddNode(sourceNode)
				g.Mu.Unlock()

				return g
			},
			expectedEdges: 0,
			expectError:   false,
		},
		{
			name: "node with nil properties",
			setupNodes: func() *graph.Graph {
				g := graph.NewGraph()

				// Node with nil properties
				sourceCRN, _ := crn.Parse("crn:devi:aws:us-east-1:ec2:instance:123456789:i-123456")
				sourceNode := &graph.Node{
					CRN:        sourceCRN,
					Properties: nil,
				}

				g.Mu.Lock()
				g.Store.AddNode(sourceNode)
				g.Mu.Unlock()

				return g
			},
			expectedEdges: 0,
			expectError:   false,
		},
		{
			name: "peer tag in Labels structure",
			setupNodes: func() *graph.Graph {
				g := graph.NewGraph()

				// Source node with peer tag in Labels
				sourceCRN, _ := crn.Parse("crn:devi:k8s:default:pod:pod:cluster1:my-pod")
				sourceNode := &graph.Node{
					CRN: sourceCRN,
					Properties: map[string]interface{}{
						"Labels": map[string]interface{}{
							"cloudslash:peer": "crn:devi:aws:us-east-1:rds:db:123456789:my-db",
						},
					},
				}

				// Peer node
				peerCRN, _ := crn.Parse("crn:devi:aws:us-east-1:rds:db:123456789:my-db")
				peerNode := &graph.Node{
					CRN:        peerCRN,
					Properties: map[string]interface{}{},
				}

				g.Mu.Lock()
				g.Store.AddNode(sourceNode)
				g.Store.AddNode(peerNode)
				g.Mu.Unlock()

				return g
			},
			expectedEdges: 1,
			expectError:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := tt.setupNodes()
			detector := NewCrossCloudEdgeDetector(logger)

			edgeCount, err := detector.DetectCrossCloudEdges(g)

			if tt.expectError && err == nil {
				t.Errorf("expected error but got none")
			}
			if !tt.expectError && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
			if edgeCount != tt.expectedEdges {
				t.Errorf("expected %d edges, got %d", tt.expectedEdges, edgeCount)
			}
		})
	}
}

func TestGetPeerTagValue(t *testing.T) {
	tests := []struct {
		name         string
		props        map[string]interface{}
		key          string
		expectedVal  string
		expectedBool bool
	}{
		{
			name: "direct property",
			props: map[string]interface{}{
				"cloudslash:peer": "crn:devi:aws:us-east-1:ec2:instance:123:i-123",
			},
			key:          "cloudslash:peer",
			expectedVal:  "crn:devi:aws:us-east-1:ec2:instance:123:i-123",
			expectedBool: true,
		},
		{
			name: "in Tags structure",
			props: map[string]interface{}{
				"Tags": map[string]interface{}{
					"cloudslash:peer": "crn:devi:azure:westeurope:vm:vm:456:my-vm",
				},
			},
			key:          "cloudslash:peer",
			expectedVal:  "crn:devi:azure:westeurope:vm:vm:456:my-vm",
			expectedBool: true,
		},
		{
			name: "in Labels structure",
			props: map[string]interface{}{
				"Labels": map[string]interface{}{
					"cloudslash:peer": "crn:devi:gcp:us-central1:compute:instance:proj:my-vm",
				},
			},
			key:          "cloudslash:peer",
			expectedVal:  "crn:devi:gcp:us-central1:compute:instance:proj:my-vm",
			expectedBool: true,
		},
		{
			name: "missing key",
			props: map[string]interface{}{
				"other": "value",
			},
			key:          "cloudslash:peer",
			expectedVal:  "",
			expectedBool: false,
		},
		{
			name:         "empty props",
			props:        map[string]interface{}{},
			key:          "cloudslash:peer",
			expectedVal:  "",
			expectedBool: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			val, ok := getPeerTagValue(tt.props, tt.key)
			if val != tt.expectedVal {
				t.Errorf("expected value %q, got %q", tt.expectedVal, val)
			}
			if ok != tt.expectedBool {
				t.Errorf("expected bool %v, got %v", tt.expectedBool, ok)
			}
		})
	}
}
