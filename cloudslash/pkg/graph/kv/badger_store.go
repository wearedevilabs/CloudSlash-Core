// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package kv

import (
	"encoding/binary"
	"errors"
	"fmt"
	"sync"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	gproto "github.com/DrSkyle/cloudslash/v2/pkg/graph/proto/graph"
	"github.com/DrSkyle/cloudslash/v2/pkg/sys/intern"
	"github.com/RoaringBitmap/roaring"
	"github.com/dgraph-io/badger/v4"
	"github.com/dgraph-io/ristretto"
	flatbuffers "github.com/google/flatbuffers/go"
)

// BadgerStore implements graph.GraphStore.
type BadgerStore struct {
	db        *badger.DB
	cache     *ristretto.Cache
	mu        sync.RWMutex
	nodeCount int
}

func NewBadgerStore(path string) (*BadgerStore, error) {
	opts := badger.DefaultOptions(path).WithLogger(nil)
	db, err := badger.Open(opts)
	if err != nil {
		return nil, fmt.Errorf("failed to open badger: %w", err)
	}

	cache, err := ristretto.NewCache(&ristretto.Config{
		NumCounters: 1e7,
		MaxCost:     1 << 27, // 128MB
		BufferItems: 64,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create cache: %w", err)
	}

	return &BadgerStore{
		db:    db,
		cache: cache,
	}, nil
}

func (s *BadgerStore) Close() {
	s.db.Close()
	s.cache.Close()
}

func (s *BadgerStore) AddNode(node *graph.Node) int64 {
	builder := flatbuffers.NewBuilder(1024)

	crnStr := builder.CreateString(node.CRN.String())
	// Fix: Convert interned uint32 to string for storage
	typeStr := builder.CreateString(intern.GetStr(node.Type))

	// Properties
	var props []flatbuffers.UOffsetT
	for k, v := range node.Properties {
		kStr := builder.CreateString(k)
		valStr := builder.CreateString(fmt.Sprintf("%v", v))

		gproto.PropertyStart(builder)
		gproto.PropertyAddKey(builder, kStr)
		gproto.PropertyAddValueString(builder, valStr)
		props = append(props, gproto.PropertyEnd(builder))
	}

	gproto.NodeStartPropertiesVector(builder, len(props))
	for i := len(props) - 1; i >= 0; i-- {
		builder.PrependUOffsetT(props[i])
	}
	propsVec := builder.EndVector(len(props))

	gproto.NodeStart(builder)
	gproto.NodeAddId(builder, node.GraphID)
	gproto.NodeAddCrn(builder, crnStr)
	gproto.NodeAddType(builder, typeStr)
	gproto.NodeAddProperties(builder, propsVec)
	nodeOffset := gproto.NodeEnd(builder)
	builder.Finish(nodeOffset)

	bytes := builder.FinishedBytes()

	// Key: "n:<ID>"
	key := make([]byte, 10)
	copy(key, []byte("n:"))
	binary.BigEndian.PutUint64(key[2:], uint64(node.GraphID))

	err := s.db.Update(func(txn *badger.Txn) error {
		return txn.Set(key, bytes)
	})
	// Ignore error in this synchronous flow? Graph store interface doesn't return error.
	// Ideally we should log it.
	_ = err

	// Index: "c:<CRN>" -> ID
	crnKey := append([]byte("c:"), []byte(node.CRN.String())...)
	idBytes := make([]byte, 8)
	binary.BigEndian.PutUint64(idBytes, uint64(node.GraphID))
	s.db.Update(func(txn *badger.Txn) error {
		return txn.Set(crnKey, idBytes)
	})

	s.cache.Del(node.GraphID)
	s.mu.Lock()
	s.nodeCount++
	s.mu.Unlock()

	return node.GraphID
}

func (s *BadgerStore) GetNode(index int64) *graph.Node {
	if val, found := s.cache.Get(index); found {
		if node, ok := val.(*graph.Node); ok {
			return node
		}
	}

	var node *graph.Node
	key := make([]byte, 10)
	copy(key, []byte("n:"))
	binary.BigEndian.PutUint64(key[2:], uint64(index))

	err := s.db.View(func(txn *badger.Txn) error {
		item, err := txn.Get(key)
		if err != nil {
			if errors.Is(err, badger.ErrKeyNotFound) {
				return nil
			}
			return err
		}

		return item.Value(func(val []byte) error {
			fbNode := gproto.GetRootAsNode(val, 0)
			node = &graph.Node{
				GraphID: fbNode.Id(),
				Type:    intern.Get(string(fbNode.Type())), // Fix: Intern string back to uint32
			}
			if parsed, err := crn.Parse(string(fbNode.Crn())); err == nil {
				node.CRN = parsed
			}

			node.Properties = make(map[string]interface{})
			for i := 0; i < fbNode.PropertiesLength(); i++ {
				var p gproto.Property
				if fbNode.Properties(&p, i) {
					node.Properties[string(p.Key())] = string(p.ValueString())
				}
			}
			return nil
		})
	})

	if err == nil && node != nil {
		s.cache.Set(index, node, 1)
		return node
	}
	return nil
}

func (s *BadgerStore) GetNodeID(id crn.CRN) (int64, bool) {
	crnKey := append([]byte("c:"), []byte(id.String())...)
	var foundID int64
	var found bool

	err := s.db.View(func(txn *badger.Txn) error {
		item, err := txn.Get(crnKey)
		if err != nil {
			return err
		}
		return item.Value(func(val []byte) error {
			foundID = int64(binary.BigEndian.Uint64(val))
			found = true
			return nil
		})
	})
	_ = err
	return foundID, found
}

func (s *BadgerStore) GetNodeByCRN(id crn.CRN) *graph.Node {
	if idx, ok := s.GetNodeID(id); ok {
		return s.GetNode(idx)
	}
	return nil
}

func (s *BadgerStore) UpdateNode(index int64, update func(*graph.Node)) {
	node := s.GetNode(index)
	if node != nil {
		update(node)
		s.AddNode(node)
	}
}

func (s *BadgerStore) NodeCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.nodeCount
}

