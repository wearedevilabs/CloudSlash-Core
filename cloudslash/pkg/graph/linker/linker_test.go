// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package linker

import (
	"context"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

func TestLinker_CIDRRadixTrieContainment(t *testing.T) {
	ug := graph.NewUniversalGraph()

	subnetCRN, _ := crn.Parse("crn:devi:aws:us-east-1:vpc:subnet:123:subnet-prod")
	subnetNode := &graph.Node{
		CRN: subnetCRN,
		Properties: map[string]interface{}{
			"cidr_block": "10.24.16.0/20",
		},
	}
	subnetID := ug.AddNode(subnetNode)

	podCRN, _ := crn.Parse("crn:devi:k8s:us-east-1:core:pod:123:payments-api")
	podNode := &graph.Node{
		CRN: podCRN,
		Properties: map[string]interface{}{
			"private_ip": "10.24.22.105",
		},
	}
	podID := ug.AddNode(podNode)

	unrelatedCRN, _ := crn.Parse("crn:devi:gcp:us-central1:compute:instance:123:vm-other")
	unrelatedNode := &graph.Node{
		CRN: unrelatedCRN,
		Properties: map[string]interface{}{
			"private_ip": "192.168.1.50",
		},
	}
	unrelatedID := ug.AddNode(unrelatedNode)

	l := NewLinker(ug)
	if err := l.ScanGhostConnections(context.Background()); err != nil {
		t.Fatalf("ScanGhostConnections failed: %v", err)
	}

	edges := ug.GetEdges(podID)
	foundSubnetLink := false
	for _, e := range edges {
		if e.TargetID == subnetID && e.Type == "GHOST_CONNECTION" {
			foundSubnetLink = true
		}
		if e.TargetID == unrelatedID {
			t.Errorf("unexpected ghost link to unrelated subnet IP")
		}
	}
	if !foundSubnetLink {
		t.Fatalf("expected CIDR Radix Trie to link pod IP 10.24.22.105 to subnet 10.24.16.0/20")
	}
}
