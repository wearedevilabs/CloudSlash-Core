// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package fingerprint

import (
	"testing"
)

// --- WL Hasher Edge Cases ---

func TestWLHasher_Cycles(t *testing.T) {
	// Scenario: A -> B -> A
	// WL should handle this without hanging.
	g := createTestGraph()
	addNode(g, "crn:t:r:s:t:a:A", "A", nil)
	addNode(g, "crn:t:r:s:t:a:B", "B", nil)
	addEdge(g, "crn:t:r:s:t:a:A", "crn:t:r:s:t:a:B", "Cycle")
	addEdge(g, "crn:t:r:s:t:a:B", "crn:t:r:s:t:a:A", "Cycle")
	g.Sync()

	h := NewWLHasher(g.Store, 3) // Depth > Cycle length
	sig, err := h.Compute()
	if err != nil {
		t.Fatalf("Cycle computation failed: %v", err)
	}
	if len(sig) == 0 {
		t.Error("Empty signature for cyclic graph")
	}
}

func TestWLHasher_SelfLoop(t *testing.T) {
	// Scenario: A -> A
	g := createTestGraph()
	addNode(g, "crn:t:r:s:t:a:Z", "Z", nil)
	addEdge(g, "crn:t:r:s:t:a:Z", "crn:t:r:s:t:a:Z", "Self")
	g.Sync()

	h := NewWLHasher(g.Store, 2)
	sig, err := h.Compute()
	if err != nil {
		t.Fatalf("Self-loop failed: %v", err)
	}

	// Compare with non-loop
	g2 := createTestGraph()
	addNode(g2, "crn:t:r:s:t:a:Z", "Z", nil)
	g2.Sync()
	sig2, _ := NewWLHasher(g2.Store, 2).Compute()

	if sig != sig2 { // Expect EQUALITY now
		t.Error("Self-loop altered hash logic but should have been ignored/safe!")
	}
}