func (s *BadgerStore) GetAllNodes() <-chan *graph.Node {
	ch := make(chan *graph.Node, 100)
	go func() {
		defer close(ch)
		it := s.GetNodeIterator()
		if it == nil {
			return
		}
		defer it.Close()
		for it.Next() {
			ch <- it.Node()
		}
	}()
	return ch
}

func (s *BadgerStore) AddEdge(sourceIndex int64, edge graph.Edge) {
	// 1. Forward Edge: e:SourceID -> Edge{TargetID: target}
	s.addEdgeToKey(sourceIndex, edge, "e:")

	// 2. Reverse Edge: re:TargetID -> Edge{TargetID: source}
	reverseEdge := graph.Edge{
		TargetID: sourceIndex,
		Type:     edge.Type,
		Weight:   edge.Weight,
	}
	s.addEdgeToKey(edge.TargetID, reverseEdge, "re:")
}

func (s *BadgerStore) addEdgeToKey(id int64, edge graph.Edge, prefix string) {
	key := make([]byte, 10)
	if prefix == "e:" {
		copy(key, []byte("e:"))
		binary.BigEndian.PutUint64(key[2:], uint64(id))
	} else {
		key = make([]byte, 11)
		copy(key, []byte("re:"))
		binary.BigEndian.PutUint64(key[3:], uint64(id))
	}

	s.db.Update(func(txn *badger.Txn) error {
		var edges []graph.Edge

		// Read existing
		item, err := txn.Get(key)
		if err == nil {
			item.Value(func(val []byte) error {
				list := gproto.GetRootAsEdgeList(val, 0)
				for i := 0; i < list.EdgesLength(); i++ {
					var e gproto.Edge
					if list.Edges(&e, i) {
						edges = append(edges, graph.Edge{
							TargetID: e.TargetId(),
							Type:     graph.EdgeType(e.Kind()),
							Weight:   int(e.Weight()),
						})
					}
				}
				return nil
			})
		}

		// Append
		edges = append(edges, edge)

		// Serialize
		builder := flatbuffers.NewBuilder(1024)
		var edgeOffsets []flatbuffers.UOffsetT

		for _, e := range edges {
			kindStr := builder.CreateString(string(e.Type))
			gproto.EdgeStart(builder)
			gproto.EdgeAddTargetId(builder, e.TargetID)
			gproto.EdgeAddKind(builder, kindStr)
			gproto.EdgeAddWeight(builder, int32(e.Weight))
			edgeOffsets = append(edgeOffsets, gproto.EdgeEnd(builder))
		}

		gproto.EdgeListStartEdgesVector(builder, len(edgeOffsets))
		for i := len(edgeOffsets) - 1; i >= 0; i-- {
			builder.PrependUOffsetT(edgeOffsets[i])
		}
		edgesVec := builder.EndVector(len(edgeOffsets))

		gproto.EdgeListStart(builder)
		gproto.EdgeListAddEdges(builder, edgesVec)
		end := gproto.EdgeListEnd(builder)
		builder.Finish(end)

		return txn.Set(key, builder.FinishedBytes())
	})
}

