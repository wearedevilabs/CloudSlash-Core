package commands

import (
	"crypto/ed25519"
	"encoding/hex"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPluginScaffoldHasValidGoAndFailsBeforeScanImplementation(t *testing.T) {
	dir := t.TempDir()
	if err := renderPluginTemplate("Demo", dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "main.go")
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.AllErrors)
	if err != nil {
		t.Fatalf("generated plugin is not valid Go: %v", err)
	}
	if file.Name.Name != "main" {
		t.Fatalf("generated package = %q", file.Name.Name)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `return fmt.Errorf("demo scan is not implemented")`) {
		t.Fatal("generated scan must fail explicitly until implemented")
	}
	if !strings.Contains(string(data), `GetMetadata(`) || !strings.Contains(string(data), `Name: "discovery"`) {
		t.Fatal("generated plugin must declare its runtime capabilities")
	}
	if !strings.Contains(string(data), `Unwind(`) || !strings.Contains(string(data), `CheckReversibility(`) || !strings.Contains(string(data), `ApplyQuarantine(`) {
		t.Fatal("generated universal plugin must include Unwind and S.A.U. reversibility hooks")
	}
}

func TestPluginScaffoldHyphenatedNameProducesValidGo(t *testing.T) {
	dir := t.TempDir()
	if err := renderPluginTemplate("Acme-cloud", dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "main.go")
	if _, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.AllErrors); err != nil {
		t.Fatalf("hyphenated plugin generated invalid Go: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "type AcmeCloudProvider struct") {
		t.Fatalf("expected PascalCase struct name AcmeCloudProvider, got:\n%s", string(data))
	}
}

func TestSignPayloadEd25519(t *testing.T) {
	seed := bytesRepeat(0x42, ed25519.SeedSize)
	seedHex := hex.EncodeToString(seed)
	payload := []byte("cloudslash-plugin-universalchecksums")

	sigHex, pubHex, err := signPayloadEd25519(seedHex, payload)
	if err != nil {
		t.Fatalf("signPayloadEd25519 failed: %v", err)
	}
	sig, _ := hex.DecodeString(sigHex)
	pub, _ := hex.DecodeString(pubHex)
	if !ed25519.Verify(ed25519.PublicKey(pub), payload, sig) {
		t.Fatal("ed25519 signature verification failed")
	}
}

func bytesRepeat(b byte, n int) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = b
	}
	return out
}
