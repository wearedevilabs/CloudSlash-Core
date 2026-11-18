package pluginpackage

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
)

func TestBuildRepeatedAndChangedContent(t *testing.T) {
	source := fixture(t)
	first, err := Build(context.Background(), source, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Build(context.Background(), source, "", nil)
	if err != nil || first != second {
		t.Fatalf("repeat: %s %v", second, err)
	}
	path := filepath.Join(source, "policies/review.json")
	raw, _ := os.ReadFile(path)
	if err := os.WriteFile(path, append(raw, ' '), 0600); err != nil {
		t.Fatal(err)
	}
	third, err := Build(context.Background(), source, "", nil)
	if err != nil || third == first {
		t.Fatalf("changed build: %s %v", third, err)
	}
	if _, err := Test(context.Background(), first); err != nil {
		t.Fatal("old build damaged", err)
	}
}

func TestBuildSignsWithoutSeparateCommands(t *testing.T) {
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	output, err := Build(context.Background(), fixture(t), "", key)
	if err != nil {
		t.Fatal(err)
	}
	m, err := loadManifest(output)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := m.SigningBytes()
	sig, _ := base64.StdEncoding.DecodeString(m.Signature)
	if !ed25519.Verify(pub, raw, sig) {
		t.Fatal("invalid signed build")
	}
}

func TestBuildRefusesModifiedOutput(t *testing.T) {
	for _, change := range []string{"tamper", "extra", "symlink"} {
		t.Run(change, func(t *testing.T) {
			source := fixture(t)
			output, err := Build(context.Background(), source, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			switch change {
			case "tamper":
				err = os.WriteFile(filepath.Join(output, "plugin.json"), []byte("changed"), 0600)
			case "extra":
				err = os.WriteFile(filepath.Join(output, "secret"), []byte("preserve me"), 0600)
			case "symlink":
				err = os.Rename(output, output+"-moved")
				if err == nil {
					err = os.Symlink(output+"-moved", output)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Build(context.Background(), source, "", nil); err == nil {
				t.Fatal("accepted modified build output")
			}
		})
	}
}

func TestBuildFailedFixturesLeaveNoDist(t *testing.T) {
	source := fixture(t)
	if err := os.WriteFile(filepath.Join(source, SuiteFile), []byte(`{"schema_version":1,"cases":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(context.Background(), source, "", nil); err == nil {
		t.Fatal("accepted failed fixtures")
	}
	if _, err := os.Stat(filepath.Join(source, "dist")); !os.IsNotExist(err) {
		t.Fatal("created output for failed build")
	}
}
