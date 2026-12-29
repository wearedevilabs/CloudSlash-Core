// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"os"
	"path/filepath"
	"testing"

	sdkmanifest "github.com/wearedevilabs/cloudslash-plugin-sdk/manifest"
	"github.com/DrSkyle/cloudslash/v2/pkg/registry"
)

func TestReadSDKPermissionsManifestPreservesPluginNamespaces(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "plugin.json")
	data := []byte(`{
		"schema_version": 2,
		"name": "kubernetes",
		"version": "2.0.0",
		"type": "policy-pack",
		"description": "Kubernetes discovery",
		"capabilities": {"discovery": true},
		"permissions": {
			"kubernetes": {"read": ["get", "list"]},
			"custom-api": {"read": ["resources.read"]}
		},
		"entrypoints": {"policies": "policies/*.cel"}
	}`)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}

	parsed, err := sdkmanifest.Parse(data)
	if err != nil {
		t.Fatalf("canonical plugin.json rejected: %v", err)
	}
	got := readSDKPermissionsManifest(path)
	if got == nil {
		t.Fatal("expected canonical plugin.json to load")
	}
	if parsed.Name != got.Name {
		t.Fatalf("loaded name = %q, parsed name = %q", got.Name, parsed.Name)
	}
	if got.Name != "kubernetes" {
		t.Fatalf("plugin name = %q, want kubernetes", got.Name)
	}
	if got.Permissions["kubernetes"].Read[0] != "get" {
		t.Fatalf("kubernetes permissions = %#v", got.Permissions["kubernetes"])
	}
	if got.Permissions["custom-api"].Read[0] != "resources.read" {
		t.Fatalf("custom-api permissions = %#v", got.Permissions["custom-api"])
	}
}

func TestLegacyPermissionsConversionKeepsProviderBoundaries(t *testing.T) {
	got := legacyPermissions(registry.Permissions{
		AWS: registry.PermissionSet{Read: []string{"ec2:DescribeInstances"}},
		GCP: registry.PermissionSet{Read: []string{"compute.instances.list"}},
	})

	if got["aws"].Read[0] != "ec2:DescribeInstances" {
		t.Fatalf("aws permissions = %#v", got["aws"])
	}
	if got["gcp"].Read[0] != "compute.instances.list" {
		t.Fatalf("gcp permissions = %#v", got["gcp"])
	}
	if len(got["azure"].Read) != 0 {
		t.Fatalf("unexpected azure permissions = %#v", got["azure"])
	}
}

func TestRenderPluginPoliciesDoesNotMergePlugins(t *testing.T) {
	policies := renderPluginPolicies(map[string]permissionDeclaration{
		"aws": {
			Permissions: map[string]sdkmanifest.PermissionSet{
				"aws": {Read: []string{"ec2:DescribeInstances"}},
			},
		},
		"kubernetes": {
			Permissions: map[string]sdkmanifest.PermissionSet{
				"kubernetes": {Read: []string{"get"}},
			},
		},
	})

	if len(policies) != 2 {
		t.Fatalf("policy count = %d, want 2", len(policies))
	}
	if _, ok := policies["aws"].Permissions["kubernetes"]; ok {
		t.Fatal("aws policy inherited kubernetes permissions")
	}
	if _, ok := policies["kubernetes"].Permissions["aws"]; ok {
		t.Fatal("kubernetes policy inherited aws permissions")
	}
}
