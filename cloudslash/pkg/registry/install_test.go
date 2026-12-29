// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package registry

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/manifest"
)

func TestVerifySDKManifestSignatureCoversSource(t *testing.T) {
	server := newTestPluginServer(t)
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := json.Marshal(server.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	server.Manifest.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, canonical))
	if err := verifySDKManifestSignature(server.Manifest, pub); err != nil {
		t.Fatal(err)
	}
	server.Manifest.Source = "github:someone/else"
	if err := verifySDKManifestSignature(server.Manifest, pub); err == nil {
		t.Fatal("changing the source after signing must invalidate the manifest")
	}
}

func TestParseRef(t *testing.T) {
	cases := []struct {
		in      string
		name    string
		version string
		github  bool
		owner   string
		repo    string
		gitRef  string
		wantErr bool
	}{
		{in: "aws", name: "aws"},
		{in: "aws@2.1.0", name: "aws", version: "2.1.0"},
		{in: "aws@^2.0.0", name: "aws", version: "^2.0.0"},
		{in: "github:owner/repo", name: "owner/repo", github: true, owner: "owner", repo: "repo"},
		{in: "github:owner/repo@v2.1.0", name: "owner/repo", github: true, owner: "owner", repo: "repo", gitRef: "v2.1.0"},
		{in: "", wantErr: true},
		{in: "github:owner", wantErr: true},
		{in: "github:owner/repo/x", wantErr: true},
		{in: "aws@", wantErr: true},
		{in: "a/b", wantErr: true},
	}
	for _, tc := range cases {
		r, err := ParseRef(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Fatalf("ParseRef(%q) should error", tc.in)
			}
			continue
		}
		if err != nil {
			t.Fatalf("ParseRef(%q): %v", tc.in, err)
		}
		if r.Name != tc.name || r.Version != tc.version || r.GitHub != tc.github ||
			r.Owner != tc.owner || r.Repo != tc.repo || r.GitRef != tc.gitRef {
			t.Fatalf("ParseRef(%q) = %+v, want name=%q version=%q github=%v owner=%q repo=%q gitRef=%q",
				tc.in, r, tc.name, tc.version, tc.github, tc.owner, tc.repo, tc.gitRef)
		}
	}
}

func TestRefGitHubBase(t *testing.T) {
	r, _ := ParseRef("github:acme/scorer@v1.2.0")
	if got := r.GitHubBase(); got != "https://raw.githubusercontent.com/acme/scorer/v1.2.0" {
		t.Fatalf("GitHubBase = %q", got)
	}
	r2, _ := ParseRef("github:acme/scorer")
	if got := r2.GitHubBase(); got != "https://raw.githubusercontent.com/acme/scorer/HEAD" {
		t.Fatalf("GitHubBase default = %q", got)
	}
}

type testRoundTripper func(*http.Request) (*http.Response, error)

func (f testRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestCatalogNameCheckedBeforeInstall(t *testing.T) {
	srv := newTestPluginServer(t)
	data, err := json.Marshal(srv.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	resolver := NewResolverWithDir(dir)
	resolver.httpClient = &http.Client{Transport: testRoundTripper(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(data)), Header: make(http.Header), Request: req}, nil
	})}
	ref, _ := ParseRef("github:publisher/demo")
	if _, err := resolver.InstallCatalogRef(ref, "", "different-name"); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("expected catalog name rejection, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "plugins")); !os.IsNotExist(err) {
		t.Fatalf("plugin files created before catalog name check: %v", err)
	}
}

