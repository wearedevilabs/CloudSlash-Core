// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package swarm

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/remediation"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/reversibility"
	"github.com/stretchr/testify/assert"
)

// MockExecutor is a fake remediation executor for AIMD testing.
type MockExecutor struct {
	mu           sync.Mutex
	FailOnAction string
	Executed     []string
}

func (m *MockExecutor) ExecuteAction(ctx context.Context, action remediation.PlanAction) error {
	if action.ID == m.FailOnAction {
		return assert.AnError
	}
	m.mu.Lock()
	m.Executed = append(m.Executed, action.ID)
	m.mu.Unlock()
	// Simulate API latency
	time.Sleep(10 * time.Millisecond)
	return nil
}

func TestAIMDEngine_Success(t *testing.T) {
	solver := reversibility.NewSolver(nil) // Mock
	mockExec := &MockExecutor{}
	engine := NewAIMDEngine(solver, mockExec)

	// Create 15 actions to see window grow
	var actions []remediation.PlanAction
	for i := 0; i < 15; i++ {
		actions = append(actions, remediation.PlanAction{ID: "act1"})
	}

	err := engine.ExecuteSwarm(context.Background(), actions)
	assert.NoError(t, err)

	// Window should have grown during slow start.
	// Initial: 1 -> 2 -> 4 -> 8 -> 16
	// 1 + 2 + 4 + 8 = 15 actions exact match for 4 loops.
	// After the last loop (8 executed successfully), window doubles to 16.
	assert.Equal(t, 16, engine.CurrentWindow)
	assert.Len(t, mockExec.Executed, 15)
}

func TestAIMDEngine_FailureCollapse(t *testing.T) {
	solver := reversibility.NewSolver(nil)
	mockExec := &MockExecutor{FailOnAction: "poison"}
	engine := NewAIMDEngine(solver, mockExec)

	actions := []remediation.PlanAction{
		{ID: "act1"}, {ID: "act2"}, {ID: "act3"}, {ID: "poison"}, {ID: "act4"},
	}

	err := engine.ExecuteSwarm(context.Background(), actions)
	assert.Error(t, err)

	// cwnd should have collapsed to 1 after hitting poison.
	assert.Equal(t, 1, engine.CurrentWindow)
}
