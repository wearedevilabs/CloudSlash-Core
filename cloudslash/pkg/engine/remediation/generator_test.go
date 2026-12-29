// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package remediation

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/sebdah/goldie/v2"
	"github.com/stretchr/testify/assert"
)

func testCRNHelper(id, typ string) crn.CRN {
	return crn.CRN{
		Provider: "aws",
		Service:  "test",
		Type:     typ,
		Account:  "test-account",
		ID:       id,
	}
}

func TestGenerateRemediationPlan_Golden(t *testing.T) {
	g := graph.NewGraph()

	// 1. EC2 Instance
	g.AddNode(testCRNHelper("i-inst1", "AWS::EC2::Instance"), map[string]interface{}{})
	// 2. EC2 Volume (Standard)
	g.AddNode(testCRNHelper("vol-del", "AWS::EC2::Volume"), map[string]interface{}{})
	// 3. EC2 Volume (GP2 Modernization)
	g.AddNode(testCRNHelper("vol-gp2", "AWS::EC2::Volume"), map[string]interface{}{"IsGP2": true})
	// 4. RDS
	g.AddNode(testCRNHelper("db-main", "AWS::RDS::DBInstance"), map[string]interface{}{})
	// 5. NAT Gateway
	g.AddNode(testCRNHelper("nat-123", "AWS::EC2::NatGateway"), map[string]interface{}{})
	// 6. EIP
	g.AddNode(testCRNHelper("eipalloc-1", "AWS::EC2::EIP"), map[string]interface{}{})
	// 7. AMI
	g.AddNode(testCRNHelper("ami-old", "AWS::EC2::AMI"), map[string]interface{}{})
	// 8. ELB
	lbARN := "arn:aws:elasticloadbalancing:us-east-1:123456789012:loadbalancer/app/k8s-lb/50dc6c495c0c9188"
	g.AddNode(testCRNHelper(lbARN, "AWS::ElasticLoadBalancingV2::LoadBalancer"), map[string]interface{}{})

	// 9. ECS
	clusterARN := "arn:aws:ecs:us-east-1:123456789012:cluster/test-cluster"
	g.AddNode(testCRNHelper(clusterARN, "AWS::ECS::Cluster"), map[string]interface{}{})

	svcARN := "arn:aws:ecs:us-east-1:123456789012:service/test-cluster/test-service"
	g.AddNode(testCRNHelper(svcARN, "AWS::ECS::Service"), map[string]interface{}{})

	// 10. EKS
	g.AddNode(testCRNHelper("MyEKSCluster", "AWS::EKS::Cluster"), map[string]interface{}{})
	g.AddNode(testCRNHelper("ng-1", "AWS::EKS::NodeGroup"), map[string]interface{}{
		"ClusterName": "MyEKSCluster",
	})
	g.AddNode(testCRNHelper("my-repo", "AWS::ECR::Repository"), map[string]interface{}{})
	g.AddNode(testCRNHelper("my-func", "AWS::Lambda::Function"), map[string]interface{}{})
	g.AddNode(testCRNHelper("/aws/lambda/logs", "AWS::Logs::LogGroup"), map[string]interface{}{})

	// Add noise/justified
	g.AddNode(testCRNHelper("i-good", "AWS::EC2::Instance"), map[string]interface{}{})
	g.AddNode(testCRNHelper("i-bad; rm -rf /", "AWS::EC2::Instance"), map[string]interface{}{})

	g.CloseAndWait()

	// Mark waste (since AddNode doesn't set IsWaste via props easily in the ingestion flow)
	g.MarkWaste(testCRNHelper("i-inst1", "AWS::EC2::Instance"), 90)
	g.MarkWaste(testCRNHelper("vol-del", "AWS::EC2::Volume"), 90)
	g.MarkWaste(testCRNHelper("vol-gp2", "AWS::EC2::Volume"), 90)
	g.MarkWaste(testCRNHelper("db-main", "AWS::RDS::DBInstance"), 90)
	g.MarkWaste(testCRNHelper("nat-123", "AWS::EC2::NatGateway"), 90)
	g.MarkWaste(testCRNHelper("eipalloc-1", "AWS::EC2::EIP"), 90)
	g.MarkWaste(testCRNHelper("ami-old", "AWS::EC2::AMI"), 90)
	g.MarkWaste(testCRNHelper(lbARN, "AWS::ElasticLoadBalancingV2::LoadBalancer"), 90)
	g.MarkWaste(testCRNHelper(clusterARN, "AWS::ECS::Cluster"), 90)
	g.MarkWaste(testCRNHelper(svcARN, "AWS::ECS::Service"), 90)
	g.MarkWaste(testCRNHelper("MyEKSCluster", "AWS::EKS::Cluster"), 90)
	g.MarkWaste(testCRNHelper("ng-1", "AWS::EKS::NodeGroup"), 90)
	g.MarkWaste(testCRNHelper("my-repo", "AWS::ECR::Repository"), 90)
	g.MarkWaste(testCRNHelper("my-func", "AWS::Lambda::Function"), 90)
	g.MarkWaste(testCRNHelper("/aws/lambda/logs", "AWS::Logs::LogGroup"), 90)
	g.MarkWaste(testCRNHelper("i-bad; rm -rf /", "AWS::EC2::Instance"), 90)

	// Run Generator
	tmpDir, err := os.MkdirTemp("", "cloudslash_cov_test")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)

	planPath := filepath.Join(tmpDir, "remediation_plan.json")

	gen := NewGenerator(g, nil)
	if err := gen.GenerateRemediationPlan(planPath); err != nil {
		t.Fatalf("Generation failed: %v", err)
	}

	contentBytes, _ := os.ReadFile(planPath)

	// Normalize timestamps for stable Golden File comparison
	content := string(contentBytes)
	re := regexp.MustCompile(`"generated_at": ".*"`)
	content = re.ReplaceAllString(content, `"generated_at": "2026-01-01T00:00:00Z"`)

	reExpiry := regexp.MustCompile(`"CloudSlash:ExpiryDate": ".*"`)
	content = reExpiry.ReplaceAllString(content, `"CloudSlash:ExpiryDate": "2026-03-04"`)

	// Normalize TombstoneURI for stable Golden File comparison
	reTombstone := regexp.MustCompile(`file://.*?/tombstones/`)
	content = reTombstone.ReplaceAllString(content, `file://.cloudslash/tombstones/`)

	// GOLDIE: Snapshot Testing
	golder := goldie.New(t)
	golder.Assert(t, "remediation_plan", []byte(content))

	// Verify no security bypass (manual check still valuable)
	if strings.Contains(string(contentBytes), "i-good") {
		assert.Fail(t, "Non-waste node was processed!")
	}
}