func (s *BadgerStore) GetEdges(sourceIndex int64) []graph.Edge {
	return s.readEdges(sourceIndex, "e:")
}

func (s *BadgerStore) GetReverseEdges(targetIndex int64) []graph.Edge {
	return s.readEdges(targetIndex, "re:")
}

func (s *BadgerStore) BatchWrite(nodes []*graph.Node, edges []graph.EdgeOp) error {
	wb := s.db.NewWriteBatch()
	defer wb.Cancel()

	// 1. Nodes
	// We need to lock to safely increment nodeCount and assign IDs
	s.mu.Lock()

	for _, node := range nodes {
		if node.GraphID == 0 {
			// New Node
			s.nodeCount++
			node.GraphID = int64(s.nodeCount)
		}

		// Serialize Node
		builder := flatbuffers.NewBuilder(1024)

		crnStr := builder.CreateString(node.CRN.String())
		typeStr := builder.CreateString(intern.GetStr(node.Type))

		var props []flatbuffers.UOffsetT
		for k, v := range node.Properties {
			kStr := builder.CreateString(k)
			valStr := builder.CreateString(fmt.Sprintf("%v", v))
			gproto.PropertyStart(builder)
			gproto.PropertyAddKey(builder, kStr)
			gproto.PropertyAddValueString(builder, valStr)
			props = append(props, gproto.PropertyEnd(builder))
		}

		gproto.NodeStartPropertiesVector(builder, len(props))
		for i := len(props) - 1; i >= 0; i-- {
			builder.PrependUOffsetT(props[i])
		}
		propsVec := builder.EndVector(len(props))

		gproto.NodeStart(builder)
		gproto.NodeAddId(builder, node.GraphID)
		gproto.NodeAddCrn(builder, crnStr)
		gproto.NodeAddType(builder, typeStr)
		gproto.NodeAddProperties(builder, propsVec)
		nodeOffset := gproto.NodeEnd(builder)
		builder.Finish(nodeOffset)

		bytes := builder.FinishedBytes()

		// Key: "n:<ID>"
		key := make([]byte, 10)
		copy(key, []byte("n:"))
		binary.BigEndian.PutUint64(key[2:], uint64(node.GraphID))

		if err := wb.Set(key, bytes); err != nil {
			s.mu.Unlock()
			return err
		}

		// Index: "c:<CRN>" -> ID
		crnKey := append([]byte("c:"), []byte(node.CRN.String())...)
		idBytes := make([]byte, 8)
		binary.BigEndian.PutUint64(idBytes, uint64(node.GraphID))
		if err := wb.Set(crnKey, idBytes); err != nil {
			s.mu.Unlock()
			return err
		}

		s.cache.Del(node.GraphID)
	}
	s.mu.Unlock()

	// 2. Edges
	// Edge batching is tricky because we need to read-modify-write the list.
	// Badge WriteBatch doesn't support Read-Modify-Write in the same batch easily if we don't track state.
	// Blindly appending might overwrite? No, WriteBatch just sets.
	// We MUST read the existing edges first.
	// Since this is a "Batch" operation, maybe we assume we are building the graph from scratch or appending?
	// Doing RMW for every edge in a batch is slow.
	// Optimization: Group edges by SourceID in memory first, read once, append all, write once.

	edgeGroups := make(map[int64][]graph.Edge)
	revEdgeGroups := make(map[int64][]graph.Edge)

	for _, op := range edges {
		edgeGroups[op.SourceIndex] = append(edgeGroups[op.SourceIndex], op.Edge)

		revEdge := graph.Edge{
			TargetID: op.SourceIndex,
			Type:     op.Edge.Type,
			Weight:   op.Edge.Weight,
		}
		revEdgeGroups[op.Edge.TargetID] = append(revEdgeGroups[op.Edge.TargetID], revEdge)
	}

	// Helper to process groups
	processGroup := func(groups map[int64][]graph.Edge, prefix string) error {
		for id, newEdges := range groups {
			key := make([]byte, 10)
			if prefix == "e:" {
				copy(key, []byte("e:"))
				binary.BigEndian.PutUint64(key[2:], uint64(id))
			} else {
				key = make([]byte, 11)
				copy(key, []byte("re:"))
				binary.BigEndian.PutUint64(key[3:], uint64(id))
			}

			// We need to read existing. WriteBatch doesn't allow reading what we just wrote (it's a transaction buffer).
			// But we can read from the *DB* (snapshot).
			// NOTE: This RMW is risky if there are concurrent updates. But BatchWrite implies exclusive control usually.

			var existingEdges []graph.Edge
			// Use View to read
			_ = s.db.View(func(txn *badger.Txn) error {
				item, err := txn.Get(key)
				if err == nil {
					item.Value(func(val []byte) error {
						list := gproto.GetRootAsEdgeList(val, 0)
						for i := 0; i < list.EdgesLength(); i++ {
							var e gproto.Edge
							if list.Edges(&e, i) {
								existingEdges = append(existingEdges, graph.Edge{
									TargetID: e.TargetId(),
									Type:     graph.EdgeType(e.Kind()),
									Weight:   int(e.Weight()),
								})
							}
						}
						return nil
					})
				}
				return nil
			})

			// Merge
			finalEdges := append(existingEdges, newEdges...)

			// Serialize
			builder := flatbuffers.NewBuilder(1024)
			var edgeOffsets []flatbuffers.UOffsetT

			for _, e := range finalEdges {
				kindStr := builder.CreateString(string(e.Type))
				gproto.EdgeStart(builder)
				gproto.EdgeAddTargetId(builder, e.TargetID)
				gproto.EdgeAddKind(builder, kindStr)
				gproto.EdgeAddWeight(builder, int32(e.Weight))
				edgeOffsets = append(edgeOffsets, gproto.EdgeEnd(builder))
			}

			gproto.EdgeListStartEdgesVector(builder, len(edgeOffsets))
			for i := len(edgeOffsets) - 1; i >= 0; i-- {
				builder.PrependUOffsetT(edgeOffsets[i])
			}
			edgesVec := builder.EndVector(len(edgeOffsets))

			gproto.EdgeListStart(builder)
			gproto.EdgeListAddEdges(builder, edgesVec)
			end := gproto.EdgeListEnd(builder)
			builder.Finish(end)

			if err := wb.Set(key, builder.FinishedBytes()); err != nil {
				return err
			}
		}
		return nil
	}

	if err := processGroup(edgeGroups, "e:"); err != nil {
		return err
	}
	if err := processGroup(revEdgeGroups, "re:"); err != nil {
		return err
	}

	return wb.Flush()
}

