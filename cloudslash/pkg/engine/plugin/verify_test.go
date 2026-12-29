// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package plugin

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sdkmanifest "github.com/wearedevilabs/cloudslash-plugin-sdk/manifest"
)

// createTestManifest creates a test plugin manifest.
func createTestManifest(tb testing.TB) *PluginManifest {
	tb.Helper()
	return &PluginManifest{
		Name:        "test-plugin",
		Version:     "1.0.0",
		Type:        "provider",
		Author:      "Test Author",
		Description: "A test plugin",
		Tags:        []string{"test", "example"},
		Provider: struct {
			Name    string
			Regions []string
		}{
			Name:    "test-provider",
			Regions: []string{"us-east-1", "eu-west-1"},
		},
		Capabilities: struct {
			Items []Capability
		}{
			Items: []Capability{
				{Name: "discovery", Version: "1.0.0"},
				{Name: "rightsize", Version: "1.0.0"},
			},
		},
		Permissions: map[string]map[string][]string{
			"compute": {
				"read":  {"instances", "images"},
				"write": {"instances"},
			},
		},
	}
}

// signManifest creates a signed version of a manifest.
func signManifest(tb testing.TB, manifest *PluginManifest, privKey ed25519.PrivateKey) {
	tb.Helper()
	canonical, err := manifestCanonical(manifest)
	if err != nil {
		tb.Fatalf("Failed to create canonical manifest: %v", err)
	}
	sig := ed25519.Sign(privKey, canonical)
	manifest.Signature = base64.StdEncoding.EncodeToString(sig)
}

// createTestPluginDir creates a temporary directory with a plugin.json file.
func createTestPluginDir(tb testing.TB, manifest *PluginManifest) string {
	tb.Helper()
	dir := tb.TempDir()

	jsonData, err := json.Marshal(manifest)
	if err != nil {
		tb.Fatalf("Failed to marshal manifest: %v", err)
	}

	manifestPath := filepath.Join(dir, "plugin.json")
	if err := os.WriteFile(manifestPath, jsonData, 0644); err != nil {
		tb.Fatalf("Failed to write manifest: %v", err)
	}

	return dir
}

// mockLoadManifest overrides LoadManifest for testing.
func mockLoadManifest(path string) (*PluginManifest, error) {
	manifestPath := filepath.Join(path, "plugin.json")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, err
	}

	var manifest PluginManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, err
	}

	// Default to discovery if no capabilities declared.
	if len(manifest.Capabilities.Items) == 0 {
		manifest.Capabilities.Items = []Capability{{Name: "discovery", Version: "1.0.0"}}
	}

	return &manifest, nil
}

func TestVerifyPluginBinary_Success(t *testing.T) {
	pubKey, privKey, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("Failed to generate key pair: %v", err)
	}

	manifest := createTestManifest(t)
	signManifest(t, manifest, privKey)

	pluginDir := createTestPluginDir(t, manifest)

	loadManifestFunc = mockLoadManifest
	defer func() { loadManifestFunc = nil }()

	pubKeyB64 := base64.StdEncoding.EncodeToString(pubKey)
	t.Setenv("CLOUDSLASH_REGISTRY_PUBLIC_KEY", pubKeyB64)

	err = VerifyPluginBinary(pluginDir)
	if err != nil {
		t.Errorf("VerifyPluginBinary() = %v, want nil", err)
	}
}

