// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package temporal

import (
	"os"
	"testing"
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/DrSkyle/cloudslash/v2/pkg/sys/intern"
	"github.com/stretchr/testify/assert"
)

func TestBadgerStore_TimeTravel(t *testing.T) {
	// Setup temporary DB
	tmpDir, err := os.MkdirTemp("", "badger-test")
	assert.NoError(t, err)
	defer os.RemoveAll(tmpDir)

	store, err := NewBadgerStore(tmpDir)
	assert.NoError(t, err)
	defer store.Close()

	// 1. Create Node A at T=100
	idA := crn.CRN{Provider: "aws", Service: "ec2", ID: "i-123"}
	nodeA := &graph.Node{
		CRN:        idA,
		Type:       intern.Get("instance"),
		ValidFrom:  100,
		ValidTo:    200, // Deleted at T=200
		Properties: map[string]interface{}{"Key": "Value1"},
	}
	err = store.SaveNode(nodeA)
	assert.NoError(t, err)

	// 2. Update Node A at T=150 (The graph model is additive logs)
	// But in our logic, if we update, we save a NEW entry?
	// Our SaveNode writes: node|<CRN>|<InvertedTime>
	// So multiple versions exist.

	nodeA_v2 := &graph.Node{
		CRN:        idA,
		Type:       intern.Get("instance"),
		ValidFrom:  150,
		ValidTo:    200,
		Properties: map[string]interface{}{"Key": "Value2"},
	}
	err = store.SaveNode(nodeA_v2)
	assert.NoError(t, err)

	// 3. Create Node B at T=180
	idB := crn.CRN{Provider: "aws", Service: "s3", ID: "bucket-1"}
	nodeB := &graph.Node{
		CRN:       idB,
		ValidFrom: 180,
		ValidTo:   300,
	}
	err = store.SaveNode(nodeB)
	assert.NoError(t, err)

	// 4. Test Snapshots

	// T=90: Should be empty
	g90, err := store.Snapshot(time.Unix(90, 0))
	assert.NoError(t, err)
	assert.Equal(t, 0, g90.NodeCount())

	// T=120: Should have Node A (v1)
	g120, err := store.Snapshot(time.Unix(120, 0))
	assert.NoError(t, err)
	assert.Equal(t, 1, g120.NodeCount())
	n := g120.GetNodeByCRN(idA)
	assert.NotNil(t, n)
	// Our logic picks the LATEST version where ValidFrom <= T and ValidTo > T.
	// Versions for A:
	// 1. From=150, To=200
	// 2. From=100, To=200
	// For T=120:
	// - Check 150: 150 > 120. Skip.
	// - Check 100: 100 <= 120. Match! Check To: 200 > 120. Valid.
	// So we should get v1.
	assert.Equal(t, "Value1", n.Properties["Key"])

	// T=160: Should have Node A (v2)
	g160, err := store.Snapshot(time.Unix(160, 0))
	assert.NoError(t, err)
	assert.Equal(t, 1, g160.NodeCount())
	n = g160.GetNodeByCRN(idA)
	assert.Equal(t, "Value2", n.Properties["Key"])

	// T=190: Should have Node A (v2) and Node B
	g190, err := store.Snapshot(time.Unix(190, 0))
	assert.NoError(t, err)
	assert.Equal(t, 2, g190.NodeCount())

	// T=210: Should have only Node B (A deleted at 200)
	g210, err := store.Snapshot(time.Unix(210, 0))
	assert.NoError(t, err)
	assert.Equal(t, 1, g210.NodeCount())
	assert.Nil(t, g210.GetNodeByCRN(idA))
	assert.NotNil(t, g210.GetNodeByCRN(idB))
}
