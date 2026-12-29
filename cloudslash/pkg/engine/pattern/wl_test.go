// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package pattern

import (
	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/stretchr/testify/assert"
	"testing"
)

func TestWLHashing_Isomorphism(t *testing.T) {
	g := graph.NewGraph()

	// Subgraph 1: AWS SG -> Instance
	sg1 := crn.New("aws", "us-east-1", "ec2", "sg", "123", "sg-1")
	inst1 := crn.New("aws", "us-east-1", "ec2", "instance", "123", "i-1")

	g.AddNode(sg1, nil)
	g.AddNode(inst1, nil)
	g.AddEdge(sg1, inst1)

	// Subgraph 2: AWS SG -> Instance (Structurally Identical)
	sg2 := crn.New("aws", "us-east-1", "ec2", "sg", "123", "sg-2")
	inst2 := crn.New("aws", "us-east-1", "ec2", "instance", "123", "i-2")

	g.AddNode(sg2, nil)
	g.AddNode(inst2, nil)
	g.AddEdge(sg2, inst2)

	// Subgraph 3: Just an Instance (Different Structure)
	inst3 := crn.New("azure", "eastus", "compute", "instance", "subscription-1", "vm-1")
	g.AddNode(inst3, nil)

	g.Sync()

	// Compute Hashes (k=1)
	hashes := ComputeHashes(g, 1)

	id_sg1, _ := g.GetID(sg1)
	id_inst1, _ := g.GetID(inst1)

	id_sg2, _ := g.GetID(sg2)
	id_inst2, _ := g.GetID(inst2)

	id_inst3, _ := g.GetID(inst3)

	// 1. Verify Isomorphism: SG1 hash == SG2 hash
	assert.Equal(t, hashes[id_sg1], hashes[id_sg2], "Structurally identical nodes should have same hash")
	assert.Equal(t, hashes[id_inst1], hashes[id_inst2], "Structurally identical leaf nodes should have same hash")

	// 2. Verify Difference: Inst1 hash != Inst3 hash (Different neighbors/structure)
	// Inst1 has incoming edge from SG. Inst3 has no edges.
	assert.NotEqual(t, hashes[id_inst1], hashes[id_inst3], "Structurally different nodes should have different hashes")
}
