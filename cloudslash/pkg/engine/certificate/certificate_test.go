// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package certificate

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestLoadOrGenerateCreatesKeypair(t *testing.T) {
	dir := t.TempDir()
	kp, err := LoadOrGenerate(
		filepath.Join(dir, "id_ed25519"),
		filepath.Join(dir, "id_ed25519.pub"),
	)
	if err != nil {
		t.Fatalf("LoadOrGenerate: %v", err)
	}
	if kp == nil {
		t.Fatal("LoadOrGenerate returned a nil keypair")
	}
	if len(kp.Fingerprint) != 16 {
		t.Errorf("Fingerprint length = %d, want 16 (8-byte hex)", len(kp.Fingerprint))
	}
}

func TestLoadOrGenerateIsStableAcrossReloads(t *testing.T) {
	dir := t.TempDir()
	priv := filepath.Join(dir, "id_ed25519")
	pub := filepath.Join(dir, "id_ed25519.pub")

	first, err := LoadOrGenerate(priv, pub)
	if err != nil {
		t.Fatalf("first LoadOrGenerate: %v", err)
	}
	second, err := LoadOrGenerate(priv, pub)
	if err != nil {
		t.Fatalf("second LoadOrGenerate: %v", err)
	}
	if first.Fingerprint != second.Fingerprint {
		t.Errorf("fingerprint changed across reloads: %q vs %q", first.Fingerprint, second.Fingerprint)
	}
}

func TestLoadOrGenerateRecoversFromCorruptKey(t *testing.T) {
	dir := t.TempDir()
	priv := filepath.Join(dir, "id_ed25519")
	pub := filepath.Join(dir, "id_ed25519.pub")

	if err := os.WriteFile(priv, []byte("this is not a PEM key"), 0o600); err != nil {
		t.Fatalf("write corrupt key: %v", err)
	}

	kp, err := LoadOrGenerate(priv, pub)
	if err != nil {
		t.Fatalf("LoadOrGenerate should regenerate from a corrupt key, got: %v", err)
	}
	if len(kp.Fingerprint) != 16 {
		t.Errorf("recovered keypair fingerprint length = %d, want 16", len(kp.Fingerprint))
	}
}

func TestWritesKeysWithSecurePermissions(t *testing.T) {
	dir := t.TempDir()
	priv := filepath.Join(dir, "keys", "id_ed25519")
	pub := filepath.Join(dir, "keys", "id_ed25519.pub")

	if _, err := LoadOrGenerate(priv, pub); err != nil {
		t.Fatalf("LoadOrGenerate: %v", err)
	}

	if runtime.GOOS == "windows" {
		t.Skip("Windows has no Unix permission bits; access is governed by the profile ACL")
	}
	fi, err := os.Stat(priv)
	if err != nil {
		t.Fatalf("stat private key: %v", err)
	}
	if got := fi.Mode().Perm(); got != 0o600 {
		t.Errorf("private key perms = %o, want 600", got)
	}

	dfi, err := os.Stat(filepath.Dir(priv))
	if err != nil {
		t.Fatalf("stat key dir: %v", err)
	}
	if got := dfi.Mode().Perm(); got != 0o700 {
		t.Errorf("key dir perms = %o, want 700", got)
	}
}
