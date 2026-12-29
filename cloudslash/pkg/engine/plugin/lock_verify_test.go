// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package plugin

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	sdkmanifest "github.com/wearedevilabs/cloudslash-plugin-sdk/manifest"
	pb "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
)

func TestVerifyPluginBinary_RegistryLockIntegrity(t *testing.T) {
	t.Setenv("CLOUDSLASH_REGISTRY_PUBLIC_KEY", "")

	dir := t.TempDir()
	binPath := filepath.Join(dir, "cloudslash-plugin-aws")
	binData := []byte("fake-aws-plugin-binary-bytes")
	if err := os.WriteFile(binPath, binData, 0o755); err != nil {
		t.Fatal(err)
	}

	binSum := sha256.Sum256(binData)
	binHex := hex.EncodeToString(binSum[:])

	m := &sdkmanifest.Manifest{
		SchemaVersion: 2,
		Name:          "aws",
		Version:       "2.2.0",
		Type:          "provider",
		Description:   "AWS provider plugin",
		Entrypoints: &sdkmanifest.Entrypoints{
			Binary: &sdkmanifest.BinaryEntrypoint{
				Command:  "cloudslash-plugin-aws",
				Protocol: sdkmanifest.ProtocolGoPlugin,
			},
		},
		Assets: []sdkmanifest.Asset{{Platform: "darwin/arm64", URL: "https://example.invalid/aws", SHA256: binHex}},
	}
	manifestPath := filepath.Join(dir, "plugin.json")
	if err := sdkmanifest.WriteFile(manifestPath, m); err != nil {
		t.Fatal(err)
	}
	manifestBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	manSum := sha256.Sum256(manifestBytes)

	lock := installLockRecord{
		Name:           "aws",
		Version:        "2.2.0",
		AssetSHA256:    binHex,
		ManifestSHA256: hex.EncodeToString(manSum[:]),
	}
	lockBytes, _ := json.Marshal(lock)
	if err := os.WriteFile(filepath.Join(dir, ".lock.json"), lockBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	// Valid registry lockfile -> passes verification cleanly without --allow-unsigned
	if err := VerifyPluginBinary(binPath); err != nil {
		t.Fatalf("VerifyPluginBinary rejected intact lock-verified plugin: %v", err)
	}

	// Tampering with the binary MUST fail verification immediately
	if err := os.WriteFile(binPath, []byte("tampered-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := VerifyPluginBinary(binPath); err == nil {
		t.Fatal("VerifyPluginBinary accepted a tampered binary!")
	}
}

func TestNegotiate_WildcardVersionMatchesNewerRuntime(t *testing.T) {
	neg := NewCapabilityNegotiator("aws")
	manifestCaps := []Capability{{Name: "discovery", Version: "*"}}
	runtimeCaps := []*pb.Capability{{Name: "discovery", Version: "2.2.0", Available: true}}

	res, err := neg.Negotiate(manifestCaps, runtimeCaps)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Successful {
		t.Fatalf("expected wildcard negotiation to succeed, got errors: %v", res.Errors)
	}
	if len(res.MatchedCapabilities) != 1 || res.MatchedCapabilities[0].Version != "2.2.0" {
		t.Fatalf("unexpected matched capabilities: %+v", res.MatchedCapabilities)
	}
}
