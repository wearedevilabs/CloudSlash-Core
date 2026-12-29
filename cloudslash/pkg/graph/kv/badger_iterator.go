// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package kv

import (
	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	gproto "github.com/DrSkyle/cloudslash/v2/pkg/graph/proto/graph"
	"github.com/DrSkyle/cloudslash/v2/pkg/sys/intern"
	"github.com/dgraph-io/badger/v4"
)

// GetNodeIterator returns a streaming iterator for all nodes.
func (s *BadgerStore) GetNodeIterator() graph.NodeIterator {
	txn := s.db.NewTransaction(false)
	opts := badger.DefaultIteratorOptions
	opts.PrefetchSize = 100
	it := txn.NewIterator(opts)

	prefix := []byte("n:")
	it.Seek(prefix)

	return &badgerNodeIterator{
		txn:     txn,
		it:      it,
		prefix:  prefix,
		started: false,
	}
}

type badgerNodeIterator struct {
	txn     *badger.Txn
	it      *badger.Iterator
	prefix  []byte
	curr    *graph.Node
	started bool
}

func (bi *badgerNodeIterator) Next() bool {
	if !bi.started {
		bi.started = true
		// Seek happened in constructor. Check validity below.
	} else {
		bi.it.Next()
	}

	if !bi.it.ValidForPrefix(bi.prefix) {
		return false
	}

	// Parse User (Safe inside transaction)
	item := bi.it.Item()
	err := item.Value(func(val []byte) error {
		fbNode := gproto.GetRootAsNode(val, 0)
		n := &graph.Node{
			GraphID: fbNode.Id(),
			Type:    intern.Get(string(fbNode.Type())),
		}
		if parsed, parseErr := crn.Parse(string(fbNode.Crn())); parseErr == nil {
			n.CRN = parsed
		}

		n.Properties = make(map[string]interface{})
		for i := 0; i < fbNode.PropertiesLength(); i++ {
			var p gproto.Property
			if fbNode.Properties(&p, i) {
				n.Properties[string(p.Key())] = string(p.ValueString())
			}
		}
		bi.curr = n
		return nil
	})

	return err == nil
}

func (bi *badgerNodeIterator) Node() *graph.Node {
	return bi.curr
}

func (bi *badgerNodeIterator) Close() {
	bi.it.Close()
	bi.txn.Discard()
}
