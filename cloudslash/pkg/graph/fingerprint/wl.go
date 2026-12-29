// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package fingerprint

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// Hash represents a node's structural hash at a specific iteration.
type Hash string

// Signature represents the final graph fingerprint (multiset hash).
type Signature string

// WLHasher implements the Weisfeiler-Lehman graph hashing algorithm.
type WLHasher struct {
	Store   graph.GraphStore
	Depth   int // Number of iterations (k)
	Workers int
}

// NewWLHasher creates a new hasher.
func NewWLHasher(store graph.GraphStore, depth int) *WLHasher {
	if depth <= 0 {
		depth = 2
	}
	return &WLHasher{
		Store:   store,
		Depth:   depth,
		Workers: 8, // Default to 8 workers, could be configurable
	}
}

// Compute computes the canonical fingerprint of the graph.
func (h *WLHasher) Compute() (Signature, error) {
	nodeCount := h.Store.NodeCount()
	if nodeCount == 0 {
		return "", nil
	}

	// 1. Initialization: Hash(n) = Hash(Type + Properties)
	// We'll use two maps: current and next iteration.
	// Since node IDs are dense int64 (0 to N), we might use a slice if possible,
	// but map[int64]Hash is safer for sparse IDs.
	currentHashes := make(map[int64]Hash, nodeCount)

	// Initial Color Generation
	// Parallelize detailed initial hashing if needed, but simple iteration is often IO bound.
	// Let's use workers for fetching nodes and computing initial hash.

	// Channels for worker pool
	type nodeHashResult struct {
		ID   int64
		Hash Hash
	}

	// We use the Store Iterator to handle massive graphs without OOM.

	// Use efficient iterator
	it := h.Store.GetNodeIterator()
	defer it.Close()

	for it.Next() {
		n := it.Node()
		// Initial Hash: Type + Sorted Props
		currentHashes[n.GraphID] = initialHash(n)
	}

	// 2. WL Iterations
	for k := 0; k < h.Depth; k++ {
		nextHashes := make(map[int64]Hash, len(currentHashes))

		// This step is embarrassingly parallel.
		// We need to look up neighbors (GetEdges).
		// Since we are inside `Compute`, we can spin up workers.

		results := make(chan nodeHashResult, len(currentHashes))
		sem := make(chan struct{}, h.Workers)
		var wg sync.WaitGroup

		for id, oldHash := range currentHashes {
			wg.Add(1)
			sem <- struct{}{} // Acquire token
			go func(nid int64, hVal Hash) {
				defer wg.Done()
				defer func() { <-sem }() // Release token

				// Get Neighbors
				edges := h.Store.GetEdges(nid) // Outgoing edges? WL usually uses both or undirected.
				// For simplified infrastructure diffing, we usually care about "what I touch" and "what touches me".
				// Let's use BOTH outgoing and incoming for a robust structural hash.
				// Or just outgoing for directed flow.
				// Standard WL is for undirected. For directed, we can treat them as different edge types.

				// Let's gather neighbor hashes.
				var neighborHashes []string
				for _, e := range edges {
					if e.TargetID == nid {
						continue // Ignore self-loops
					}
					if nh, ok := currentHashes[e.TargetID]; ok {
						// Include Edge Type in the hash mix!
						neighborHashes = append(neighborHashes, string(e.Type)+string(nh))
					}
				}

				// Also get incoming edges if possible?
				// The current Store interface has `GetReverseEdges`.
				// Let's be thorough.
				revEdges := h.Store.GetReverseEdges(nid)
				for _, e := range revEdges {
					if e.TargetID == nid {
						continue // Ignore self-loops
					}
					// Reverse edge target is the SOURCE.
					// IMPORTANT: My previous fix confirmed GetReverseEdges returns edges where TargetID is the Source.
					if nh, ok := currentHashes[e.TargetID]; ok {
						neighborHashes = append(neighborHashes, "REV_"+string(e.Type)+string(nh))
					}
				}

				sort.Strings(neighborHashes)

				// New Hash = H(OldHash + sorted(neighborHashes))
				combined := string(hVal) + "||" + strings.Join(neighborHashes, "|")
				newH := sha256Sum(combined)

				results <- nodeHashResult{ID: nid, Hash: Hash(newH)}

			}(id, oldHash)
		}

		wg.Wait()
		close(results)

		for res := range results {
			nextHashes[res.ID] = res.Hash
		}
		currentHashes = nextHashes
	}

	// 3. Final Graph Signature (Multiset Hash)
	// Sort all node hashes and hash them together.
	finalHashes := make([]string, 0, len(currentHashes))
	for _, h := range currentHashes {
		finalHashes = append(finalHashes, string(h))
	}
	sort.Strings(finalHashes)

	return Signature(sha256Sum(strings.Join(finalHashes, ","))), nil
}

