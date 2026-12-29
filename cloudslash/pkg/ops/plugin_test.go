// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package ops

import (
	"os"
	"path/filepath"
	"testing"

	sdkmanifest "github.com/wearedevilabs/cloudslash-plugin-sdk/manifest"
)

func TestIsOutdated(t *testing.T) {
	cases := []struct {
		current, latest string
		want            bool
	}{
		{"1.0.0", "1.0.1", true},
		{"1.0.0", "2.0.0", true},
		{"v2.1.0", "v2.2.0", true},
		{"2.0.0", "2.0.0", false},
		{"2.1.0", "2.0.0", false},
		{"", "", false},
		{"dev", "1.0.0", false}, // non-semver never triggers an update
	}
	for _, c := range cases {
		if got := IsOutdated(c.current, c.latest); got != c.want {
			t.Errorf("IsOutdated(%q, %q) = %v, want %v", c.current, c.latest, got, c.want)
		}
	}
}

// writePluginV2 creates a manifest-v2 plugin install under dir.
func writePluginV2(t *testing.T, dir, name, version, source string) {
	t.Helper()
	pkgDir := filepath.Join(dir, ".cloudslash", "plugins", name)
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	m := &sdkmanifest.Manifest{
		SchemaVersion: sdkmanifest.SchemaVersion,
		Name:          name,
		Version:       version,
		Type:          "provider",
		Description:   "test plugin",
		Source:        source,
		Entrypoints: &sdkmanifest.Entrypoints{
			Binary: &sdkmanifest.BinaryEntrypoint{
				Command:  "cloudslash-plugin-" + name,
				Protocol: sdkmanifest.ProtocolGoPlugin,
			},
		},
		Assets: []sdkmanifest.Asset{{
			Platform: "darwin/arm64",
			URL:      "https://example.com/download",
			SHA256:   "0000000000000000000000000000000000000000000000000000000000000000",
		}},
	}
	if err := sdkmanifest.WriteFile(filepath.Join(pkgDir, "plugin.json"), m); err != nil {
		t.Fatal(err)
	}
}

func TestListInstalledV2(t *testing.T) {
	dir := t.TempDir()
	writePluginV2(t, dir, "aws", "2.1.0", "github:example/cloudslash-plugin-aws")

	// NewResolver prefers a .cloudslash directory in the working directory.
	t.Chdir(dir)

	installed := ListInstalledV2()
	if len(installed) != 1 {
		t.Fatalf("ListInstalledV2() = %d plugins, want 1", len(installed))
	}
	m := installed[0].Manifest
	if m.Name != "aws" || m.Version != "2.1.0" {
		t.Errorf("got %s@%s, want aws@2.1.0", m.Name, m.Version)
	}
	if installed[0].Dir != filepath.Join(dir, ".cloudslash", "plugins", "aws") {
		t.Errorf("unexpected dir %s", installed[0].Dir)
	}
}

func TestListInstalledV2_SkipsLegacy(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, ".cloudslash", "plugins", "legacy-plugin")
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	writePluginV2(t, dir, "aws", "2.1.0", "")

	t.Chdir(dir)

	if got := len(ListInstalledV2()); got != 1 {
		t.Errorf("ListInstalledV2() = %d, want 1 (legacy install skipped)", got)
	}
}

func TestUpdate_NotInstalled(t *testing.T) {
	dir := t.TempDir()
	// An empty local .cloudslash keeps the resolver from falling back to the
	// real home directory.
	if err := os.MkdirAll(filepath.Join(dir, ".cloudslash"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	if _, err := Update("nope"); err == nil {
		t.Error("Update(\"nope\") should error for a plugin that is not installed")
	}
}

func TestUninstall_KindDetection(t *testing.T) {
	dir := t.TempDir()
	writePluginV2(t, dir, "aws", "2.1.0", "")
	policyDir := filepath.Join(dir, ".cloudslash", "policies", "guardrails")
	if err := os.MkdirAll(policyDir, 0o755); err != nil {
		t.Fatal(err)
	}

	t.Chdir(dir)

	kind, err := Uninstall("aws")
	if err != nil || kind != "plugin" {
		t.Fatalf("Uninstall(\"aws\") = %q, %v; want \"plugin\", nil", kind, err)
	}
	kind, err = Uninstall("guardrails")
	if err != nil || kind != "policy" {
		t.Fatalf("Uninstall(\"guardrails\") = %q, %v; want \"policy\", nil", kind, err)
	}
	if _, err := Uninstall("aws"); err == nil {
		t.Error("Uninstall of a removed plugin should error")
	}
}
