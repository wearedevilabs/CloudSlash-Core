// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package quarantine

import (
	"context"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/crdt"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/state"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// MockPluginRegistry implements PluginRegistry for testing
type MockPluginRegistry struct {
	plugins map[string]interface{}
}

func (m *MockPluginRegistry) Get(provider string) (interface{}, error) {
	plugin, exists := m.plugins[provider]
	if !exists {
		return nil, &PluginNotFoundError{Provider: provider}
	}
	return plugin, nil
}

type PluginNotFoundError struct {
	Provider string
}

func (e *PluginNotFoundError) Error() string {
	return "plugin not found: " + e.Provider
}

// MockPlugin implements the quarantine plugin interface
type MockPlugin struct {
	shouldSucceed bool
	returnData    map[string]string
	callCount     int
}

func (m *MockPlugin) ApplyQuarantine(ctx context.Context, crn string, properties map[string]string) (bool, map[string]string, error) {
	m.callCount++
	if m.shouldSucceed {
		return true, m.returnData, nil
	}
	return false, nil, &QuarantineError{Message: "quarantine failed"}
}

type QuarantineError struct {
	Message string
}

func (e *QuarantineError) Error() string {
	return e.Message
}

// MockHasher implements the hasher interface
type MockHasher struct {
	hash string
	err  error
}

func (m *MockHasher) ComputeSubgraphHash(g *graph.Graph, rootID crn.CRN) (string, error) {
	return m.hash, m.err
}

// MockStateBackend implements StateBackend for testing
type MockStateBackend struct {
	savedIntents map[string]*crdt.DeltaState
	saveCount    int
	loadCount    int
	listCount    int
}

func NewMockStateBackend() *MockStateBackend {
	return &MockStateBackend{
		savedIntents: make(map[string]*crdt.DeltaState),
	}
}

func (m *MockStateBackend) SaveIntent(ctx context.Context, intentType state.IntentType, id string, state *crdt.DeltaState) error {
	m.saveCount++
	m.savedIntents[id] = state
	return nil
}

func (m *MockStateBackend) LoadIntent(ctx context.Context, intentType state.IntentType, id string) (*crdt.DeltaState, error) {
	m.loadCount++
	state, exists := m.savedIntents[id]
	if !exists {
		return nil, &IntentNotFoundError{ID: id}
	}
	return state, nil
}

func (m *MockStateBackend) ListPendingIntents(ctx context.Context, intentType state.IntentType) (map[string]*crdt.DeltaState, error) {
	m.listCount++
	result := make(map[string]*crdt.DeltaState)
	for id, state := range m.savedIntents {
		// In a real implementation, we'd filter by status
		result[id] = state
	}
	return result, nil
}

func (m *MockStateBackend) DeleteIntent(ctx context.Context, intentType state.IntentType, id string) error {
	delete(m.savedIntents, id)
	return nil
}

func (m *MockStateBackend) Lock(ctx context.Context, resourceID string) (string, error) {
	return "lock-id", nil
}

func (m *MockStateBackend) Unlock(ctx context.Context, resourceID string, lockID string) error {
	return nil
}

func (m *MockStateBackend) Close() error {
	return nil
}

type IntentNotFoundError struct {
	ID string
}

func (e *IntentNotFoundError) Error() string {
	return "intent not found: " + e.ID
}

// Helper to create a test graph
func createTestGraph() *graph.Graph {
	return &graph.Graph{Store: graph.NewUniversalGraph()}
}

// Helper to create a test node
func createTestNode(g *graph.Graph, crnStr string, props map[string]interface{}) *graph.Node {
	c, _ := crn.Parse(crnStr)
	if props == nil {
		props = make(map[string]interface{})
	}
	node := &graph.Node{
		CRN:        c,
		Properties: props,
		RiskScore:  5,
	}
	node.GraphID = g.Store.AddNode(node)
	return node
}

func TestQuarantineManager_Isolate_Success(t *testing.T) {
	g := createTestGraph()
	mockPlugin := &MockPlugin{
		shouldSucceed: true,
		returnData:    map[string]string{"test": "data"},
	}
	mockRegistry := &MockPluginRegistry{
		plugins: map[string]interface{}{
			"aws": mockPlugin,
		},
	}
	mockHasher := &MockHasher{hash: "test-hash"}
	mockState := NewMockStateBackend()

	qm := &QuarantineManager{
		PluginRegistry: mockRegistry,
		Graph:          g,
		Hasher:         mockHasher,
		StateBackend:   mockState,
	}

	node := createTestNode(g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-123456789", map[string]interface{}{
		"name": "test-instance",
	})

	err := qm.Isolate(context.Background(), node)
	if err != nil {
		t.Fatalf("Isolate failed: %v", err)
	}

	// Verify plugin was called
	if mockPlugin.callCount != 1 {
		t.Errorf("Expected plugin to be called once, got %d", mockPlugin.callCount)
	}

	// Verify state backend was used
	if mockState.saveCount != 2 { // One for pending, one for completed
		t.Errorf("Expected state backend to be called twice, got %d", mockState.saveCount)
	}

	// Verify node was updated
	updatedNode := g.Store.GetNode(node.GraphID)
	if updatedNode.Phase != graph.PhaseQuarantined {
		t.Errorf("Expected node phase to be quarantined, got %s", updatedNode.Phase)
	}

	manifest, ok := updatedNode.Properties["sau_manifest"].(Manifest)
	if !ok {
		t.Fatal("Expected sau_manifest property")
	}

	if manifest.WLHash != "test-hash" {
		t.Errorf("Expected WL hash 'test-hash', got '%s'", manifest.WLHash)
	}

	if manifest.RiskScore != 5 {
		t.Errorf("Expected risk score 5, got %d", manifest.RiskScore)
	}
}

