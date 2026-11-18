// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package registry

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerifyBinaryChecksum(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "plugin")
	if err := os.WriteFile(path, []byte("hello world"), 0o644); err != nil {
		t.Fatal(err)
	}

	sum := sha256.Sum256([]byte("hello world"))
	good := hex.EncodeToString(sum[:])

	if err := verifyBinaryChecksum(path, good); err != nil {
		t.Fatalf("expected checksum to verify, got: %v", err)
	}
	if err := verifyBinaryChecksum(path, strings.Repeat("0", 64)); err == nil {
		t.Fatal("expected checksum mismatch to fail")
	}
}

func TestVerifyManifestSignature(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	m := &Manifest{
		Name:      "aws",
		Version:   "1.0.0",
		Type:      PackageTypePlugin,
		Binaries:  map[string]string{"darwin-arm64": "https://example/aws"},
		Checksums: map[string]string{"darwin-arm64": strings.Repeat("a", 64)},
	}

	canonical, err := manifestCanonical(m)
	if err != nil {
		t.Fatal(err)
	}
	sig := ed25519.Sign(priv, canonical)
	m.Signature = base64.StdEncoding.EncodeToString(sig)

	if err := VerifyManifestSignature(m, m.Signature, pub); err != nil {
		t.Fatalf("expected signature to verify, got: %v", err)
	}

	// Tamper with a field: signature must now fail.
	tampered := *m
	tampered.Name = "evil"
	if err := VerifyManifestSignature(&tampered, tampered.Signature, pub); err == nil {
		t.Fatal("expected tampered manifest to fail signature verification")
	}
}

func TestPinnedPublicKey(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLOUDSLASH_REGISTRY_PUBLIC_KEY", base64.StdEncoding.EncodeToString(pub))
	got, ok := PinnedPublicKey()
	if !ok || !ed25519.PublicKey(got).Equal(pub) {
		t.Fatal("expected pinned public key from env")
	}

	t.Setenv("CLOUDSLASH_REGISTRY_PUBLIC_KEY", "not-base64")
	if _, ok := PinnedPublicKey(); ok {
		t.Fatal("expected invalid key to be rejected")
	}
}
