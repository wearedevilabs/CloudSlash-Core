// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package reversibility

import (
	"context"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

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

func TestReversibilitySolver_VerifyCalculus_Success(t *testing.T) {
	g := createTestGraph()
	solver := NewSolver(g)

	// Create a node with no constraints
	node := createTestNode(g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-123456789", nil)

	proof, err := solver.VerifyCalculus(context.Background(), node.CRN)
	if err != nil {
		t.Fatalf("VerifyCalculus failed: %v", err)
	}
	if !proof.Safe {
		t.Errorf("Expected safe proof, got unsafe: %v", proof.CounterExample)
	}
}

func TestReversibilitySolver_VerifyCalculus_GlobalNamespaceUnsafe(t *testing.T) {
	g := createTestGraph()
	solver := NewSolver(g)

	// Create an S3 bucket node (globally namespaced)
	node := createTestNode(g, "crn:devi:aws:us-east-1:s3:bucket:123456789:my-bucket", nil)

	// Explicitly set constraints
	node.Properties["sau_constraints"] = []string{"global_namespace"}

	proof, err := solver.VerifyCalculus(context.Background(), node.CRN)
	if err != nil {
		t.Fatalf("VerifyCalculus failed: %v", err)
	}
	if proof.Safe {
		t.Error("Expected unsafe proof for globally namespaced resource")
	}
	if proof.CounterExample != "global_namespace" {
		t.Errorf("Expected counterexample 'global_namespace', got '%s'", proof.CounterExample)
	}
}

func TestReversibilitySolver_VerifyCalculus_DependencyUnsafe(t *testing.T) {
	g := createTestGraph()
	solver := NewSolver(g)

	// Create a volume node
	volume := createTestNode(g, "crn:devi:aws:us-east-1:ec2:volume:123456789:vol-123456789", nil)
	volume.Properties["sau_constraints"] = []string{"dependency_invariance"}

	// Create an instance node that depends on the volume
	instance := createTestNode(g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-123456789", nil)
	addEdge(g, instance, volume, "ATTACHED")

	proof, err := solver.VerifyCalculus(context.Background(), volume.CRN)
	if err != nil {
		t.Fatalf("VerifyCalculus failed: %v", err)
	}
	if proof.Safe {
		t.Error("Expected unsafe proof for resource with dependencies")
	}
	if proof.CounterExample != "dependency_invariance" {
		t.Errorf("Expected counterexample 'dependency_invariance', got '%s'", proof.CounterExample)
	}
}

func TestReversibilitySolver_VerifyCalculus_QuotaUnsafe(t *testing.T) {
	g := createTestGraph()
	solver := NewSolver(g)

	// Create an EIP node (quota sensitive)
	node := createTestNode(g, "crn:devi:aws:us-east-1:ec2:eip:123456789:eipalloc-123456789", nil)
	node.Properties["sau_constraints"] = []string{"quota_reacquisition"}

	proof, err := solver.VerifyCalculus(context.Background(), node.CRN)
	if err != nil {
		t.Fatalf("VerifyCalculus failed: %v", err)
	}
	if proof.Safe {
		t.Error("Expected unsafe proof for quota-sensitive resource")
	}
	if proof.CounterExample != "quota_reacquisition" {
		t.Errorf("Expected counterexample 'quota_reacquisition', got '%s'", proof.CounterExample)
	}
}

func TestReversibilitySolver_VerifyCalculus_DataGravityUnsafe(t *testing.T) {
	g := createTestGraph()
	solver := NewSolver(g)

	// Create an RDS instance with large size and no backup
	node := createTestNode(g, "crn:devi:aws:us-east-1:rds:instance:123456789:mydb", map[string]interface{}{
		"size_bytes": float64(150 * 1024 * 1024 * 1024), // 150GB > 100GB threshold
	})
	node.Properties["sau_constraints"] = []string{"data_gravity"}

	proof, err := solver.VerifyCalculus(context.Background(), node.CRN)
	if err != nil {
		t.Fatalf("VerifyCalculus failed: %v", err)
	}
	if proof.Safe {
		t.Error("Expected unsafe proof for large data resource")
	}
	if proof.CounterExample != "data_gravity" {
		t.Errorf("Expected counterexample 'data_gravity', got '%s'", proof.CounterExample)
	}
}

func TestReversibilitySolver_VerifyCalculus_DataGravityWithBackup(t *testing.T) {
	g := createTestGraph()
	solver := NewSolver(g)

	// Create an RDS instance with backup confirmation
	node := createTestNode(g, "crn:devi:aws:us-east-1:rds:instance:123456789:mydb", map[string]interface{}{
		"has_backup": true,
	})
	node.Properties["sau_constraints"] = []string{"data_gravity"}

	proof, err := solver.VerifyCalculus(context.Background(), node.CRN)
	if err != nil {
		t.Fatalf("VerifyCalculus failed: %v", err)
	}
	if !proof.Safe {
		t.Errorf("Expected safe proof for backed-up data resource, got: %s", proof.CounterExample)
	}
}

func TestReversibilitySolver_VerifyCalculus_UnknownConstraint(t *testing.T) {
	g := createTestGraph()
	solver := NewSolver(g)

	// Create a node with unknown constraint
	node := createTestNode(g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-123456789", nil)
	node.Properties["sau_constraints"] = []string{"unknown_constraint"}

	proof, err := solver.VerifyCalculus(context.Background(), node.CRN)
	if err != nil {
		t.Fatalf("VerifyCalculus failed: %v", err)
	}
	if proof.Safe {
		t.Error("Expected unsafe proof for unknown constraint")
	}
	if proof.CounterExample != `unknown constraint: "unknown_constraint"` {
		t.Errorf("Expected counterexample for unknown constraint, got '%s'", proof.CounterExample)
	}
}

func TestReversibilitySolver_CheckDestructionSafety_BreakGlass(t *testing.T) {
	g := createTestGraph()
	solver := NewSolver(g)

	// Create a volume node with dependency
	volume := createTestNode(g, "crn:devi:aws:us-east-1:ec2:volume:123456789:vol-123456789", nil)
	instance := createTestNode(g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-123456789", nil)
	addEdge(g, instance, volume, "ATTACHED")

	labels := []string{"sau:override"}
	proof, err := solver.CheckDestructionSafety(context.Background(), volume.CRN, labels)
	if err != nil {
		t.Fatalf("CheckDestructionSafety failed: %v", err)
	}
	if !proof.Safe {
		t.Error("Expected safe proof with break glass override")
	}
	if len(proof.Warnings) == 0 {
		t.Error("Expected warning for break glass override")
	}
	if len(proof.BlastRadius) != 1 {
		t.Errorf("Expected blast radius with 1 dependent, got %d", len(proof.BlastRadius))
	}
}

func TestGlobalNamespaceConstraint_Check(t *testing.T) {
	constraint := GlobalNamespaceConstraint{}

	g := createTestGraph()

	// Test with explicit global namespace flag
	node1 := createTestNode(g, "crn:devi:aws:us-east-1:s3:bucket:123456789:my-bucket", map[string]interface{}{
		"global_namespace": true,
	})
	safe, err := constraint.Check(g, node1)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if safe {
		t.Error("Expected unsafe for explicitly global namespace resource")
	}

	// Test with S3 bucket (inferred)
	node2 := createTestNode(g, "crn:devi:aws:us-east-1:s3:bucket:123456789:my-bucket", nil)
	safe, err = constraint.Check(g, node2)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if safe {
		t.Error("Expected unsafe for S3 bucket")
	}

	// Test with regular instance
	node3 := createTestNode(g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-123456789", nil)
	safe, err = constraint.Check(g, node3)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if !safe {
		t.Error("Expected safe for regular instance")
	}
}

func TestDependencyConstraint_Check(t *testing.T) {
	constraint := DependencyConstraint{}
	g := createTestGraph()

	// Test with no dependencies
	node1 := createTestNode(g, "crn:devi:aws:us-east-1:ec2:volume:123456789:vol-123456789", nil)
	safe, err := constraint.Check(g, node1)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if !safe {
		t.Error("Expected safe for node with no dependencies")
	}

	// Test with active dependency
	volume := createTestNode(g, "crn:devi:aws:us-east-1:ec2:volume:123456789:vol-123456789", nil)
	instance := createTestNode(g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-123456789", nil)
	addEdge(g, instance, volume, "ATTACHED")

	safe, err = constraint.Check(g, volume)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if safe {
		t.Error("Expected unsafe for node with active dependencies")
	}
}

func TestQuotaConstraint_Check(t *testing.T) {
	constraint := QuotaConstraint{}
	g := createTestGraph()

	// Test with explicit quota sensitivity
	node1 := createTestNode(g, "crn:devi:aws:us-east-1:ec2:eip:123456789:eipalloc-123456789", map[string]interface{}{
		"quota_sensitive": true,
	})
	safe, err := constraint.Check(g, node1)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if safe {
		t.Error("Expected unsafe for explicitly quota-sensitive resource")
	}

	// Test with EIP (inferred)
	node2 := createTestNode(g, "crn:devi:aws:us-east-1:ec2:eip:123456789:eipalloc-123456789", nil)
	safe, err = constraint.Check(g, node2)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if safe {
		t.Error("Expected unsafe for EIP")
	}

	// Test with regular instance
	node3 := createTestNode(g, "crn:devi:aws:us-east-1:ec2:instance:123456789:i-123456789", nil)
	safe, err = constraint.Check(g, node3)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if !safe {
		t.Error("Expected safe for regular instance")
	}
}

func TestDataGravityConstraint_Check(t *testing.T) {
	constraint := DataGravityConstraint{}
	g := createTestGraph()

	// Test with large size
	node1 := createTestNode(g, "crn:devi:aws:us-east-1:ec2:volume:123456789:vol-123456789", map[string]interface{}{
		"size_bytes": float64(150 * 1024 * 1024 * 1024), // 150GB
	})
	safe, err := constraint.Check(g, node1)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if safe {
		t.Error("Expected unsafe for large data resource")
	}

	// Test with RDS and no backup
	node2 := createTestNode(g, "crn:devi:aws:us-east-1:rds:instance:123456789:mydb", nil)
	safe, err = constraint.Check(g, node2)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if safe {
		t.Error("Expected unsafe for RDS without backup")
	}

	// Test with RDS and backup
	node3 := createTestNode(g, "crn:devi:aws:us-east-1:rds:instance:123456789:mydb", map[string]interface{}{
		"has_backup": true,
	})
	safe, err = constraint.Check(g, node3)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if !safe {
		t.Error("Expected safe for RDS with backup")
	}

	// Test with small size
	node4 := createTestNode(g, "crn:devi:aws:us-east-1:ec2:volume:123456789:vol-123456789", map[string]interface{}{
		"size_bytes": float64(50 * 1024 * 1024 * 1024), // 50GB
	})
	safe, err = constraint.Check(g, node4)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if !safe {
		t.Error("Expected safe for small data resource")
	}
}

func TestVerifyAcyclicUnwindPlan_ReverseTopologicalOrderAndCycleDetection(t *testing.T) {
	g := createTestGraph()
	solver := NewSolver(g)

	// Instance depends on ENI, ENI depends on Subnet (Instance -> ENI -> Subnet).
	// Unwind order must quarantine Instance first, then ENI, then Subnet.
	subnet := createTestNode(g, "crn:devi:aws:us-east-1:vpc:subnet:123:sub-1", nil)
	eni := createTestNode(g, "crn:devi:aws:us-east-1:ec2:eni:123:eni-1", nil)
	inst := createTestNode(g, "crn:devi:aws:us-east-1:ec2:instance:123:i-1", nil)

	addEdge(g, inst, eni, "DEPENDS_ON")
	addEdge(g, eni, subnet, "DEPENDS_ON")

	order, proof := solver.VerifyAcyclicUnwindPlan([]crn.CRN{subnet.CRN, eni.CRN, inst.CRN})
	if !proof.Safe {
		t.Fatalf("expected acyclic unwind plan to be safe, got counterexample: %s", proof.CounterExample)
	}
	if len(order) != 3 || order[0] != inst.CRN || order[1] != eni.CRN || order[2] != subnet.CRN {
		t.Fatalf("unexpected reverse topological unwind order: %v", order)
	}

	// Verify 2-Hop Reachability index on the same graph
	twoHop := g.BuildTwoHopIndex()
	if !twoHop.CanReach(inst.CRN, subnet.CRN) {
		t.Errorf("expected inst -> subnet to be reachable in TwoHopIndex")
	}
	if twoHop.CanReach(subnet.CRN, inst.CRN) {
		t.Errorf("expected subnet -> inst to NOT be reachable in acyclic graph")
	}

	// Introduce cycle (subnet -> inst) and verify deadlock detection
	addEdge(g, subnet, inst, "DEPENDS_ON")
	_, cyclicProof := solver.VerifyAcyclicUnwindPlan([]crn.CRN{subnet.CRN, eni.CRN, inst.CRN})
	if cyclicProof.Safe {
		t.Errorf("expected cyclic dependency deadlock to be rejected")
	}
}

func TestSynthesizeAdjointManifest(t *testing.T) {
	g := createTestGraph()
	solver := NewSolver(g)

	node := createTestNode(g, "crn:devi:aws:us-east-1:ec2:instance:123:i-adjoint", map[string]interface{}{
		"state":         "running",
		"instance_type": "m6i.2xlarge",
	})

	manifest, err := solver.SynthesizeAdjointManifest(node.CRN, map[string]string{
		"state": "stopped",
	})
	if err != nil {
		t.Fatalf("SynthesizeAdjointManifest failed: %v", err)
	}
	if manifest["state"] != "running" {
		t.Errorf("expected adjoint pre-state 'running', got %q", manifest["state"])
	}
}
