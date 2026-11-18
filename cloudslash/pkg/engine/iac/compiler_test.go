// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package iac

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestApplyPatch(t *testing.T) {
	// Setup temporary file
	content := `
resource "aws_instance" "app_server" {
  ami           = "ami-830c94e3"
  instance_type = "t2.micro"

  tags = {
    Name = "ExampleAppServerInstance"
  }
}
`
	tmpfile, err := os.CreateTemp("", "test.tf")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(tmpfile.Name()) // clean up

	if _, err := tmpfile.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := tmpfile.Close(); err != nil {
		t.Fatal(err)
	}

	// Apply Patch: Change instance_type to "t3.micro"
	patch := Patch{
		ResourceType: "aws_instance",
		ResourceName: "app_server",
		Attribute:    "instance_type",
		NewValue:     "t3.micro",
	}

	err = ApplyPatch(tmpfile.Name(), patch)
	assert.NoError(t, err)

	// Verify content
	updatedContent, err := os.ReadFile(tmpfile.Name())
	assert.NoError(t, err)

	sContent := string(updatedContent)
	assert.Contains(t, sContent, `instance_type = "t3.micro"`)
	assert.Contains(t, sContent, `ami           = "ami-830c94e3"`) // check preservation
}

func TestApplyPatch_Comments(t *testing.T) {
	// Scenario: Attribute has a comment.
	content := `
resource "aws_instance" "foo" {
  instance_type = "t2.micro" # This is important
}
`
	tmpfile, err := os.CreateTemp("", "test_comment.tf")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(tmpfile.Name())

	if _, err := tmpfile.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	tmpfile.Close()

	patch := Patch{
		Operation:    OpModifyAttribute,
		ResourceType: "aws_instance",
		ResourceName: "foo",
		Attribute:    "instance_type",
		NewValue:     "t3.micro",
	}

	err = ApplyPatch(tmpfile.Name(), patch)
	assert.NoError(t, err)

	updatedContent, _ := os.ReadFile(tmpfile.Name())
	sContent := string(updatedContent)

	// Check value update
	assert.Contains(t, sContent, `instance_type = "t3.micro"`)
	// Check comment preservation
	assert.Contains(t, sContent, `# This is important`)
}
