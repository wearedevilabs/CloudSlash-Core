// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"context"
	"time"
)

// MockDetailRenderer is a test double for DetailRenderer.
type MockDetailRenderer struct {
	MockViewModel ViewModel
	MockActions   []Action
	MockError     error
}

// RenderDetail returns the mock view model.
func (m *MockDetailRenderer) RenderDetail(ctx context.Context, resourceID, resourceType string) (ViewModel, []Action, error) {
	time.Sleep(10 * time.Millisecond) // Simulate small delay
	return m.MockViewModel, m.MockActions, m.MockError
}

// GetActions returns the mock actions.
func (m *MockDetailRenderer) GetActions(ctx context.Context, resourceID, resourceType string) ([]Action, error) {
	return m.MockActions, nil
}

