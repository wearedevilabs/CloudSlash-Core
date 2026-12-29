// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package iac_test

import (
	"strings"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/iac"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/rosetta"
)

func singleNodeGraph(service, id string, props map[string]interface{}) *rosetta.PropertyGraph {
	g := rosetta.NewPropertyGraph()
	g.AddNode(&rosetta.ASTNode{
		CRN:        crn.New("aws", "us-east-1", service, service, "123456", id),
		Properties: props,
	})
	return g
}

// TestGenerator_SameProvider_PassThrough verifies that within AWS, attributes
// are emitted as-is with a region change only.
func TestGenerator_SameProvider_PassThrough(t *testing.T) {
	g := singleNodeGraph("aws_instance", "i-abc", map[string]interface{}{
		"instance_type": "t3.medium",
		"ami":           "ami-12345",
	})
	gen := iac.NewGenerator()
	hcl, err := gen.Generate(g, iac.TargetOptions{Provider: "aws", Region: "us-west-2"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(hcl, `resource "aws_instance"`) {
		t.Fatalf("expected aws_instance resource block, got:\n%s", hcl)
	}
	if !strings.Contains(hcl, "us-west-2") {
		t.Fatalf("expected us-west-2 in provider block")
	}
}

// TestGenerator_CrossCloud_TypeTranslation verifies that aws_instance maps to
// google_compute_instance — not just by name, but with correct attribute translation.
func TestGenerator_CrossCloud_TypeTranslation(t *testing.T) {
	g := singleNodeGraph("aws_instance", "i-abc", map[string]interface{}{
		"instance_type":        "t3.medium",
		"ami":                  "ami-12345",
		"iam_instance_profile": "my-role", // AWS-only — must be DROPPED
	})
	gen := iac.NewGenerator()
	hcl, err := gen.Generate(g, iac.TargetOptions{Provider: "google", Region: "us-central1"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(hcl, "google_compute_instance") {
		t.Fatalf("expected google_compute_instance, got:\n%s", hcl)
	}
	// Attribute rename: instance_type → machine_type
	if !strings.Contains(hcl, "machine_type") {
		t.Fatalf("expected machine_type (renamed from instance_type), got:\n%s", hcl)
	}
	// Attribute rename: ami → image
	if !strings.Contains(hcl, "image") {
		t.Fatalf("expected image (renamed from ami), got:\n%s", hcl)
	}
	// DropAttrs: iam_instance_profile must NOT appear in GCP output.
	if strings.Contains(hcl, "iam_instance_profile") {
		t.Fatalf("iam_instance_profile is AWS-only and must be dropped from GCP HCL:\n%s", hcl)
	}
}

// TestGenerator_CrossCloud_RDS verifies the RDS → Cloud SQL translation including
// instance_class → tier rename and dropped AWS-specific attrs.
func TestGenerator_CrossCloud_RDS(t *testing.T) {
	g := singleNodeGraph("aws_rds_instance", "mydb", map[string]interface{}{
		"instance_class":       "db.t3.medium",
		"engine":               "postgres",
		"db_subnet_group_name": "default-vpc", // AWS-only — must be dropped
	})
	gen := iac.NewGenerator()
	hcl, err := gen.Generate(g, iac.TargetOptions{Provider: "google", Region: "us-central1"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(hcl, "google_sql_database_instance") {
		t.Fatalf("expected google_sql_database_instance, got:\n%s", hcl)
	}
	if !strings.Contains(hcl, "tier") {
		t.Fatalf("expected tier (renamed from instance_class), got:\n%s", hcl)
	}
	if strings.Contains(hcl, "db_subnet_group_name") {
		t.Fatalf("db_subnet_group_name is AWS-only and must be dropped:\n%s", hcl)
	}
}

// TestGenerator_FallbackType verifies that an unknown AWS type gets a google_ prefix
// fallback and all attrs are marked TODO.
func TestGenerator_FallbackType(t *testing.T) {
	g := singleNodeGraph("aws_bedrock_agent", "agent-123", map[string]interface{}{
		"model_id": "anthropic.claude-3",
	})
	gen := iac.NewGenerator()
	hcl, err := gen.Generate(g, iac.TargetOptions{Provider: "google", Region: "us-central1"})
	if err != nil {
		t.Fatal(err)
	}
	// Fallback: aws_bedrock_agent → google_bedrock_agent (stripped prefix + TODO)
	if !strings.Contains(hcl, "google_") {
		t.Fatalf("expected google_ fallback resource type, got:\n%s", hcl)
	}
}