func TestQuarantineManager_Isolate_PluginFailure(t *testing.T) {
	g := createTestGraph()
	mockPlugin := &MockPlugin{
		shouldSucceed: false,
	}
	mockRegistry := &MockPluginRegistry{
		plugins: map[string]interface{}{
			"aws": mockPlugin,
		},
	}
	mockHasher := &MockHasher{hash: "test-hash"}

	qm := &QuarantineManager{
		PluginRegistry: mockRegistry,
		Graph:          g,
		Hasher:         mockHasher,
	}

	node := createTestNode(g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-123456789", nil)

	err := qm.Isolate(context.Background(), node)
	if err == nil {
		t.Fatal("Expected Isolate to fail")
	}

	if err.Error() != "protocol failure: quarantine failed" {
		t.Errorf("Expected protocol failure error, got '%s'", err.Error())
	}

	// Verify node was not updated
	updatedNode := g.Store.GetNode(node.GraphID)
	if updatedNode.Phase == graph.PhaseQuarantined {
		t.Error("Expected node phase to remain unchanged")
	}
}

func TestQuarantineManager_Isolate_NoPlugin(t *testing.T) {
	g := createTestGraph()
	mockRegistry := &MockPluginRegistry{
		plugins: make(map[string]interface{}),
	}

	qm := &QuarantineManager{
		PluginRegistry: mockRegistry,
		Graph:          g,
	}

	node := createTestNode(g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-123456789", nil)

	err := qm.Isolate(context.Background(), node)
	if err == nil {
		t.Fatal("Expected Isolate to fail")
	}

	if err.Error() != "no protocols loaded for provider: aws" {
		t.Errorf("Expected no plugin error, got '%s'", err.Error())
	}
}

func TestQuarantineManager_Isolate_HasherError(t *testing.T) {
	g := createTestGraph()
	mockPlugin := &MockPlugin{
		shouldSucceed: true,
	}
	mockRegistry := &MockPluginRegistry{
		plugins: map[string]interface{}{
			"aws": mockPlugin,
		},
	}
	mockHasher := &MockHasher{err: &HashError{Message: "hash computation failed"}}

	qm := &QuarantineManager{
		PluginRegistry: mockRegistry,
		Graph:          g,
		Hasher:         mockHasher,
	}

	node := createTestNode(g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-123456789", nil)

	err := qm.Isolate(context.Background(), node)
	if err == nil {
		t.Fatal("Expected Isolate to fail")
	}

	if err.Error() != "failed to compute wl hash: hash computation failed" {
		t.Errorf("Expected hash error, got '%s'", err.Error())
	}
}

func TestQuarantineManager_Isolate_NoStateBackend(t *testing.T) {
	g := createTestGraph()
	mockPlugin := &MockPlugin{
		shouldSucceed: true,
		returnData:    map[string]string{"test": "data"},
	}
	mockRegistry := &MockPluginRegistry{
		plugins: map[string]interface{}{
			"aws": mockPlugin,
		},
	}
	mockHasher := &MockHasher{hash: "test-hash"}

	// Test with nil StateBackend
	qm := &QuarantineManager{
		PluginRegistry: mockRegistry,
		Graph:          g,
		Hasher:         mockHasher,
		StateBackend:   nil, // No state backend
	}

	node := createTestNode(g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-123456789", map[string]interface{}{
		"name": "test-instance",
	})

	err := qm.Isolate(context.Background(), node)
	if err != nil {
		t.Fatalf("Isolate failed: %v", err)
	}

	// Verify plugin was called
	if mockPlugin.callCount != 1 {
		t.Errorf("Expected plugin to be called once, got %d", mockPlugin.callCount)
	}

	// Verify node was updated
	updatedNode := g.Store.GetNode(node.GraphID)
	if updatedNode.Phase != graph.PhaseQuarantined {
		t.Errorf("Expected node phase to be quarantined, got %s", updatedNode.Phase)
	}
}

func TestSanitizeProperties(t *testing.T) {
	props := map[string]interface{}{
		"string_prop":    "test",
		"bool_prop":      true,
		"int_prop":       42,
		"float_prop":     3.14,
		"slice_prop":     []string{"a", "b", "c"},
		"map_prop":       map[string]interface{}{"key": "value"},
		"nil_prop":       nil,
		"int64_prop":     int64(1234567890),
		"uint64_prop":    uint64(9876543210),
		"float32_prop":   float32(2.71),
		"complex_struct": struct{ Name string }{Name: "test"},
	}

	result := sanitizeProperties(props)

	if result["string_prop"] != "test" {
		t.Errorf("Expected 'test', got '%s'", result["string_prop"])
	}

	if result["bool_prop"] != "true" {
		t.Errorf("Expected 'true', got '%s'", result["bool_prop"])
	}

	if result["int_prop"] != "42" {
		t.Errorf("Expected '42', got '%s'", result["int_prop"])
	}

	if result["float_prop"] != "3.14" {
		t.Errorf("Expected '3.14', got '%s'", result["float_prop"])
	}

	if result["nil_prop"] != "" {
		t.Errorf("Expected empty string, got '%s'", result["nil_prop"])
	}

	// Check that complex types are JSON marshaled
	if result["slice_prop"] == "" {
		t.Error("Expected JSON string for slice prop")
	}

	if result["map_prop"] == "" {
		t.Error("Expected JSON string for map prop")
	}
}

type HashError struct {
	Message string
}

func (e *HashError) Error() string {
	return e.Message
}
