// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package temporal

import (
	"bytes"
	"encoding/gob"
	"fmt"
	"math"
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/dgraph-io/badger/v4"
)

type BadgerStore struct {
	db *badger.DB
}

// Ensure implementation
var _ TemporalStore = (*BadgerStore)(nil)

func NewBadgerStore(path string) (*BadgerStore, error) {
	opts := badger.DefaultOptions(path)
	// Optimize for embedded usage needed?
	// For now default is fine. Logging can be disabled if too verbose.
	opts.Logger = nil

	db, err := badger.Open(opts)
	if err != nil {
		return nil, err
	}
	return &BadgerStore{db: db}, nil
}

func (s *BadgerStore) Close() error {
	return s.db.Close()
}

// Key Schema:
// Node: "node|<CRN>|<ValidFrom_Inverted>"
// Edge: "edge|<FromCRN>|<ToCRN>|<ValidFrom_Inverted>"
// Inverted time allows for efficient iteration to find the latest valid entry before T.

func nodeKey(id crn.CRN, validFrom int64) []byte {
	// Invert time: MaxInt64 - validFrom
	invTime := math.MaxInt64 - validFrom
	return []byte(fmt.Sprintf("node|%s|%020d", id, invTime))
}

func edgeKey(from, to crn.CRN, validFrom int64) []byte {
	invTime := math.MaxInt64 - validFrom
	return []byte(fmt.Sprintf("edge|%s|%s|%020d", from, to, invTime))
}

func (s *BadgerStore) SaveNode(n *graph.Node) error {
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(n); err != nil {
		return err
	}

	return s.db.Update(func(txn *badger.Txn) error {
		key := nodeKey(n.CRN, n.ValidFrom)
		return txn.Set(key, buf.Bytes())
	})
}

func (s *BadgerStore) SaveEdge(e *graph.WeightedEdge) error {
	// We need Source and Target CRNs.
	// The WeightedEdge struct has F and T which are graph.Node.
	// We need to cast them to *graph.Node to get the CRN?
	// Or we should store CRNs in WeightedEdge directly?
	// Existing graph.WeightedEdge doesn't hold CRNs easily accessible if F/T are just interfaces.
	// But in UniversalGraph, F and T are *graph.Node.

	fromNode, ok1 := e.F.(*graph.Node)
	toNode, ok2 := e.T.(*graph.Node)

	if !ok1 || !ok2 {
		return fmt.Errorf("edge nodes are not *graph.Node")
	}

	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(e); err != nil {
		return err
	}

	return s.db.Update(func(txn *badger.Txn) error {
		key := edgeKey(fromNode.CRN, toNode.CRN, e.ValidFrom)
		return txn.Set(key, buf.Bytes())
	})
}

