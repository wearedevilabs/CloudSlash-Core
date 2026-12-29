package pluginpackage

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/manifest"
)

func fixture(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "author")
	if err := CreatePolicy(context.Background(), dir, "community-review", "example/policies"); err != nil {
		t.Fatal(err)
	}
	return dir
}
func TestCreatePackAndReplayIsDeterministic(t *testing.T) {
	source := fixture(t)
	if n, err := Test(context.Background(), source); err != nil || n != 3 {
		t.Fatalf("author fixtures: %d %v", n, err)
	}
	a, b := filepath.Join(t.TempDir(), "release"), filepath.Join(t.TempDir(), "release")
	for _, output := range []string{a, b} {
		if err := Pack(context.Background(), source, output); err != nil {
			t.Fatal(err)
		}
		if n, err := Test(context.Background(), output); err != nil || n != 3 {
			t.Fatalf("release fixtures: %d %v", n, err)
		}
	}
	for _, name := range []string{"plugin.json", "policies/review.json", SuiteFile, "checksums.txt"} {
		left, err := os.ReadFile(filepath.Join(a, name))
		if err != nil {
			t.Fatal(err)
		}
		right, err := os.ReadFile(filepath.Join(b, name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(left, right) {
			t.Fatalf("nondeterministic %s", name)
		}
	}
}
func TestPackRefreshesDigestAndDropsOldSignature(t *testing.T) {
	source := fixture(t)
	m, err := loadManifest(source)
	if err != nil {
		t.Fatal(err)
	}
	oldHash := m.PolicyProfiles[0].SHA256
	m.Signature = "old-signature"
	if err := manifest.WriteFile(filepath.Join(source, "plugin.json"), m); err != nil {
		t.Fatal(err)
	}
	profilePath := filepath.Join(source, "policies", "review.json")
	raw, err := os.ReadFile(profilePath)
	if err != nil {
		t.Fatal(err)
	}
	raw = bytes.Replace(raw, []byte("Review the source observation"), []byte("Review the updated observation"), 1)
	if err := os.WriteFile(profilePath, raw, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Test(context.Background(), source); err == nil {
		t.Fatal("stale manifest digest accepted")
	}
	output := filepath.Join(t.TempDir(), "release")
	if err := Pack(context.Background(), source, output); err != nil {
		t.Fatal(err)
	}
	packed, err := loadManifest(output)
	if err != nil {
		t.Fatal(err)
	}
	if packed.Signature != "" || packed.PolicyProfiles[0].SHA256 == oldHash {
		t.Fatal("stale signature or digest retained")
	}
	original, err := loadManifest(source)
	if err != nil || original.Signature != "old-signature" {
		t.Fatal("packing modified author files")
	}
}
func TestScaffoldAndPackNeverOverwrite(t *testing.T) {
	source := fixture(t)
	before, _ := os.ReadFile(filepath.Join(source, "plugin.json"))
	if err := CreatePolicy(context.Background(), source, "other", "example/other"); err == nil {
		t.Fatal("overwrote author directory")
	}
	if err := Pack(context.Background(), source, source); err == nil {
		t.Fatal("overwrote author directory with release")
	}
	after, _ := os.ReadFile(filepath.Join(source, "plugin.json"))
	if !bytes.Equal(before, after) {
		t.Fatal("existing files changed")
	}
}
func TestPackRejectsFailedFixturesAndEscapingFiles(t *testing.T) {
	t.Run("failed fixture", func(t *testing.T) {
		source := fixture(t)
		path := filepath.Join(source, SuiteFile)
		raw, _ := os.ReadFile(path)
		var suite Suite
		if err := json.Unmarshal(raw, &suite); err != nil {
			t.Fatal(err)
		}
		suite.Cases[0].WantCRNs = nil
		raw, _ = json.Marshal(suite)
		if err := os.WriteFile(path, raw, 0644); err != nil {
			t.Fatal(err)
		}
		output := filepath.Join(t.TempDir(), "release")
		if err := Pack(context.Background(), source, output); err == nil {
			t.Fatal("pack accepted failing fixture")
		}
		if _, err := os.Stat(output); !os.IsNotExist(err) {
			t.Fatal("failed package became visible")
		}
	})
	t.Run("symlink escape", func(t *testing.T) {
		source := fixture(t)
		path := filepath.Join(source, "policies", "review.json")
		raw, _ := os.ReadFile(path)
		outside := filepath.Join(t.TempDir(), "private.json")
		if err := os.WriteFile(outside, raw, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, path); err != nil {
			t.Fatal(err)
		}
		if err := Pack(context.Background(), source, filepath.Join(t.TempDir(), "release")); err == nil {
			t.Fatal("read outside package")
		}
	})
}
func TestPackRejectsCancellationAndUnsupportedRuntime(t *testing.T) {
	source := fixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	output := filepath.Join(t.TempDir(), "release")
	if err := Pack(ctx, source, output); err == nil {
		t.Fatal("canceled build published output")
	}
	m, err := loadManifest(source)
	if err != nil {
		t.Fatal(err)
	}
	m.Type = "custom"
	if err := manifest.WriteFile(filepath.Join(source, "plugin.json"), m); err != nil {
		t.Fatal(err)
	}
	if err := Pack(context.Background(), source, output); err == nil || !strings.Contains(err.Error(), "data-only") {
		t.Fatalf("unsupported runtime: %v", err)
	}
}
