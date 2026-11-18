// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package pattern

import (
	"log/slog"

	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

type Matcher struct {
	Signatures []Signature
	Logger     *slog.Logger
}

func NewMatcher(logger *slog.Logger) *Matcher {
	return &Matcher{
		Signatures: KnownSignatures,
		Logger:     logger,
	}
}

// Run executes the pattern matching engine against the graph.
func (m *Matcher) Run(g *graph.Graph) error {
	m.Logger.Info("🎨 Running Isomorphic Pattern Recognition (WL-1)")

	// Group signatures by iterations 'k' to minimize re-hashing
	sigsByK := make(map[int][]Signature)
	for _, sig := range m.Signatures {
		sigsByK[sig.Iterations] = append(sigsByK[sig.Iterations], sig)
	}

	matches := 0

	for k, sigs := range sigsByK {
		// Compute hashes for the whole graph at k hops
		hashes := ComputeHashes(g, k)

		g.Mu.RLock()
		nodes := g.GetNodes()
		g.Mu.RUnlock()

		for n := range nodes {
			// Optimization: Filter by RootType first
			nodeType := n.TypeStr()
			nodeHash, hasHash := hashes[n.GraphID]

			if !hasHash {
				continue
			}

			for _, sig := range sigs {
				if sig.RootType == nodeType {
					if nodeHash == sig.Hash {
						m.Logger.Info("Pattern Detected", "pattern", sig.Name, "crn", n.CRN.String())
						g.MarkWaste(n.CRN, 90) // High confidence for structural match
						matches++
					}
				}
			}
		}
	}

	m.Logger.Info("Pattern Recognition Complete", "matches", matches)
	return nil
}
