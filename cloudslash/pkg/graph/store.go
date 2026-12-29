// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package graph

import (
	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/RoaringBitmap/roaring"
)

// GraphStore defines graph storage interface.
type GraphStore interface {
	// Node operations.
	AddNode(node *Node) int64
	GetNode(index int64) *Node
	GetNodeID(id crn.CRN) (int64, bool)
	GetNodeByCRN(id crn.CRN) *Node
	UpdateNode(index int64, update func(*Node))
	NodeCount() int
	GetNodeIterator() NodeIterator // Safe streaming iterator
	GetAllNodes() <-chan *Node     // Lazy memory-efficient iterator

	// Edge operations.
	AddEdge(sourceIndex int64, edge Edge)
	GetEdges(sourceIndex int64) []Edge
	GetReverseEdges(targetIndex int64) []Edge
	UpdateEdge(sourceIndex, targetIndex int64, update func(*Edge))

	// BatchWrite performs a bulk update of nodes and edges.
	// implementations should optimize this (e.g. using WriteBatch).
	// BatchWrite performs a bulk update of nodes and edges.
	// implementations should optimize this (e.g. using WriteBatch).
	BatchWrite(nodes []*Node, edges []EdgeOp) error

	// QueryIndex performs O(1) lookup via Roaring Bitmap.
	QueryIndex(field, value string) *roaring.Bitmap
}

type EdgeOp struct {
	SourceIndex int64
	Edge        Edge
}

// NodeIterator allows safe iteration over massive graphs.
type NodeIterator interface {
	Next() bool
	Node() *Node
	Close()
}
