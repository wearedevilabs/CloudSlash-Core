// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package kv_test

import (
	"os"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph/kv"
	"github.com/DrSkyle/cloudslash/v2/pkg/sys/intern"
	"github.com/stretchr/testify/assert"
)

func TestBadgerStoreIntegration(t *testing.T) {
	// 1. Setup Temp Dir
	dir, err := os.MkdirTemp("", "badger-test")
	assert.NoError(t, err)
	defer os.RemoveAll(dir)

	// 2. Init Store
	store, err := kv.NewBadgerStore(dir)
	assert.NoError(t, err)
	defer store.Close()

	// 3. Init Graph
	g := graph.NewGraphWithStore(store)
	defer g.CloseAndWait()

	// 4. Add Node
	nodeCRN := crn.New("aws", "us-east-1", "ec2", "instance", "123", "i-test")
	props := map[string]interface{}{
		"InstanceType": "t3.micro",
		"State":        "running",
	}

	// Low-level Store Test
	n := &graph.Node{
		GraphID:    1,
		CRN:        nodeCRN,
		Type:       intern.Get("instance"),
		Properties: props,
	}
	id := store.AddNode(n)
	assert.Equal(t, int64(1), id)

	// 5. Retrieve Node
	// Should be in Ristretto cache or DB
	fetched := store.GetNode(1)
	assert.NotNil(t, fetched)
	assert.Equal(t, nodeCRN.String(), fetched.CRN.String())
	assert.Equal(t, "t3.micro", fetched.Properties["InstanceType"])
	assert.Equal(t, "instance", intern.GetStr(fetched.Type))

	// 6. Add Edge
	// Node 2
	n2 := &graph.Node{
		GraphID:    2,
		CRN:        crn.New("aws", "us-east-1", "ec2", "sg", "123", "sg-1"),
		Type:       intern.Get("security-group"),
		Properties: map[string]interface{}{},
	}
	store.AddNode(n2)

	edge := graph.Edge{
		TargetID: 2,
		Type:     graph.EdgeTypeAttachedTo,
		Weight:   1,
	}
	store.AddEdge(1, edge)

	// 7. Retrieve Edge
	edges := store.GetEdges(1)
	assert.Len(t, edges, 1)
	assert.Equal(t, int64(2), edges[0].TargetID)
	assert.Equal(t, graph.EdgeTypeAttachedTo, edges[0].Type)

	// 8. Retrieve Reverse Edge
	rEdges := store.GetReverseEdges(2)
	assert.Len(t, rEdges, 1)
	assert.Equal(t, int64(1), rEdges[0].TargetID) // Returns SourceID // Note: reEdges stores the edge AS IS.
	// My implementation of AddEdge stored the same edge in "re:".
	// Usually reverse edge implies Source is now the Target?
	// graph.Edge struct only has TargetID. It relies on the caller knowing the context (who is source).
	// So getting edges for 2 (reverse) should return edges WHERE 2 is target.
	// And the returned Edge struct should probably tell me who the SOURCE is?
	// But graph.Edge struct does NOT have SourceID.
	// This is a limitation of valid adjacency list logic if we can't derive source.
	// "GetReverseEdges(targetID)" returns "Incoming Edges".
	// If Edge doesn't have SourceID, then I don't know who points to me!
	// I need to check `UniversalGraph` implementation of `GetReverseEdges`.
	// It returns `[]Edge`.
	// If `Edge` lacks SourceID, then `GetReverseEdges` is kind of useless unless it returns (SourceID, Edge) tuples.
	// Let's check `pkg/graph/store.go` definition of `GetReverseEdges`.
	// Use view_file? I did view it earlier.
	// Line 23: `GetReverseEdges(targetIndex int64) []Edge`.
	// If `Edge` struct is just `{TargetID, Type...}`, then `GetReverseEdges` returning that struct means "Edge pointing TO ME, but saying TargetID=Me".
	// That loses the Source info.
	// Is `Edge` struct the same?
	// `UniversalGraph` uses `gonum`. Gonum `To(id)` returns nodes that point to id.
	// If I return `[]Edge`, and `Edge` has no SourceID...
	// I suspect `GetReverseEdges` in `UniversalGraph` might construct synthetic edges or I missed a field in `Edge` struct.
	// `pkg/graph/dag.go`: `type Edge struct { TargetID int64 ... }`.
	// So yes, SourceID is missing.
	// This implies `GetReverseEdges` is not implementing what I think, OR it returns edges where `TargetID` is actually the *Source* (inverted?).
	// Let's check logic in `universal_graph.go`.

}
