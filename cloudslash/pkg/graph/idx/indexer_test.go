// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package idx

import (
	"testing"
)

func TestIndexer_ForwardIndex(t *testing.T) {
	idx := NewIndexer()

	// 1. Add Node 100 with some traits
	fields := map[string]string{
		"provider": "aws",
		"region":   "us-east-1",
	}
	idx.Add(100, fields)

	// Verify it can be queried
	bm := idx.Query("provider", "aws")
	if !bm.Contains(100) {
		t.Error("Expected 100 in provider:aws")
	}

	// 2. Remove Node 100
	idx.Remove(100)

	// Verify it is gone from indexes
	bm = idx.Query("provider", "aws")
	if bm.Contains(100) {
		t.Error("Expected 100 to be removed from provider:aws")
	}

	bm = idx.Query("region", "us-east-1")
	if bm.Contains(100) {
		t.Error("Expected 100 to be removed from region:us-east-1")
	}

	// 3. Verify Forward Index cleanup (internal check)
	// Since forward is unexported, we can't check it directly from valid test pkg unless we are in same package.
	// We are in 'package idx', so we can check 'idx.forward'.
	if _, ok := idx.forward[100]; ok {
		t.Error("Expected 100 to be removed from forward index")
	}
}

func TestIndexer_UpdateReplace(t *testing.T) {
	idx := NewIndexer()

	// Initial add
	idx.Add(200, map[string]string{"type": "instance", "os": "linux"})

	// Verify Initial
	if !idx.Query("type", "instance").Contains(200) {
		t.Error("Missing type:instance")
	}

	// Update (Remove os, Keep type, Add region)
	idx.Add(200, map[string]string{"type": "instance", "region": "us-east-1"})

	// Verify Phantom Removal
	if idx.Query("os", "linux").Contains(200) {
		t.Error("Phantom trait os:linux persisted")
	}

	// Verify Persistence
	if !idx.Query("type", "instance").Contains(200) {
		t.Error("Lost type:instance")
	}

	// Verify New
	if !idx.Query("region", "us-east-1").Contains(200) {
		t.Error("Missing region:us-east-1")
	}

	// Remove
	idx.Remove(200)

	if idx.Query("type", "instance").Contains(200) {
		t.Error("Failed to remove type:instance")
	}
	if idx.Query("os", "linux").Contains(200) {
		t.Error("Failed to remove os:linux")
	}
	if len(idx.forward) != 0 {
		t.Errorf("Forward index leak: %v", idx.forward)
	}
}
