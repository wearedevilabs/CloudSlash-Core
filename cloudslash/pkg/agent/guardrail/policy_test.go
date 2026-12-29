// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package guardrail

import (
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/verify"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

func TestPolicy_EvaluateBlastRadius(t *testing.T) {
	g := graph.NewGraph()

	// Production DB
	n1 := crn.New("aws", "us-east-1", "rds", "aws_rds_cluster", "123", "db-production")
	g.AddNode(n1, map[string]interface{}{"is_production": true})

	// Unused S3
	n2 := crn.New("aws", "us-east-1", "s3", "aws_s3_bucket", "123", "s3-test-trash")
	g.AddNode(n2, map[string]interface{}{"is_production": false})

	g.Sync()
	policy := NewPolicyEvaluator(g)

	// Test 1: Destructive action on production DB should require human approval regardless of blast radius
	action1 := ActionIntention{
		TargetCRN:        n1,
		Action:           "DELETE",
		BlastRadiusScore: 10,
	}
	if decision := policy.Evaluate(action1); decision != RequiresApproval {
		t.Errorf("Expected production DB deletion to RequireApproval, got %v", decision)
	}

	// Test 2: Low impact action on isolated trash
	action2 := ActionIntention{
		TargetCRN:        n2,
		Action:           "DELETE",
		BlastRadiusScore: 10,
	}
	if decision2 := policy.Evaluate(action2); decision2 != AutoExecute {
		t.Errorf("Expected isolated trash deletion to AutoExecute, got %v", decision2)
	}

	// Test 3: High blast radius action requires approval
	action3 := ActionIntention{
		TargetCRN:        n2,
		Action:           "DELETE",
		BlastRadiusScore: 95,
	}
	if decision3 := policy.Evaluate(action3); decision3 != RequiresApproval {
		t.Errorf("Expected high blast radius deletion to RequireApproval, got %v", decision3)
	}
}

func TestPolicy_NetworkAwareReachability(t *testing.T) {
	g := graph.NewGraph()

	// Setup: EC2 -> NAT -> IGW
	ec2CRN, _ := crn.Parse("crn:devi:aws:us-east-1:ec2:aws_instance:123:prod-ec2")
	g.AddNode(ec2CRN, map[string]interface{}{"is_production": true})

	natCRN, _ := crn.Parse("crn:devi:aws:us-east-1:ec2:aws_nat_gateway:123:shared-nat")
	g.AddNode(natCRN, nil)

	igwCRN, _ := crn.Parse("crn:devi:aws:us-east-1:ec2:aws_internet_gateway:123:main-igw")
	g.AddNode(igwCRN, nil)

	// EC2 -> NAT
	g.AddEdge(ec2CRN, natCRN)
	// NAT -> IGW
	g.AddEdge(natCRN, igwCRN)

	g.Sync()
	policy := NewPolicyEvaluator(g)
	proof, err := verify.VerifyReachability(&verify.GraphAdapter{G: g}, ec2CRN.String(), igwCRN.String(), 443)
	if err != nil || !proof.Reachable {
		t.Fatalf("test path not reachable before deletion: proof=%+v err=%v", proof, err)
	}

	// Intention: Delete the NAT Gateway.
	// Since EC2 -> IGW goes through NAT, deleting NAT should break the path.
	// The simulated graph will drop NAT, making `VerifyReachability` return false.
	action := ActionIntention{
		TargetCRN:        natCRN,
		Action:           "DELETE",
		BlastRadiusScore: 10, // Try to bypass on low blast score
	}

	decision := policy.Evaluate(action)
	if decision != RequiresApproval {
		t.Errorf("Expected deleting a NAT in a production path to RequireApproval (Network-Aware Safety), got %v", decision)
	}
}