func TestVerifyPluginBinary_BinaryPath(t *testing.T) {
	pubKey, privKey, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	manifest := createTestManifest(t)
	signManifest(t, manifest, privKey)
	pluginDir := createTestPluginDir(t, manifest)
	binaryPath := filepath.Join(pluginDir, "cloudslash-plugin-test")
	if err := os.WriteFile(binaryPath, []byte("binary"), 0o700); err != nil {
		t.Fatal(err)
	}
	loadManifestFunc = mockLoadManifest
	defer func() { loadManifestFunc = nil }()
	t.Setenv("CLOUDSLASH_REGISTRY_PUBLIC_KEY", base64.StdEncoding.EncodeToString(pubKey))
	if err := VerifyPluginBinary(binaryPath); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyPluginBinary_ManifestV2RoundTrip(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	m := sdkmanifest.Manifest{
		SchemaVersion: 2, Name: "demo", Version: "1.0.0", Type: "provider",
		Description: "demo provider", Capabilities: map[string]bool{"discovery": true},
		Entrypoints: &sdkmanifest.Entrypoints{Binary: &sdkmanifest.BinaryEntrypoint{Command: "cloudslash-plugin-demo", Protocol: sdkmanifest.ProtocolGoPlugin}},
		Assets:      []sdkmanifest.Asset{{Platform: "linux/arm64", URL: "https://example.invalid/demo.tar.gz", SHA256: strings.Repeat("a", 64)}},
	}
	canonical, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	m.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, canonical))
	dir := t.TempDir()
	if err := sdkmanifest.WriteFile(filepath.Join(dir, "plugin.json"), &m); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "cloudslash-plugin-demo")
	if err := os.WriteFile(bin, []byte("binary"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLOUDSLASH_REGISTRY_PUBLIC_KEY", base64.StdEncoding.EncodeToString(pub))
	if err := VerifyPluginBinary(bin); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyPluginBinary_LegacyYAMLRoundTrip(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	unsignedYAML := `name: "cloudslash-plugin-demo"
version: "0.1.0"
description: "Demo script plugin"
author: "CloudSlash Contributors"
license: "Apache-2.0"
provider: "demo"
capabilities:
  - "discovery"
settings:
  - key: "api_url"
    description: "API base URL"
    env: "CLOUDSLASH_API_URL"
    required: true
`
	pm, err := parseLegacyYAML([]byte(unsignedYAML))
	if err != nil {
		t.Fatalf("parseLegacyYAML unsigned: %v", err)
	}
	if pm.Signature != "" {
		t.Fatalf("expected empty signature on unsigned YAML, got %q", pm.Signature)
	}
	canonical, err := manifestCanonical(pm)
	if err != nil {
		t.Fatalf("manifestCanonical: %v", err)
	}
	sigB64 := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, canonical))

	signedYAML := unsignedYAML + `signature: "` + sigB64 + `"` + "\n"
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "manifest.yaml")
	if err := os.WriteFile(manifestPath, []byte(signedYAML), 0o644); err != nil {
		t.Fatal(err)
	}

	// Valid YAML signature passes with pinned public key.
	t.Setenv("CLOUDSLASH_REGISTRY_PUBLIC_KEY", base64.StdEncoding.EncodeToString(pub))
	if err := VerifyPluginBinary(dir); err != nil {
		t.Fatalf("VerifyPluginBinary rejected valid signed manifest.yaml: %v", err)
	}

	// Tampering any signed field must fail verification.
	tampered := strings.Replace(signedYAML, "Demo script plugin", "Tampered plugin", 1)
	if err := os.WriteFile(manifestPath, []byte(tampered), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifyPluginBinary(dir); err == nil {
		t.Fatal("VerifyPluginBinary accepted tampered manifest.yaml")
	}

	// Unsigned manifest.yaml still fails closed when no lockfile exists.
	unsignedDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(unsignedDir, "manifest.yaml"), []byte(unsignedYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLOUDSLASH_REGISTRY_PUBLIC_KEY", "")
	if err := VerifyPluginBinary(unsignedDir); err == nil {
		t.Fatal("VerifyPluginBinary accepted unsigned manifest.yaml")
	}
}

func TestVerifyPluginBinary_NoSignatureRejected(t *testing.T) {
	manifest := createTestManifest(t)
	pluginDir := createTestPluginDir(t, manifest)

	loadManifestFunc = mockLoadManifest
	defer func() { loadManifestFunc = nil }()

	t.Setenv("CLOUDSLASH_REGISTRY_PUBLIC_KEY", "")

	err := VerifyPluginBinary(pluginDir)
	if err == nil {
		t.Error("VerifyPluginBinary() accepted an unsigned manifest")
	}
}

func TestVerifyPluginBinary_UnterminatedSignature(t *testing.T) {
	manifest := createTestManifest(t)
	pluginDir := createTestPluginDir(t, manifest)

	loadManifestFunc = mockLoadManifest
	defer func() { loadManifestFunc = nil }()

	pubKey, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("Failed to generate key pair: %v", err)
	}
	pubKeyB64 := base64.StdEncoding.EncodeToString(pubKey)
	t.Setenv("CLOUDSLASH_REGISTRY_PUBLIC_KEY", pubKeyB64)

	err = VerifyPluginBinary(pluginDir)
	if err == nil {
		t.Error("VerifyPluginBinary() = nil, want error")
	}
}