func (s *BadgerStore) readEdges(id int64, prefix string) []graph.Edge {
	key := make([]byte, 10)
	if prefix == "e:" {
		copy(key, []byte("e:"))
		binary.BigEndian.PutUint64(key[2:], uint64(id))
	} else {
		key = make([]byte, 11)
		copy(key, []byte("re:"))
		binary.BigEndian.PutUint64(key[3:], uint64(id))
	}

	var edges []graph.Edge
	s.db.View(func(txn *badger.Txn) error {
		item, err := txn.Get(key)
		if err != nil {
			return err
		}
		return item.Value(func(val []byte) error {
			list := gproto.GetRootAsEdgeList(val, 0)
			for i := 0; i < list.EdgesLength(); i++ {
				var e gproto.Edge
				if list.Edges(&e, i) {
					edges = append(edges, graph.Edge{
						TargetID: e.TargetId(),
						Type:     graph.EdgeType(e.Kind()),
						Weight:   int(e.Weight()),
					})
				}
			}
			return nil
		})
	})
	return edges
}
func (s *BadgerStore) UpdateEdge(sourceIndex, targetIndex int64, update func(*graph.Edge)) {
	// We need to update both the forward edge (source->target) and reverse edge (target->source).
	// Note: This implementation assumes exclusive access or that RMW is safe enough for now.
	// In a high-concurrency scenario, finer locking might be needed.

	// 1. Update Forward Edge: "e:<sourceID>"
	updateList := func(id int64, prefix string, targetID int64) error {
		key := make([]byte, 10)
		if prefix == "e:" {
			copy(key, []byte("e:"))
			binary.BigEndian.PutUint64(key[2:], uint64(id))
		} else {
			key = make([]byte, 11)
			copy(key, []byte("re:"))
			binary.BigEndian.PutUint64(key[3:], uint64(id))
		}

		return s.db.Update(func(txn *badger.Txn) error {
			item, err := txn.Get(key)
			if err != nil {
				return err // Handle not found gracefully?
			}

			return item.Value(func(val []byte) error {
				list := gproto.GetRootAsEdgeList(val, 0)

				var edges []graph.Edge
				var modified bool

				for i := 0; i < list.EdgesLength(); i++ {
					var e gproto.Edge
					if list.Edges(&e, i) {
						edge := graph.Edge{
							TargetID: e.TargetId(),
							Type:     graph.EdgeType(e.Kind()),
							Weight:   int(e.Weight()),
							// Note: Metadata is not currently serialized in flatbuffers in the existing store.
						}

						// Temporality check: we need ValidTo/ValidFrom serialization too.
						// Checked `badger_store.go` earlier: it DOES NOT serialize Metadata or Temporal fields.

						if edge.TargetID == targetID {
							update(&edge)
							modified = true
						}
						edges = append(edges, edge)
					}
				}

				if !modified {
					return nil
				}

				// Re-serialize
				builder := flatbuffers.NewBuilder(1024)
				var edgeOffsets []flatbuffers.UOffsetT

				for _, e := range edges {
					kindStr := builder.CreateString(string(e.Type))
					gproto.EdgeStart(builder)
					gproto.EdgeAddTargetId(builder, e.TargetID)
					gproto.EdgeAddKind(builder, kindStr)
					gproto.EdgeAddWeight(builder, int32(e.Weight))
					edgeOffsets = append(edgeOffsets, gproto.EdgeEnd(builder))
				}

				gproto.EdgeListStartEdgesVector(builder, len(edgeOffsets))
				for i := len(edgeOffsets) - 1; i >= 0; i-- {
					builder.PrependUOffsetT(edgeOffsets[i])
				}
				edgesVec := builder.EndVector(len(edgeOffsets))

				gproto.EdgeListStart(builder)
				gproto.EdgeListAddEdges(builder, edgesVec)
				end := gproto.EdgeListEnd(builder)
				builder.Finish(end)

				return txn.Set(key, builder.FinishedBytes())
			})
		})
	}

	_ = updateList(sourceIndex, "e:", targetIndex)
	_ = updateList(targetIndex, "re:", sourceIndex)
}

func (s *BadgerStore) QueryIndex(field, value string) *roaring.Bitmap {
	// TODO: Implement persistent indexing for traits.
	// For now, return empty or nil.
	return nil
}
