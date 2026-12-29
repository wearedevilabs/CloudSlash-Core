// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package integration

import (
	"context"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/crdt"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/quarantine"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/reversibility"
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

// Helper to add an edge between nodes
func addEdge(g *graph.Graph, from, to *graph.Node, edgeType graph.EdgeType) {
	fromID, _ := g.Store.GetNodeID(from.CRN)
	toID, _ := g.Store.GetNodeID(to.CRN)
	g.Store.AddEdge(fromID, graph.Edge{TargetID: toID, Type: edgeType, Weight: 1})
}

func TestScanToRemediateWorkflow_Success(t *testing.T) {
	// Set up the full workflow components
	g := createTestGraph()

	// Create mock components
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

	// Create reversibility solver
	solver := reversibility.NewSolver(g)

	// Create quarantine manager
	qm := &quarantine.QuarantineManager{
		PluginRegistry: mockRegistry,
		Graph:          g,
		Hasher:         mockHasher,
		StateBackend:   mockState,
	}

	// Create a safe-to-quarantine node
	node := createTestNode(g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-123456789", map[string]interface{}{
		"name": "test-instance",
	})

	// Step 1: Scan phase - verify reversibility
	proof, err := solver.VerifyCalculus(context.Background(), node.CRN)
	if err != nil {
		t.Fatalf("Reversibility check failed: %v", err)
	}
	if !proof.Safe {
		t.Fatalf("Expected safe proof, got unsafe: %v", proof.CounterExample)
	}

	// Step 2: Plan phase - no additional planning needed for this simple case

	// Step 3: Remediate phase - quarantine the node
	err = qm.Isolate(context.Background(), node)
	if err != nil {
		t.Fatalf("Quarantine failed: %v", err)
	}

	// Verify the full workflow succeeded
	if mockPlugin.callCount != 1 {
		t.Errorf("Expected plugin to be called once, got %d", mockPlugin.callCount)
	}

	updatedNode := g.Store.GetNode(node.GraphID)
	if updatedNode.Phase != graph.PhaseQuarantined {
		t.Errorf("Expected node phase to be quarantined, got %s", updatedNode.Phase)
	}
}

func TestScanToRemediateWorkflow_UnsafeResource(t *testing.T) {
	// Set up the full workflow components
	g := createTestGraph()

	// Create reversibility solver
	solver := reversibility.NewSolver(g)

	// Create a node with dependencies (unsafe to delete)
	volume := createTestNode(g, "crn:devi:aws:us-east-1:ec2:volume:123456789:vol-123456789", map[string]interface{}{
		"sau_constraints": []string{"dependency_invariance"},
	})
	instance := createTestNode(g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-123456789", nil)
	addEdge(g, instance, volume, "ATTACHED")

	// Step 1: Scan phase - verify reversibility
	proof, err := solver.VerifyCalculus(context.Background(), volume.CRN)
	if err != nil {
		t.Fatalf("Reversibility check failed: %v", err)
	}
	if proof.Safe {
		t.Fatal("Expected unsafe proof for resource with dependencies")
	}

	// In a real workflow, this would stop here or require override
	// For this test, we'll simulate a break glass scenario
	proof, err = solver.CheckDestructionSafety(context.Background(), volume.CRN, []string{"sau:override"})
	if err != nil {
		t.Fatalf("Break glass check failed: %v", err)
	}
	if !proof.Safe {
		t.Fatal("Expected safe proof with break glass override")
	}

	// The workflow would continue with quarantine in a real implementation
}

func TestScanToRemediateWorkflow_QuarantineFailure(t *testing.T) {
	// Set up the full workflow components
	g := createTestGraph()

	// Create mock components with failing plugin
	mockPlugin := &MockPlugin{
		shouldSucceed: false, // Plugin will fail
	}
	mockRegistry := &MockPluginRegistry{
		plugins: map[string]interface{}{
			"aws": mockPlugin,
		},
	}
	mockHasher := &MockHasher{hash: "test-hash"}

	// Create reversibility solver
	solver := reversibility.NewSolver(g)

	// Create quarantine manager
	qm := &quarantine.QuarantineManager{
		PluginRegistry: mockRegistry,
		Graph:          g,
		Hasher:         mockHasher,
	}

	// Create a safe-to-quarantine node
	node := createTestNode(g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-123456789", map[string]interface{}{
		"name": "test-instance",
	})

	// Step 1: Scan phase - verify reversibility
	proof, err := solver.VerifyCalculus(context.Background(), node.CRN)
	if err != nil {
		t.Fatalf("Reversibility check failed: %v", err)
	}
	if !proof.Safe {
		t.Fatalf("Expected safe proof, got unsafe: %v", proof.CounterExample)
	}

	// Step 2: Plan phase - no additional planning needed

	// Step 3: Remediate phase - quarantine should fail
	err = qm.Isolate(context.Background(), node)
	if err == nil {
		t.Fatal("Expected quarantine to fail")
	}

	// Verify the node was not quarantined
	updatedNode := g.Store.GetNode(node.GraphID)
	if updatedNode.Phase == graph.PhaseQuarantined {
		t.Error("Expected node phase to remain unchanged")
	}
}

