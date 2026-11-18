// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package registry

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

// verifyBinaryChecksum verifies that the file at path matches the expected
// sha256 hex digest. It returns an error on any mismatch so the installer can
// refuse to place an unverified binary on disk.
func verifyBinaryChecksum(path, wantHex string) error {
	wantHex = strings.ToLower(strings.TrimSpace(wantHex))
	if _, err := hex.DecodeString(wantHex); err != nil {
		return fmt.Errorf("invalid expected checksum %q: %w", wantHex, err)
	}

	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if got != wantHex {
		return fmt.Errorf("checksum mismatch: got %s want %s", got, wantHex)
	}
	return nil
}

// manifestCanonical returns the deterministic bytes that a signature covers:
// the manifest JSON with the Signature field stripped. Both signer and verifier
// use this exact form.
func manifestCanonical(m *Manifest) ([]byte, error) {
	cp := *m
	cp.Signature = ""
	return json.Marshal(&cp)
}

// VerifyManifestSignature checks the base64 Ed25519 signature over the
// canonical manifest content against the pinned public key.
func VerifyManifestSignature(m *Manifest, sigB64 string, pub ed25519.PublicKey) error {
	if len(pub) != ed25519.PublicKeySize {
		return fmt.Errorf("invalid public key size %d", len(pub))
	}
	sig, err := base64.StdEncoding.DecodeString(sigB64)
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

// PinnedPublicKey returns the registry's pinned Ed25519 public key, if one is
// configured via CLOUDSLASH_REGISTRY_PUBLIC_KEY (base64). The installer can
// stage unsigned local plugins without a key, but the runtime requires either
// this key or the caller's explicit allow-unsigned option before execution.
func PinnedPublicKey() (ed25519.PublicKey, bool) {
	b64 := strings.TrimSpace(os.Getenv("CLOUDSLASH_REGISTRY_PUBLIC_KEY"))
	if b64 == "" {
		return nil, false
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, false
	}
	return ed25519.PublicKey(raw), true
}
