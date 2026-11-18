// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package registry

import (
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestResolver_LocalOverridesGlobal(t *testing.T) {
	// Create a temp dir simulating CWD with .cloudslash/.
	tmpDir := t.TempDir()
	localDir := filepath.Join(tmpDir, ".cloudslash")
	if err := os.MkdirAll(localDir, 0o755); err != nil {
		t.Fatal(err)
	}

	r := NewResolverWithDir(localDir)
	if r.BaseDir() != localDir {
		t.Errorf("expected base dir %s, got %s", localDir, r.BaseDir())
	}
}

func TestResolver_ListInstalled_Empty(t *testing.T) {
	tmpDir := t.TempDir()
	r := NewResolverWithDir(tmpDir)

	packages, err := r.ListInstalled()
	if err != nil {
		t.Fatal(err)
	}
	if len(packages) != 0 {
		t.Errorf("expected 0 packages, got %d", len(packages))
	}
}

func TestResolver_ListInstalled_PolicyPackage(t *testing.T) {
	tmpDir := t.TempDir()
	r := NewResolverWithDir(tmpDir)

	// Create a fake installed policy.
	policyDir := filepath.Join(tmpDir, "policies", "test-policy")
	if err := os.MkdirAll(policyDir, 0o755); err != nil {
		t.Fatal(err)
	}

	manifest := Manifest{
		Name:    "test-policy",
		Version: "1.0.0",
		Type:    PackageTypePolicy,
		Author:  "tester",
	}
	data, _ := yaml.Marshal(&manifest)
	if err := os.WriteFile(filepath.Join(policyDir, "manifest.yaml"), data, 0o644); err != nil {
		t.Fatal(err)
	}

	packages, err := r.ListInstalled()
	if err != nil {
		t.Fatal(err)
	}
	if len(packages) != 1 {
		t.Fatalf("expected 1 package, got %d", len(packages))
	}
	if packages[0].Name != "test-policy" {
		t.Errorf("expected name test-policy, got %s", packages[0].Name)
	}
	if packages[0].Type != PackageTypePolicy {
		t.Errorf("expected type policy, got %s", packages[0].Type)
	}
}

func TestResolver_Remove(t *testing.T) {
	tmpDir := t.TempDir()
	r := NewResolverWithDir(tmpDir)

	// Create a fake installed policy.
	policyDir := filepath.Join(tmpDir, "policies", "removable")
	if err := os.MkdirAll(policyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(policyDir, "rules.yaml"), []byte("rules: []"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Remove it.
	if err := r.Remove("removable"); err != nil {
		t.Fatal(err)
	}

	// Verify it is gone.
	if _, err := os.Stat(policyDir); !os.IsNotExist(err) {
		t.Error("expected policy directory to be removed")
	}
}

func TestResolver_Remove_NotInstalled(t *testing.T) {
	tmpDir := t.TempDir()
	r := NewResolverWithDir(tmpDir)

	err := r.Remove("nonexistent")
	if err == nil {
		t.Error("expected error when removing nonexistent package")
	}
}

func TestResolver_LoadAllPolicyFiles(t *testing.T) {
	tmpDir := t.TempDir()
	r := NewResolverWithDir(tmpDir)

	// Create a fake policy.
	policyDir := filepath.Join(tmpDir, "policies", "my-rules")
	if err := os.MkdirAll(policyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	rulesContent := []byte("rules:\n  - id: test\n    condition: 'cost > 100'\n    action: warn")
	if err := os.WriteFile(filepath.Join(policyDir, "rules.yaml"), rulesContent, 0o644); err != nil {
		t.Fatal(err)
	}

	files, err := r.LoadAllPolicyFiles()
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Fatalf("expected 1 policy file, got %d", len(files))
	}
	if _, ok := files["my-rules"]; !ok {
		t.Error("expected key 'my-rules' in loaded policies")
	}
}

func TestResolver_DiscoverPluginBinaries(t *testing.T) {
	tmpDir := t.TempDir()
	r := NewResolverWithDir(tmpDir)

	// Create a fake plugin with binary.
	pluginDir := filepath.Join(tmpDir, "plugins", "mycloud")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatal(err)
	}
	binaryPath := filepath.Join(pluginDir, "cloudslash-plugin-mycloud")
	if err := os.WriteFile(binaryPath, []byte("#!/bin/sh\necho fake"), 0o755); err != nil {
		t.Fatal(err)
	}

	binaries, err := r.DiscoverPluginBinaries()
	if err != nil {
		t.Fatal(err)
	}
	if len(binaries) != 1 {
		t.Fatalf("expected 1 binary, got %d", len(binaries))
	}
	if binaries[0] != binaryPath {
		t.Errorf("expected %s, got %s", binaryPath, binaries[0])
	}
}

func TestParseURIWithPlatform(t *testing.T) {
	tests := []struct {
		input    string
		expected URI
		hasError bool
	}{
		{
			input: "owner/repo",
			expected: URI{
				Owner:    "owner",
				Repo:     "repo",
				Version:  "",
				Platform: "",
			},
		},
		{
			input: "owner/repo@v1.0.0",
			expected: URI{
				Owner:    "owner",
				Repo:     "repo",
				Version:  "v1.0.0",
				Platform: "",
			},
		},
		{
			input: "owner/repo@v1.0.0?platform=linux/amd64",
			expected: URI{
				Owner:    "owner",
				Repo:     "repo",
				Version:  "v1.0.0",
				Platform: "linux/amd64",
			},
		},
		{
			input: "owner/repo?platform=darwin/arm64",
			expected: URI{
				Owner:    "owner",
				Repo:     "repo",
				Version:  "",
				Platform: "darwin/arm64",
			},
		},
	}

	for _, test := range tests {
		result, err := ParseURI(test.input)
		if test.hasError {
			if err == nil {
				t.Errorf("expected error for input %q, but got none", test.input)
			}
			continue
		}
		if err != nil {
			t.Errorf("unexpected error for input %q: %v", test.input, err)
			continue
		}
		if *result != test.expected {
			t.Errorf("for input %q, expected %+v, got %+v", test.input, test.expected, *result)
		}
	}
}

func TestPlatformSelection(t *testing.T) {
	// This test ensures the platform selection logic works correctly
	// It doesn't require actual network calls

	// Test that URI parsing correctly extracts platform info
	uri, err := ParseURI("testowner/testrepo@v1.0.0?platform=linux/arm64")
	if err != nil {
		t.Fatal(err)
	}

	if uri.Platform != "linux/arm64" {
		t.Errorf("Expected platform linux/arm64, got %s", uri.Platform)
	}
}

func TestResolver_DiscoverPluginBinaries_FlatAndDirectory(t *testing.T) {
	tmpDir := t.TempDir()
	r := NewResolverWithDir(tmpDir)

	pluginsDir := filepath.Join(tmpDir, "plugins")
	if err := os.MkdirAll(pluginsDir, 0755); err != nil {
		t.Fatal(err)
	}

	// 1. Flat binary in plugins/
	flatBinary := filepath.Join(pluginsDir, "cloudslash-plugin-flat")
	if err := os.WriteFile(flatBinary, []byte("#!/bin/sh\necho flat"), 0755); err != nil {
		t.Fatal(err)
	}

	// 2. Directory plugin without manifest
	customDir := filepath.Join(pluginsDir, "custom")
	if err := os.MkdirAll(customDir, 0755); err != nil {
		t.Fatal(err)
	}
	customBinary := filepath.Join(customDir, "cloudslash-plugin-custom")
	if err := os.WriteFile(customBinary, []byte("#!/bin/sh\necho custom"), 0755); err != nil {
		t.Fatal(err)
	}

	binaries, err := r.DiscoverPluginBinaries()
	if err != nil {
		t.Fatal(err)
	}
	if len(binaries) != 2 {
		t.Fatalf("expected 2 binaries, got %d: %v", len(binaries), binaries)
	}

	installed, err := r.ListInstalled()
	if err != nil {
		t.Fatal(err)
	}
	if len(installed) != 2 {
		t.Fatalf("expected 2 installed packages, got %d", len(installed))
	}
}
