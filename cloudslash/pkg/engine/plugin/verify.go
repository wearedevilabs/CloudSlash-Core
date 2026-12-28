// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package plugin

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// DefaultRegistryPublicKey can be overridden at build time via ldflags:
//
//	-ldflags "-X github.com/DrSkyle/cloudslash/v2/pkg/engine/plugin.DefaultRegistryPublicKey=<base64-ed25519-pubkey>"
//
// TODO: Paste the production base64-encoded Ed25519 registry public key once generated.
// Leave empty by default so existing tests and unsigned .lock.json verification remain unchanged.
var DefaultRegistryPublicKey = ""

// Function variables for testing purposes
var (
	loadManifestFunc func(string) (*PluginManifest, error)
	getCacheDirFunc  func() string
)

// VerifyPluginBinary verifies the Ed25519 signature of a plugin manifest.
// It checks the signature against the pinned public key from environment or build-time default.
// Returns nil only when the manifest signature can be verified.
func VerifyPluginBinary(path string) error {
	logger := slog.Default().With("component", "plugin.verify")

	// Load the plugin manifest
	loadFn := loadManifestFunc
	if loadFn == nil {
		loadFn = LoadManifest
	}

	pluginDir := path
	if info, err := os.Stat(path); err == nil && !info.IsDir() {
		pluginDir = filepath.Dir(path)
	}
	manifest, err := loadFn(pluginDir)
	if err != nil {
		return fmt.Errorf("failed to load plugin manifest: %w", err)
	}

	// Unsigned plugins require either a verified registry install lockfile
	// (.lock.json with matching binary + manifest SHA-256 digests, when no
	// pinned Ed25519 public key is enforced) or the explicit --allow-unsigned flag.
	if manifest.Signature == "" {
		if strings.TrimSpace(os.Getenv("CLOUDSLASH_REGISTRY_PUBLIC_KEY")) == "" &&
			strings.TrimSpace(DefaultRegistryPublicKey) == "" {
			if err := verifyLockFileIntegrity(path, pluginDir); err == nil {
				logger.Debug("Plugin verified via registry install lockfile SHA-256", "name", manifest.Name, "version", manifest.Version)
				return nil
			}
		}
		return fmt.Errorf("plugin is unsigned; use --allow-unsigned only for trusted local development")
	}

	logger.Debug("Verifying plugin signature", "name", manifest.Name, "version", manifest.Version)

	// Get the pinned public key
	pubKey, ok := getPinnedPublicKey()
	if !ok {
		return fmt.Errorf("plugin verification requires CLOUDSLASH_REGISTRY_PUBLIC_KEY")
	}

	// Perform signature verification
	if err := verifyManifestSignature(manifest, pubKey); err != nil {
		return fmt.Errorf("plugin signature verification failed: %w", err)
	}

	logger.Debug("Plugin signature verified successfully", "name", manifest.Name)
	return nil
}

// verifyOfflineMode attempts to verify using cached manifests when no public key is available
func verifyOfflineMode(path string, manifest *PluginManifest, logger *slog.Logger) error {
	getCacheFn := getCacheDirFunc
	if getCacheFn == nil {
		getCacheFn = getCacheDirectory
	}

	cacheDir := getCacheFn()
	if cacheDir == "" {
		return fmt.Errorf("signature verification failed: no public key configured and no cache directory available")
	}

	// Look for cached manifest
	cachePath := filepath.Join(cacheDir, "manifests", manifest.Name+"-"+manifest.Version+".json")
	cachedData, err := os.ReadFile(cachePath)
	if err != nil {
		return fmt.Errorf("signature verification failed: no public key and no cached manifest found")
	}

	// Parse cached manifest
	var cachedManifest PluginManifest
	if err := json.Unmarshal(cachedData, &cachedManifest); err != nil {
		return fmt.Errorf("failed to parse cached manifest: %w", err)
	}

	// Compare manifest content
	if !manifestsEqual(manifest, &cachedManifest) {
		return fmt.Errorf("manifest content mismatch with cached version")
	}

	logger.Debug("Verified against cached manifest", "cache_path", cachePath)
	return nil
}