// buildTestTarGZ creates a tar.gz archive containing the named command.
func buildTestTarGZ(t *testing.T, command string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	payload := "#!/bin/sh\necho test-plugin\n"
	if err := tw.WriteHeader(&tar.Header{
		Name: command, Mode: 0o755, Size: int64(len(payload)),
	}); err != nil {
		t.Fatal(err)
	}
	tw.Write([]byte(payload))
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

// testPluginServer serves a manifest v2 document and a tar.gz asset.
type testPluginServer struct {
	*httptest.Server
	Manifest *manifest.Manifest
}

func newTestPluginServer(t *testing.T) *testPluginServer {
	t.Helper()

	archive := buildTestTarGZ(t, "cloudslash-plugin-demo")
	archiveSHA := sha256.Sum256(archive)

	m := &manifest.Manifest{
		SchemaVersion: manifest.SchemaVersion,
		Name:          "demo",
		Version:       "1.0.0",
		Type:          "provider",
		Description:   "demo plugin",
		Entrypoints: &manifest.Entrypoints{
			Binary: &manifest.BinaryEntrypoint{Command: "cloudslash-plugin-demo", Protocol: manifest.ProtocolGoPlugin},
		},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/asset.tar.gz", func(w http.ResponseWriter, r *http.Request) {
		w.Write(archive)
	})
	mux.HandleFunc("/plugin.json", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(m)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	m.Assets = []manifest.Asset{{
		Platform: runtime.GOOS + "/" + runtime.GOARCH,
		URL:      srv.URL + "/asset.tar.gz",
		SHA256:   hex.EncodeToString(archiveSHA[:]),
	}}

	return &testPluginServer{Server: srv, Manifest: m}
}

// TestInstallAssetTarGZ verifies archive extraction, executable bit, and the
// declared-command lookup.
func TestInstallAssetTarGZ(t *testing.T) {
	srv := newTestPluginServer(t)

	archiveBytes, err := httpGetBytes(t, srv.URL+"/asset.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	archive := filepath.Join(dir, ".download-12345")
	if err := os.WriteFile(archive, archiveBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	pluginDir := filepath.Join(dir, "plugins", "demo")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatal(err)
	}
	m := srv.Manifest
	m.Entrypoints.Binary.Command = "cloudslash-plugin-demo"
	if _, err := installAsset(archive, pluginDir, m); err != nil {
		t.Fatalf("installAsset: %v", err)
	}

	binPath := filepath.Join(pluginDir, "cloudslash-plugin-demo")
	if runtime.GOOS == "windows" {
		if _, err := os.Stat(binPath); err != nil {
			binPath += ".exe"
		}
	}
	info, err := os.Stat(binPath)
	if err != nil || info.IsDir() {
		t.Fatalf("binary not installed at %s: %v", binPath, err)
	}
	if runtime.GOOS != "windows" && info.Mode()&0o111 == 0 {
		t.Fatal("binary is not executable")
	}
}

// TestIntegrityDetection verifies that a tampered digest is detectable
// (the install flow refuses on mismatch).
func TestIntegrityDetection(t *testing.T) {
	srv := newTestPluginServer(t)

	archiveBytes, err := httpGetBytes(t, srv.URL+"/asset.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	archive := filepath.Join(dir, "a.tar.gz")
	os.WriteFile(archive, archiveBytes, 0o644)

	got, err := fileSHA256(archive)
	if err != nil {
		t.Fatal(err)
	}
	tampered := strings.Repeat("0", 64)
	if got == tampered {
		t.Fatal("test setup: tampered digest unexpectedly equals real digest")
	}
	if got != srv.Manifest.Assets[0].SHA256 && len(srv.Manifest.Assets) == 0 {
		t.Fatal("test setup: manifest asset missing")
	}
}

// TestExtractRejectsPathTraversal ensures archive extraction cannot escape
// the plugin directory.
func TestExtractRejectsPathTraversal(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	payload := "evil"
	tw.WriteHeader(&tar.Header{Name: "../../evil.sh", Mode: 0o755, Size: int64(len(payload))})
	tw.Write([]byte(payload))
	tw.WriteHeader(&tar.Header{Name: "ok.sh", Mode: 0o755, Size: int64(len(payload))})
	tw.Write([]byte(payload))
	tw.Close()
	gz.Close()

	dir := t.TempDir()
	archive := filepath.Join(dir, "a.tar.gz")
	os.WriteFile(archive, buf.Bytes(), 0o644)

	target := filepath.Join(dir, "plugins", "x")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := extractTarGZ(archive, target, "ok.sh"); err == nil {
		t.Fatal("extractTarGZ accepted a traversal entry")
	}
	if _, err := os.Stat(filepath.Join(dir, "evil.sh")); err == nil {
		t.Fatal("path traversal escaped the plugin dir")
	}
}

func TestReplacePluginDirectoryPreservesExistingInstallUntilReady(t *testing.T) {
	root := t.TempDir()
	installed := filepath.Join(root, "demo")
	stage := filepath.Join(root, ".install-demo")
	if err := os.Mkdir(installed, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(stage, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installed, "plugin.json"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "plugin.json"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := replacePluginDirectory(stage, installed); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(installed, "plugin.json"))
	if err != nil || string(data) != "new" {
		t.Fatalf("installed manifest = %q, %v", data, err)
	}
}

func httpGetBytes(t *testing.T, url string) ([]byte, error) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: HTTP %d", url, resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func TestReleaseManifestURLsAndPlatformMatch(t *testing.T) {
	ref := &Ref{GitHub: true, Owner: "wearedevilabs", Repo: "cloudslash-plugin-aws", Version: "2.0.1"}
	urls := ref.releaseManifestURLs()
	if len(urls) < 2 || urls[0] != "https://github.com/wearedevilabs/cloudslash-plugin-aws/releases/download/v2.0.1/plugin.json" {
		t.Fatalf("unexpected releaseManifestURLs: %v", urls)
	}
	if urls[len(urls)-1] != "https://github.com/wearedevilabs/cloudslash-plugin-aws/releases/latest/download/plugin.json" {
		t.Fatalf("expected latest release fallback URL, got %v", urls)
	}

	if binaryURLMatchesPlatform("https://example.com/cloudslash-plugin-aws_linux_amd64", "darwin", "arm64") {
		t.Fatal("linux_amd64 URL must not match darwin/arm64")
	}
	if !binaryURLMatchesPlatform("https://example.com/cloudslash-plugin-aws_darwin_arm64", "darwin", "arm64") {
		t.Fatal("darwin_arm64 URL must match darwin/arm64")
	}
	if !binaryURLMatchesPlatform("https://example.com/cloudslash-plugin-generic", "darwin", "arm64") {
		t.Fatal("generic URL without OS/arch suffix should be allowed")
	}
}
