// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package permissions

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRenderAWS(t *testing.T) {
	read := []string{"ec2:DescribeInstances", "ec2:DescribeInstances", "s3:GetBucketLocation"}
	mutate := []string{"ec2:TerminateInstances"}

	p := RenderAWS(read, mutate)
	if len(p.Statement) != 2 {
		t.Fatalf("expected 2 statements, got %d", len(p.Statement))
	}

	readStmt := p.Statement[0]
	if readStmt.Sid != "CloudSlashReadOnly" {
		t.Fatalf("unexpected read Sid %q", readStmt.Sid)
	}
	if len(readStmt.Action) != 2 {
		t.Fatalf("expected 2 deduped read actions, got %v", readStmt.Action)
	}

	mutateStmt := p.Statement[1]
	if mutateStmt.Sid != "CloudSlashRemediation" || len(mutateStmt.Action) != 1 {
		t.Fatalf("unexpected mutate statement %+v", mutateStmt)
	}
}

func TestRenderAWSJSON(t *testing.T) {
	b, err := RenderAWSJSON([]string{"ec2:DescribeInstances"}, []string{"rds:DeleteDBInstance"})
	if err != nil {
		t.Fatal(err)
	}
	var p Policy
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatalf("output is not valid JSON: %v", err)
	}
	if p.Version != policyVersion {
		t.Fatalf("unexpected version %q", p.Version)
	}
}

func TestRenderAWSTerraform(t *testing.T) {
	out := RenderAWSTerraform([]string{"ec2:DescribeInstances"}, []string{"rds:DeleteDBInstance"})
	for _, want := range []string{
		"data \"aws_iam_policy_document\" \"cloudslash\" {",
		"\"ec2:DescribeInstances\"",
		"\"rds:DeleteDBInstance\"",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("terraform output missing %q:\n%s", want, out)
		}
	}
}
