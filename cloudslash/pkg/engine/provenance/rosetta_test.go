// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package provenance

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/DrSkyle/cloudslash/v2/pkg/providers/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRosettaProtocol_EndToEnd verifies the full flow.
func TestRosettaProtocol_EndToEnd(t *testing.T) {
	// 1. Setup Mock Filesystem
	rootDir := t.TempDir()
	modulesDir := filepath.Join(rootDir, "modules", "storage")
	err := os.MkdirAll(modulesDir, 0755)
	require.NoError(t, err)

	// Create main.tf (root)
	mainTF := `
module "storage" {
  source = "./modules/storage"
}
`
	err = os.WriteFile(filepath.Join(rootDir, "main.tf"), []byte(mainTF), 0644)
	require.NoError(t, err)

	// Create modules/storage/main.tf (child)
	childTF := `
resource "google_compute_disk" "main" {
  name = "test-disk"
}
`
	err = os.WriteFile(filepath.Join(modulesDir, "main.tf"), []byte(childTF), 0644)
	require.NoError(t, err)

	// Initialize real git repo for go-git to traverse
	exec.Command("git", "-C", rootDir, "init").Run()
	exec.Command("git", "-C", rootDir, "config", "user.email", "alice@company.com").Run()
	exec.Command("git", "-C", rootDir, "config", "user.name", "Alice").Run()
	exec.Command("git", "-C", rootDir, "add", ".").Run()
	exec.Command("git", "-C", rootDir, "commit", "-m", "Add storage module").Run()

	// 2. Setup Mock State
	// We construct a state that points to the resource in the module
	// Physical ID: projects/my-proj/disks/test-disk
	// Address: module.storage.google_compute_disk.main[0] (Simulating count/array)
	state := &terraform.TerraformState{
		Resources: []terraform.Resource{
			{
				Module: "module.storage",
				Mode:   "managed",
				Type:   "google_compute_disk",
				Name:   "main",
				Instances: []terraform.Instance{
					{
						Attributes: json.RawMessage(`{"id": "projects/my-proj/disks/test-disk", "self_link": "https://googleapis.com/.../test-disk"}`),
					},
				},
			},
		},
	}

	// 4. Run Identity Engine
	engine := NewEngine(rootDir)
	ctx := context.Background()
	physicalID := "projects/my-proj/disks/test-disk"

	record, err := engine.Attribute(ctx, physicalID, state)
	require.NoError(t, err)
	require.NotNil(t, record)

	// 5. Assertions
	assert.Equal(t, physicalID, record.ResourceID)
	// The address should be preserved (maybe with index if logic dictates, logic says yes if >1 or default)
	// Our `state_bridge` logic: if total > 1, append index. Logic for single instance?
	// `formatAddress` in `state_bridge.go`: if total > 1 return index.
	// In our mock, instances len = 1. So it returns base.
	// But `FindAddressByID` in `engine.go` (existing) returned base[i] if len > 1.
	// Note: I replaced `FindAddressByID` with `state_bridge.FindAddressByPhysicalID`.
	// My `state_bridge.go` implementation:
	// if total > 1 { return fmt.Sprintf("%s[%d]", base, index) }
	// return base
	// So for 1 instance, it returns `module.storage.google_compute_disk.main`.
	assert.Equal(t, "module.storage.google_compute_disk.main", record.TFAddress)

	assert.Equal(t, "main.tf", record.FilePath) // filepath.Base
	assert.Equal(t, "alice@company.com", record.Author)
	// assert.Equal(t, "alice@company.com", record.Email) // Field not in ProvenanceRecord
	// types.go: Author string. No Email field.
	// git_blame.go returns Email but Attribute only populates Author.
	// So check Author.

	// Check line numbers (our regex parser in hcl_parser just finds the block)
	// childTF has 2 empty lines then resource.
	// line 1: empty
	// line 2: resource "google_compute_disk" "main" {
	assert.Equal(t, 2, record.LineStart)
}

func TestAddressNormalizer(t *testing.T) {
	n := NewAddressNormalizer()

	tests := []struct {
		input    string
		expected string
	}{
		{"module.foo[0].bar.baz", "module.foo.bar.baz"},
		{"module.foo[\"key\"].bar.baz", "module.foo.bar.baz"},
		{"aws_instance.main", "aws_instance.main"},
		{"module.deep[1].module.nested[\"x\"].type.name", "module.deep.module.nested.type.name"},
		// Complex case: Escaped quotes in index (which regex fails on)
		{`module.db["prod-\"main\""].aws_instance.foo`, "module.db.aws_instance.foo"},
	}

	for _, tc := range tests {
		got := n.Normalize(tc.input)
		assert.Equal(t, tc.expected, got)
	}
}

func TestAddressParser(t *testing.T) {
	n := NewAddressNormalizer()

	tests := []struct {
		input     string
		wantType  string
		wantName  string
		wantPath  []string
		wantError bool
	}{
		{
			input:    "module.storage.google_compute_disk.main",
			wantType: "google_compute_disk",
			wantName: "main",
			wantPath: []string{"storage"},
		},
		{
			input:    "module.app.module.db.aws_db_instance.primary",
			wantType: "aws_db_instance",
			wantName: "primary",
			wantPath: []string{"app", "db"},
		},
		{
			input:    "aws_s3_bucket.logs",
			wantType: "aws_s3_bucket",
			wantName: "logs",
			wantPath: nil,
		},
		{
			input:     "module.storage.type", // Remainder is "module", missing name -> error
			wantError: true,
		},
	}

	for _, tc := range tests {
		got, err := n.ParseAddress(tc.input)
		if tc.wantError {
			assert.Error(t, err)
		} else {
			assert.NoError(t, err)
			assert.Equal(t, tc.wantType, got.ResourceType)
			assert.Equal(t, tc.wantName, got.ResourceName)
			assert.Equal(t, tc.wantPath, got.ModulePath)
		}
	}
}