func TestVerifyPluginBinary_InvalidSignature(t *testing.T) {
	pubKey, privKey, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("Failed to generate key pair: %v", err)
	}

	manifest := createTestManifest(t)
	signManifest(t, manifest, privKey)
	manifest.Signature = manifest.Signature[:len(manifest.Signature)-5] + "XXXXX"

	pluginDir := createTestPluginDir(t, manifest)

	loadManifestFunc = mockLoadManifest
	defer func() { loadManifestFunc = nil }()

	pubKeyB64 := base64.StdEncoding.EncodeToString(pubKey)
	t.Setenv("CLOUDSLASH_REGISTRY_PUBLIC_KEY", pubKeyB64)

	err = VerifyPluginBinary(pluginDir)
	if err == nil {
		t.Error("VerifyPluginBinary() = nil, want error")
	}
}

func TestVerifyPluginBinary_CachedManifestWithoutKeyRejected(t *testing.T) {
	_, privKey, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("Failed to generate key pair: %v", err)
	}

	manifest := createTestManifest(t)
	signManifest(t, manifest, privKey)

	pluginDir := createTestPluginDir(t, manifest)

	loadManifestFunc = mockLoadManifest
	defer func() { loadManifestFunc = nil }()

	t.Setenv("CLOUDSLASH_REGISTRY_PUBLIC_KEY", "")

	cacheDir := t.TempDir()
	manifestsDir := filepath.Join(cacheDir, "manifests")
	if err := os.MkdirAll(manifestsDir, 0755); err != nil {
		t.Fatalf("Failed to create manifests directory: %v", err)
	}

	getCacheDirFunc = func() string { return cacheDir }
	defer func() { getCacheDirFunc = nil }()

	cachedManifest := *manifest
	cachedData, err := json.Marshal(&cachedManifest)
	if err != nil {
		t.Fatalf("Failed to marshal cached manifest: %v", err)
	}

	cachePath := filepath.Join(manifestsDir, manifest.Name+"-"+manifest.Version+".json")
	if err := os.WriteFile(cachePath, cachedData, 0644); err != nil {
		t.Fatalf("Failed to write cached manifest: %v", err)
	}

	err = VerifyPluginBinary(pluginDir)
	if err == nil {
		t.Error("VerifyPluginBinary() accepted a cached manifest without a trusted public key")
	}
}

func TestVerifyPluginBinary_CacheMiss(t *testing.T) {
	_, privKey, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("Failed to generate key pair: %v", err)
	}

	manifest := createTestManifest(t)
	signManifest(t, manifest, privKey)

	pluginDir := createTestPluginDir(t, manifest)

	loadManifestFunc = mockLoadManifest
	defer func() { loadManifestFunc = nil }()

	t.Setenv("CLOUDSLASH_REGISTRY_PUBLIC_KEY", "")

	cacheDir := t.TempDir()
	manifestsDir := filepath.Join(cacheDir, "manifests")
	if err := os.MkdirAll(manifestsDir, 0755); err != nil {
		t.Fatalf("Failed to create manifests directory: %v", err)
	}

	getCacheDirFunc = func() string { return cacheDir }
	defer func() { getCacheDirFunc = nil }()

	err = VerifyPluginBinary(pluginDir)
	if err == nil {
		t.Error("VerifyPluginBinary() = nil, want error")
	}
}

func TestManifestCanonical(t *testing.T) {
	manifest := createTestManifest(t)

	_, privKey, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("Failed to generate key pair: %v", err)
	}
	signManifest(t, manifest, privKey)

	canonical, err := manifestCanonical(manifest)
	if err != nil {
		t.Fatalf("manifestCanonical() error = %v", err)
	}
	if string(canonical) == "" {
		t.Error("manifestCanonical() = empty, want non-empty")
	}

	canonical2, err := manifestCanonical(manifest)
	if err != nil {
		t.Fatalf("manifestCanonical() error = %v", err)
	}
	if string(canonical) != string(canonical2) {
		t.Error("manifestCanonical() is not deterministic")
	}
}

