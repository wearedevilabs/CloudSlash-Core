package pluginpackage

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSignDeterministicAndRefusesTampering(t *testing.T) {
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	source := fixture(t)
	a, b := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	for _, output := range []string{a, b} {
		if err := Sign(context.Background(), source, output, key); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"plugin.json", "checksums.txt"} {
		x, _ := os.ReadFile(filepath.Join(a, name))
		y, _ := os.ReadFile(filepath.Join(b, name))
		if !bytes.Equal(x, y) {
			t.Fatal("non-deterministic signed release")
		}
	}
	if err := Sign(context.Background(), source, a, key); err == nil {
		t.Fatal("overwrote release")
	}
	m, err := loadManifest(source)
	if err != nil || m.Signature != "" {
		t.Fatal("source changed")
	}
	path := filepath.Join(source, "policies/review.json")
	raw, _ := os.ReadFile(path)
	if err := os.WriteFile(path, append(raw, ' '), 0600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "bad")
	if err := Sign(context.Background(), source, output, key); err == nil {
		t.Fatal("signed tampered artifact")
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatal("created failed output")
	}
}

func TestSigningKeyValidation(t *testing.T) {
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	raw := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	path := filepath.Join(t.TempDir(), "key.pem")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadSigningKey(path)
	if err != nil || !bytes.Equal(key, got) {
		t.Fatal("key round trip failed", err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadSigningKey(path); err == nil {
			t.Fatal("accepted public-readable key")
		}
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(raw, raw...), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSigningKey(path); err == nil {
		t.Fatal("accepted multiple PEM blocks")
	}
}

func TestSignCancellationAndInvalidKey(t *testing.T) {
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	source := fixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	output := filepath.Join(t.TempDir(), "release")
	if err := Sign(ctx, source, output, key); err == nil {
		t.Fatal("ignored cancellation")
	}
	if err := Sign(context.Background(), source, output, nil); err == nil {
		t.Fatal("accepted invalid key")
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatal("created failed output")
	}
}
