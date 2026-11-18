// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package graph

import "time"

// MockFactory constructs small graph scenarios for tests.
type MockFactory struct {
	Graph *Graph
}

// NewMockFactory returns a factory backed by a fresh graph.
func NewMockFactory() *MockFactory {
	return &MockFactory{Graph: NewGraph()}
}

// AddInstance seeds a single instance node with the given state and launch age.
func (m *MockFactory) AddInstance(id, state string, launchAge time.Duration) {
	props := map[string]interface{}{
		"State":      state,
		"LaunchTime": time.Now().Add(-launchAge),
	}
	_ = m.Graph.AddNode(MustParse(id), props)
}