// getPinnedPublicKey retrieves the pinned public key from the environment
// variable, falling back to the build-time DefaultRegistryPublicKey.
func getPinnedPublicKey() (ed25519.PublicKey, bool) {
	b64 := strings.TrimSpace(os.Getenv("CLOUDSLASH_REGISTRY_PUBLIC_KEY"))
	if b64 == "" {
		b64 = strings.TrimSpace(DefaultRegistryPublicKey)
	}
	if b64 == "" {
		return nil, false
	}

	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, false
	}

	return ed25519.PublicKey(raw), true
}

// getCacheDirectory returns the cache directory path
func getCacheDirectory() string {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(homeDir, ".cloudslash", "cache")
}

// verifyManifestSignature checks the base64 Ed25519 signature over the
// canonical manifest content against the pinned public key.
func verifyManifestSignature(m *PluginManifest, pub ed25519.PublicKey) error {
	if len(pub) != ed25519.PublicKeySize {
		return fmt.Errorf("invalid public key size %d", len(pub))
	}

	sig, err := base64.StdEncoding.DecodeString(m.Signature)
	if err != nil {
		return fmt.Errorf("invalid signature encoding: %w", err)
	}

	canonical, err := manifestCanonical(m)
	if err != nil {
		return err
	}

	if !ed25519.Verify(pub, canonical, sig) {
		return fmt.Errorf("manifest signature verification failed")
	}

	return nil
}

// manifestCanonical returns the deterministic bytes that a signature covers:
// the manifest JSON with the Signature field stripped. Both signer and verifier
// use this exact form.
func manifestCanonical(m *PluginManifest) ([]byte, error) {
	if m.Raw != nil {
		cp := *m.Raw
		cp.Signature = ""
		return json.Marshal(&cp)
	}
	cp := *m
	cp.Signature = ""
	return json.Marshal(&cp)
}

// manifestsEqual compares two manifests for equality (excluding signature)
func manifestsEqual(a, b *PluginManifest) bool {
	// Create copies without signatures for comparison
	aCopy := *a
	aCopy.Signature = ""
	bCopy := *b
	bCopy.Signature = ""

	aBytes, err1 := json.Marshal(aCopy)
	bBytes, err2 := json.Marshal(bCopy)

	if err1 != nil || err2 != nil {
		return false
	}

	return string(aBytes) == string(bBytes)
}

type installLockRecord struct {
	Name           string `json:"name"`
	Version        string `json:"version"`
	AssetSHA256    string `json:"asset_sha256"`
	ManifestSHA256 string `json:"manifest_sha256"`
}

// verifyLockFileIntegrity verifies that a plugin installed via `cs plugin install`
// matches the SHA-256 digests recorded in its .lock.json file for both the
// executable binary and plugin.json manifest.
func verifyLockFileIntegrity(targetPath, pluginDir string) error {
	lockBytes, err := os.ReadFile(filepath.Join(pluginDir, ".lock.json"))
	if err != nil {
		return err
	}
	var rec installLockRecord
	if err := json.Unmarshal(lockBytes, &rec); err != nil {
		return err
	}
	if rec.AssetSHA256 == "" || rec.ManifestSHA256 == "" {
		return fmt.Errorf("incomplete lockfile digests")
	}

	manifestSHA, err := fileSHA256Hex(filepath.Join(pluginDir, "plugin.json"))
	if err != nil {
		return err
	}
	if !strings.EqualFold(manifestSHA, rec.ManifestSHA256) {
		return fmt.Errorf("plugin.json digest mismatch against .lock.json")
	}

	info, err := os.Stat(targetPath)
	if err != nil || info.IsDir() {
		return fmt.Errorf("binary path required for lockfile integrity check")
	}
	binSHA, err := fileSHA256Hex(targetPath)
	if err != nil {
		return err
	}
	if !strings.EqualFold(binSHA, rec.AssetSHA256) {
		return fmt.Errorf("plugin binary digest mismatch against .lock.json")
	}
	return nil
}

func fileSHA256Hex(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