func (s *BadgerStore) Snapshot(t time.Time) (*graph.UniversalGraph, error) {
	g := graph.NewUniversalGraph()
	ts := t.Unix()

	err := s.db.View(func(txn *badger.Txn) error {
		// 1. Load Nodes
		// We iterate over all keys starting with "node|".
		// Since keys are sorted by CRN then InvertedTime, for each CRN
		// the first entry we see is the LATEST version (highest ValidFrom).
		// We just need to check if that version covers 't'.

		itOpts := badger.DefaultIteratorOptions
		itOpts.Prefix = []byte("node|")
		it := txn.NewIterator(itOpts)
		defer it.Close()

		seenCRNs := make(map[crn.CRN]bool)

		for it.Rewind(); it.Valid(); it.Next() {
			item := it.Item()
			// key := string(item.Key()) // Unused

			// Parse CRN from key: node|<CRN>|<Time>
			// But CRN might contain pipes? No, CRN format is typically safe or we should use separator.
			// Assuming CRN doesn't contain pipes for now or we use robust parsing.

			// Optimization: Extract CRN from key string logic required.
			// Format: "node|aws:ec2:us-east-1:12345:instance/i-123|000..."

			// So for each CRN, we scan until we find the first entry where ValidFrom <= t.
			// Once found, we check ValidTo. If valid, add to graph.
			// Node A: ValidFrom=100 (Inv=...) -> Too future.
			// Node A: ValidFrom=90  (Inv=...) -> Candidate!
			// Node A: ValidFrom=80  (...)     -> Older.

			// So for each CRN, we scan until we find the first entry where ValidFrom <= t.
			// Once found, we check ValidTo. If valid, add to graph.
			// Then skip remaining entries for this CRN.

			// To skip efficiently, we might need manual seek if there are many revisions.
			// For now, linear scan is okay if history isn't massive per node.

			// We cannot easily "Skip" to next CRN without knowing the next CRN.
			// We just track 'seenCRNs'. Use Seek() could be optimization but tricky with string CRNs.

			err := item.Value(func(val []byte) error {
				var n graph.Node
				if err := gob.NewDecoder(bytes.NewReader(val)).Decode(&n); err != nil {
					return err
				}

				if seenCRNs[n.CRN] {
					return nil // Already processed the latest applicable version for this CRN
				}

				if n.ValidFrom <= ts {
					// Found the latest version relative to t.
					seenCRNs[n.CRN] = true // Mark seen so we ignore older versions

					// Check if still valid at t
					if n.ValidTo > ts {
						g.AddNode(&n)
					}
				}
				return nil
			})
			if err != nil {
				return err
			}
		}

		// 2. Load Edges (Same Logic)
		// For edges, we just add them. Nodes must exist for edges to be valid in UniversalGraph.
		// So strict consistency check implied.

		itOptsEdge := badger.DefaultIteratorOptions
		itOptsEdge.Prefix = []byte("edge|")
		itEdge := txn.NewIterator(itOptsEdge)
		defer itEdge.Close()

		// Map "From|To" -> bool to track seen edges pairs
		seenEdges := make(map[string]bool)

		for itEdge.Rewind(); itEdge.Valid(); itEdge.Next() {
			item := itEdge.Item()
			err := item.Value(func(val []byte) error {
				var e graph.WeightedEdge
				if err := gob.NewDecoder(bytes.NewReader(val)).Decode(&e); err != nil {
					return err
				}

				// Reconstruct CRN pair key for uniqueness check
				// We need to access e.F and e.T which are graph.Node (interfaces).
				// But we just decoded into local struct.
				// Gob encoding of interfaces requires registration!
				// IMPORTANT: We likely need to Register implementations of graph.Node in init().

				fn, ok1 := e.F.(*graph.Node)
				tn, ok2 := e.T.(*graph.Node)

				if !ok1 || !ok2 {
					// If gob failed to decode interface concrete types properly or they are nil
					return nil
				}

				edgeKey := fmt.Sprintf("%s|%s", fn.CRN, tn.CRN)
				if seenEdges[edgeKey] {
					return nil
				}

				if e.ValidFrom <= ts {
					seenEdges[edgeKey] = true
					if e.ValidTo > ts {
						// Add edge to graph
						// We need IDs.
						fid, fok := g.GetNodeID(fn.CRN)
						tid, tok := g.GetNodeID(tn.CRN)

						if fok && tok {
							// We need to preserve the edge object, but UniversalGraph.AddEdge takes generic Edge
							// or AddWeightedEdge takes params.
							// Let's use internal add method if public API allows, or convert.
							// WeightedEdge in memory has F/T pointers which need to point to the Nodes in 'g',
							// not the temporary decoded nodes 'fn'/'tn'.

							// Correct pointers
							realFn := g.GetNode(fid)
							realTn := g.GetNode(tid)

							e.F = realFn
							e.T = realTn

							// UniversalGraph Store interface: AddEdge(src, Edge)
							// or better, AddWeightedEdge directly?
							// It's not exposed in UniversalGraph public API for arbitrary WeightedEdge.
							// It has AddEdge(int64, Edge)

							legacyEdge := graph.Edge{
								TargetID:  tid,
								Type:      e.Type,
								Weight:    int(e.W), // simplified
								Metadata:  e.Metadata,
								ValidFrom: e.ValidFrom,
								ValidTo:   e.ValidTo,
							}

							g.AddEdge(fid, legacyEdge)
						}
					}
				}
				return nil
			})
			if err != nil {
				return err
			}
		}

		return nil
	})

	return g, err
}

func init() {
	// Register types for GOB encoding
	gob.Register(&graph.Node{})
	gob.Register(&graph.WeightedEdge{})
}