func TestMultiProviderScenario(t *testing.T) {
	// Set up the full workflow components
	g := createTestGraph()

	// Create mock components for multiple providers
	awsPlugin := &MockPlugin{
		shouldSucceed: true,
		returnData:    map[string]string{"provider": "aws"},
	}
	gcpPlugin := &MockPlugin{
		shouldSucceed: true,
		returnData:    map[string]string{"provider": "gcp"},
	}
	mockRegistry := &MockPluginRegistry{
		plugins: map[string]interface{}{
			"aws": awsPlugin,
			"gcp": gcpPlugin,
		},
	}
	mockHasher := &MockHasher{hash: "test-hash"}
	mockState := NewMockStateBackend()

	// Create reversibility solver
	solver := reversibility.NewSolver(g)

	// Create quarantine manager
	qm := &quarantine.QuarantineManager{
		PluginRegistry: mockRegistry,
		Graph:          g,
		Hasher:         mockHasher,
		StateBackend:   mockState,
	}

	// Create nodes from different providers
	awsNode := createTestNode(g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-123456789", map[string]interface{}{
		"name": "aws-instance",
	})
	gcpNode := createTestNode(g, "crn:devi:gcp:us-central1:compute:instance:project-123:instance-456", map[string]interface{}{
		"name": "gcp-instance",
	})

	// Process AWS node
	proof, err := solver.VerifyCalculus(context.Background(), awsNode.CRN)
	if err != nil {
		t.Fatalf("AWS reversibility check failed: %v", err)
	}
	if !proof.Safe {
		t.Fatalf("Expected AWS node to be safe, got unsafe: %v", proof.CounterExample)
	}

	err = qm.Isolate(context.Background(), awsNode)
	if err != nil {
		t.Fatalf("AWS quarantine failed: %v", err)
	}

	// Process GCP node
	proof, err = solver.VerifyCalculus(context.Background(), gcpNode.CRN)
	if err != nil {
		t.Fatalf("GCP reversibility check failed: %v", err)
	}
	if !proof.Safe {
		t.Fatalf("Expected GCP node to be safe, got unsafe: %v", proof.CounterExample)
	}

	err = qm.Isolate(context.Background(), gcpNode)
	if err != nil {
		t.Fatalf("GCP quarantine failed: %v", err)
	}

	// Verify both plugins were called
	if awsPlugin.callCount != 1 {
		t.Errorf("Expected AWS plugin to be called once, got %d", awsPlugin.callCount)
	}
	if gcpPlugin.callCount != 1 {
		t.Errorf("Expected GCP plugin to be called once, got %d", gcpPlugin.callCount)
	}

	// Verify both nodes were quarantined
	updatedAwsNode := g.Store.GetNode(awsNode.GraphID)
	if updatedAwsNode.Phase != graph.PhaseQuarantined {
		t.Errorf("Expected AWS node phase to be quarantined, got %s", updatedAwsNode.Phase)
	}

	updatedGcpNode := g.Store.GetNode(gcpNode.GraphID)
	if updatedGcpNode.Phase != graph.PhaseQuarantined {
		t.Errorf("Expected GCP node phase to be quarantined, got %s", updatedGcpNode.Phase)
	}
}

func TestErrorRecoveryScenario(t *testing.T) {
	// Set up the full workflow components
	g := createTestGraph()

	// Create mock components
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

	// Create quarantine manager
	qm := &quarantine.QuarantineManager{
		PluginRegistry: mockRegistry,
		Graph:          g,
		Hasher:         mockHasher,
		StateBackend:   mockState,
	}

	// Create a node
	node := createTestNode(g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-123456789", map[string]interface{}{
		"name": "test-instance",
	})

	// Simulate a successful quarantine
	err := qm.Isolate(context.Background(), node)
	if err != nil {
		t.Fatalf("Quarantine failed: %v", err)
	}

	// Verify state was saved
	if mockState.saveCount != 2 { // One for pending, one for completed
		t.Errorf("Expected state to be saved twice, got %d", mockState.saveCount)
	}

	// Simulate recovery by checking pending intents
	pendingIntents, err := mockState.ListPendingIntents(context.Background(), state.IntentTypeAction)
	if err != nil {
		t.Fatalf("ListPendingIntents failed: %v", err)
	}

	// In a real scenario, we'd process pending intents
	// For this test, we just verify the interface works
	_ = pendingIntents
}