// ComputeSubgraph hashes ONLY the target node and its direct dependency chain (Blast Radius).
// This generates a Cryptographic Manifest for a specific resource isolation.
func (h *WLHasher) ComputeSubgraph(root crn.CRN) (Signature, error) {
	// 1. Get the target node
	startNode := h.Store.GetNodeByCRN(root)
	if startNode == nil {
		return "", fmt.Errorf("root node not found in DEVI")
	}

	// 2. Extract Blast Radius (e.g., neighbor nodes up to h.Depth)
	subgraphNodes := make(map[int64]*graph.Node)
	h.gatherBlastRadius(startNode.GraphID, h.Depth, subgraphNodes)

	// 3. Initialize Hashes for the subgraph
	currentHashes := make(map[int64]Hash, len(subgraphNodes))
	for id, n := range subgraphNodes {
		currentHashes[id] = initialHash(n)
	}

	// 4. WL Iterations (Restricted to Subgraph)
	for k := 0; k < h.Depth; k++ {
		nextHashes := make(map[int64]Hash, len(currentHashes))

		for id, oldHash := range currentHashes {
			// Get Neighbors (Outgoing + Incoming)
			// Note: We only consider neighbors THAT ARE IN THE SUBGRAPH.
			// This is "Induced Subgraph" hashing.

			var neighborHashes []string

			// Forward
			edges := h.Store.GetEdges(id)
			for _, e := range edges {
				if e.TargetID == id {
					continue // Ignore self-loops
				}
				if _, inSubgraph := subgraphNodes[e.TargetID]; inSubgraph {
					if nh, ok := currentHashes[e.TargetID]; ok {
						neighborHashes = append(neighborHashes, string(e.Type)+string(nh))
					}
				}
			}

			// Backward
			revEdges := h.Store.GetReverseEdges(id)
			for _, e := range revEdges {
				if e.TargetID == id {
					continue // Ignore self-loops
				}
				if _, inSubgraph := subgraphNodes[e.TargetID]; inSubgraph {
					if nh, ok := currentHashes[e.TargetID]; ok {
						neighborHashes = append(neighborHashes, "REV_"+string(e.Type)+string(nh))
					}
				}
			}

			sort.Strings(neighborHashes)
			combined := string(oldHash) + "||" + strings.Join(neighborHashes, "|")
			nextHashes[id] = Hash(sha256Sum(combined))
		}
		currentHashes = nextHashes
	}

	// 5. Final Subgraph Signature
	// We sort all hashes in the subgraph to get a canonical set hash.
	finalHashes := make([]string, 0, len(currentHashes))
	for _, hVal := range currentHashes {
		finalHashes = append(finalHashes, string(hVal))
	}
	sort.Strings(finalHashes)

	return Signature(sha256Sum(strings.Join(finalHashes, ","))), nil
}

// gatherBlastRadius collects nodes within 'depth' hops of startID.
// It populates the 'visited' map.
func (h *WLHasher) gatherBlastRadius(startID int64, depth int, visited map[int64]*graph.Node) {
	if depth < 0 {
		return
	}

	// Use simple recursion with map check.

	if _, ok := visited[startID]; ok {
		return
	}

	node := h.Store.GetNode(startID)
	if node == nil {
		return
	}
	visited[startID] = node

	if depth == 0 {
		return
	}

	// Recurse on neighbors (Both directions? Blast radius implies influence)
	// Usually dependency chain (Outgoing) is most critical for "What I depend on".
	// "What depends on me" (Incoming) is critical for "What I break".
	// For s.a.u Isolation, we probably want the full context.

	edges := h.Store.GetEdges(startID)
	for _, e := range edges {
		h.gatherBlastRadius(e.TargetID, depth-1, visited)
	}

	revEdges := h.Store.GetReverseEdges(startID)
	for _, e := range revEdges {
		h.gatherBlastRadius(e.TargetID, depth-1, visited)
	}
}

func initialHash(n *graph.Node) Hash {
	// Canonical string representation of node properties
	// Type + Sorted keys of properties
	keys := make([]string, 0, len(n.Properties))
	for k := range n.Properties {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var sb strings.Builder
	sb.WriteString(n.TypeStr())
	sb.WriteString(":")
	for _, k := range keys {
		sb.WriteString(k)
		sb.WriteString("=")
		sb.WriteString(fmt.Sprintf("%v", n.Properties[k]))
		sb.WriteString(";")
	}
	return Hash(sha256Sum(sb.String()))
}

func sha256Sum(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