// TestGenerateBashScript_SecurityInjection ensures malicious IDs are escaped.
func TestGenerateBashScript_SecurityInjection(t *testing.T) {
	g := graph.NewGraph()
	// Malicious ID that attempts to close the quote and inject a command
	// This should be sanitized or handled gracefully
	maliciousID := "i-123'; rm -rf /"
	g.AddNode(testCRNHelper(maliciousID, "AWS::EC2::Instance"), map[string]interface{}{})
	g.CloseAndWait()
	maliciousCRN := crn.CRN{
		Provider: "aws",
		Service:  "ec2", // Guessing service
		Type:     "AWS::EC2::Instance",
		ID:       "i-malicious",
		Account:  "123456789012",
	}
	g.MarkWaste(maliciousCRN, 100)

	tmpDir, _ := os.MkdirTemp("", "security_test")
	defer os.RemoveAll(tmpDir)

	gen := NewGenerator(g, nil)

	// Generate the JSON plan first (in-memory simulation)
	plan := TransactionManifest{
		Version: "1.0",
		Actions: []PlanAction{
			{
				ID:          maliciousID,
				Type:        "AWS::EC2::Instance",
				Operation:   "STOP",
				Description: "Injection Test",
				Parameters: map[string]interface{}{
					"Region": "us-east-1",
					"Tags": map[string]string{
						"CloudSlash:ExpiryDate": "2026-01-01",
					},
				},
			},
		},
	}

	shPath := filepath.Join(tmpDir, "attack_test.sh")
	err := gen.GenerateBashScript(shPath, plan)
	assert.NoError(t, err)

	bytes, _ := os.ReadFile(shPath)
	scriptContent := string(bytes)

	// Verify critical safety: The malicious payload must NOT exist without escaping
	// Raw Injection check:
	if strings.Contains(scriptContent, "--instance-ids i-123'; rm -rf /") {
		t.Fatal("VULNERABILITY DETECTED: Payload injected raw into script.")
	}

	// Verify it contains the escaped version.
	// Bash strong quoting: 'i-123'\''...
	expectedSnippet := `'i-123'\''`
	if !strings.Contains(scriptContent, expectedSnippet) {
		t.Errorf("Script did not contain expected escaping. Got:\n%s", scriptContent)
	}
}
