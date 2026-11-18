// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package heuristics

import (
	"context"
	"sync"

	internalconfig "github.com/DrSkyle/cloudslash/v2/pkg/config"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/pricing"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// ScannerContext holds all dependencies required by heuristics during runtime.
// This allows heuristics to be registered without dependencies, then hydrated at runtime (DI).
// Provider-specific clients (AWS/k8s SDKs) live in the provider plugin's own
// heuristic package, not here — the core framework stays cloud-agnostic.
type ScannerContext struct {
	Config  *internalconfig.Config
	Pricing *pricing.Client
}

// Heuristic interface (renamed/refined from WeightedHeuristic).
// It now accepts ScannerContext for dependency injection.
type Heuristic interface {
	Name() string
	Run(ctx context.Context, g *graph.Graph, sc *ScannerContext) (*HeuristicStats, error)
}

// Registry manages the set of available heuristics.
type Registry struct {
	mu         sync.RWMutex
	heuristics map[string]Heuristic
}

var (
	globalRegistry = &Registry{
		heuristics: make(map[string]Heuristic),
	}
)

// Register adds a heuristic to the global registry.
// This is typically called from init() functions.
func Register(h Heuristic) {
	globalRegistry.mu.Lock()
	defer globalRegistry.mu.Unlock()
	globalRegistry.heuristics[h.Name()] = h
}

// GetAll returns a slice of all registered heuristics.
func GetAll() []Heuristic {
	globalRegistry.mu.RLock()
	defer globalRegistry.mu.RUnlock()

	list := make([]Heuristic, 0, len(globalRegistry.heuristics))
	for _, h := range globalRegistry.heuristics {
		list = append(list, h)
	}
	return list
}
