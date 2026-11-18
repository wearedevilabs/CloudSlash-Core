// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package idx

import (
	"strings"
	"sync"

	"github.com/RoaringBitmap/roaring"
)

// Indexer manages bitmap indexes for graph nodes.
type Indexer struct {
	mu sync.RWMutex
	// bitmaps maps a composite key "field:value" to a bitmap of NodeIDs.
	// Example: "provider:aws" -> {1, 2, 5}
	bitmaps map[string]*roaring.Bitmap
	// forward maps NodeID to a list of keys it is indexed under.
	// This enables O(K) removal where K is the number of keys for that node.
	forward map[uint32][]string
}

// NewIndexer creates a new Indexer.
func NewIndexer() *Indexer {
	return &Indexer{
		bitmaps: make(map[string]*roaring.Bitmap),
		forward: make(map[uint32][]string),
	}
}

// Add updates the indexes for a given node ID and its fields.
// fields is a map of field name to value (e.g., "provider" -> "aws").
func (i *Indexer) Add(id uint32, fields map[string]string) {
	i.mu.Lock()
	defer i.mu.Unlock()

	// If this ID already exists, we should check if we need to clean up old keys.
	// For now, we assume Add is additive or initial.
	// To be safe against "updates" without remove, we could remove first?
	// But UniversalGraph checks existence.
	// However, let's be robust: IF we have existing keys, and we are Adding again,
	// we should probably just append or ensure we don't leak.
	// Simplest robust strategy: overwrite forward entry with NEW keys?
	// No, that loses old keys if this is a partial update.
	// Assumed usage: Add is called with ALL indexable fields.

	// Let's track keys added in this operation.
	var newKeys []string

	for k, v := range fields {
		if v == "" {
			continue
		}
		// Composite key: "field:value"
		key := k + ":" + strings.ToLower(v)

		bm, ok := i.bitmaps[key]
		if !ok {
			bm = roaring.New()
			i.bitmaps[key] = bm
		}
		bm.Add(id)
		newKeys = append(newKeys, key)
	}

	// Update Forward Index
	// If id is new, just assign.
	// If id exists, we append.
	// O(K) update: reconcile stale keys with the new set to prevent phantom index entries.
	if existing, ok := i.forward[id]; ok {
		// 1. Calculate Stale Keys (Present in existing, NOT in newKeys)
		for _, ek := range existing {
			found := false
			for _, nk := range newKeys {
				if ek == nk {
					found = true
					break
				}
			}
			if !found {
				// Remove stale key from bitmap
				if bm, exists := i.bitmaps[ek]; exists {
					bm.Remove(id)
				}
			}
		}

		// 2. Update Forward Index to EXACTLY newKeys (Full update semantics)
		// We trust newKeys represents the complete current state of indexable fields.
		i.forward[id] = newKeys
	} else {
		i.forward[id] = newKeys
	}
}

// Remove clears the node ID from all indexes.
// optimized to O(K) using the forward index.
func (i *Indexer) Remove(id uint32) {
	i.mu.Lock()
	defer i.mu.Unlock()

	keys, ok := i.forward[id]
	if !ok {
		return // Not indexed
	}

	for _, key := range keys {
		if bm, exists := i.bitmaps[key]; exists {
			bm.Remove(id)
			// Optional: Garbage collect empty bitmaps?
			// if bm.IsEmpty() { delete(i.bitmaps, key) }
		}
	}

	// Clean up forward index
	delete(i.forward, id)
}

// Query returns a bitmap of node IDs that match the given field and value.
// Returns nil/empty bitmap if no match.
func (i *Indexer) Query(field, value string) *roaring.Bitmap {
	i.mu.RLock()
	defer i.mu.RUnlock()

	key := field + ":" + strings.ToLower(value)
	if bm, ok := i.bitmaps[key]; ok {
		return bm.Clone() // Return clone to prevent race conditions
	}
	return roaring.New()
}

// Keys returns all indexed keys (for debugging).
func (i *Indexer) Keys() []string {
	i.mu.RLock()
	defer i.mu.RUnlock()
	keys := make([]string, 0, len(i.bitmaps))
	for k := range i.bitmaps {
		keys = append(keys, k)
	}
	return keys
}
