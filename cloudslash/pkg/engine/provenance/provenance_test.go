// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package provenance

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestProvenanceFlow(t *testing.T) {
	// Setup Temp Dir
	dir, err := os.MkdirTemp("", "cloudslash-prov-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(dir)

	// Initialize Git Environment.
	runCmd(t, dir, "git", "init")
	runCmd(t, dir, "git", "config", "user.email", "jdoe@example.com")
	runCmd(t, dir, "git", "config", "user.name", "Jane Doe")

	// Create Terraform File.
	tfContent := `
resource "aws_instance" "test" {
  ami           = "ami-12345678"
  instance_type = "t2.micro"
}
`
	tfPath := filepath.Join(dir, "main.tf")
	os.WriteFile(tfPath, []byte(tfContent), 0644)

	// Commit initial state.
	runCmd(t, dir, "git", "add", "main.tf")
	runCmd(t, dir, "git", "commit", "-m", "Initial commit")

	// Modify Resource to create history.
	// We change line 4 (instance_type)
	newContent := `
resource "aws_instance" "test" {
  ami           = "ami-12345678"
  instance_type = "c5.xlarge"
}
`
	os.WriteFile(tfPath, []byte(newContent), 0644)
	runCmd(t, dir, "git", "add", "main.tf")
	runCmd(t, dir, "git", "commit", "-m", "Resize instance")

	// Verify HCL Parser finds the resource.
	loc, err := FindResourceInDir(dir, "aws_instance", "test")
	if err != nil {
		t.Fatalf("FindResourceInDir failed: %v", err)
	}

	if loc.StartLine != 2 {
		t.Logf("Found resource at lines %d-%d", loc.StartLine, loc.EndLine)
	}

	// Test Git Blame (Mocked)
	// We override execCmdContext to call the TestHelperProcess

	// We blame the instance_type line (line 4)
	blame, err := GetBlame(context.Background(), loc.FilePath, 4, 4)
	if err != nil {
		t.Fatalf("GetBlame failed: %v", err)
	}

	if blame.Author != "jdoe@example.com" {
		t.Errorf("expected author 'jdoe@example.com', got '%s'", blame.Author)
	}
	if blame.Message != "Resize instance" {
		t.Errorf("expected message 'Resize instance', got '%s'", blame.Message)
	}

	t.Logf("Success! Blamed commit: %s by %s", blame.Hash, blame.Author)
}

func runCmd(t *testing.T, dir string, name string, args ...string) {

	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("command %s %v failed: %v\nOutput: %s", name, args, err, out)
	}
}