func TestPinnedPublicKey(t *testing.T) {
	pubKey, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("Failed to generate key pair: %v", err)
	}

	pubKeyB64 := base64.StdEncoding.EncodeToString(pubKey)

	t.Setenv("CLOUDSLASH_REGISTRY_PUBLIC_KEY", pubKeyB64)
	key, ok := getPinnedPublicKey()
	if !ok {
		t.Error("getPinnedPublicKey() = false, want true")
	}
	if string(key) != string(pubKey) {
		t.Error("getPinnedPublicKey() returned wrong key")
	}

	t.Setenv("CLOUDSLASH_REGISTRY_PUBLIC_KEY", "")
	_, ok = getPinnedPublicKey()
	if ok {
		t.Error("getPinnedPublicKey() = true, want false")
	}

	t.Setenv("CLOUDSLASH_REGISTRY_PUBLIC_KEY", "invalid-base64!!!")
	_, ok = getPinnedPublicKey()
	if ok {
		t.Error("getPinnedPublicKey() = true, want false for invalid base64")
	}

	invalidKey := make([]byte, 10)
	invalidKeyB64 := base64.StdEncoding.EncodeToString(invalidKey)
	t.Setenv("CLOUDSLASH_REGISTRY_PUBLIC_KEY", invalidKeyB64)
	_, ok = getPinnedPublicKey()
	if ok {
		t.Error("getPinnedPublicKey() = true, want false for wrong key size")
	}
}

func TestPinnedPublicKey_DefaultFallback(t *testing.T) {
	origDefault := DefaultRegistryPublicKey
	t.Cleanup(func() { DefaultRegistryPublicKey = origDefault })

	envPub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	defaultPub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}

	envB64 := base64.StdEncoding.EncodeToString(envPub)
	defaultB64 := base64.StdEncoding.EncodeToString(defaultPub)

	// Empty env + empty default returns (nil, false).
	DefaultRegistryPublicKey = ""
	t.Setenv("CLOUDSLASH_REGISTRY_PUBLIC_KEY", "")
	if key, ok := getPinnedPublicKey(); ok || key != nil {
		t.Fatalf("empty env and default: got (%v, %v), want (nil, false)", key, ok)
	}

	// Empty env + valid default returns default key.
	DefaultRegistryPublicKey = defaultB64
	if key, ok := getPinnedPublicKey(); !ok || string(key) != string(defaultPub) {
		t.Fatalf("default fallback failed: ok=%v keyMatch=%v", ok, string(key) == string(defaultPub))
	}

	// Env var overrides default key.
	t.Setenv("CLOUDSLASH_REGISTRY_PUBLIC_KEY", envB64)
	if key, ok := getPinnedPublicKey(); !ok || string(key) != string(envPub) {
		t.Fatalf("env override failed: ok=%v keyMatch=%v", ok, string(key) == string(envPub))
	}

	// Explicit invalid env var must not fall back to default.
	t.Setenv("CLOUDSLASH_REGISTRY_PUBLIC_KEY", "not-valid-base64!!!")
	if key, ok := getPinnedPublicKey(); ok || key != nil {
		t.Fatalf("invalid env should fail closed: got (%v, %v), want (nil, false)", key, ok)
	}
}

func TestGetCacheDirectory(t *testing.T) {
	dir := getCacheDirectory()
	if dir == "" {
		t.Error("getCacheDirectory() = empty, want non-empty")
	}

	homeDir, err := os.UserHomeDir()
	if err != nil {
		t.Skipf("Cannot determine home directory: %v", err)
	}

	if !strings.HasPrefix(dir, homeDir) {
		t.Errorf("getCacheDirectory() = %s, want prefix %s", dir, homeDir)
	}
}

func TestManifestsEqual(t *testing.T) {
	manifest1 := createTestManifest(t)
	manifest2 := createTestManifest(t)

	if !manifestsEqual(manifest1, manifest2) {
		t.Error("manifestsEqual() = false, want true for identical manifests")
	}

	manifest2.Version = "2.0.0"
	if manifestsEqual(manifest1, manifest2) {
		t.Error("manifestsEqual() = true, want false for different manifests")
	}

	manifest3 := createTestManifest(t)
	manifest4 := createTestManifest(t)

	_, privKey, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("Failed to generate key pair: %v", err)
	}
	signManifest(t, manifest3, privKey)
	signManifest(t, manifest4, privKey)
	manifest4.Signature = manifest4.Signature[:len(manifest4.Signature)-5] + "DIFF!"

	if !manifestsEqual(manifest3, manifest4) {
		t.Error("manifestsEqual() = false, want true for manifests with same content but different signatures")
	}
}
