package pluginpackage

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DrSkyle/cloudslash/v2/pkg/core"
	"github.com/DrSkyle/cloudslash/v2/pkg/registry"
)

type releaseTransport func(*http.Request) (*http.Response, error)

func (f releaseTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCommunityReleaseInstallsThroughNormalResolverAndAnalyzes(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLOUDSLASH_REGISTRY_PUBLIC_KEY", base64.StdEncoding.EncodeToString(pub))
	source := fixture(t)
	release := filepath.Join(t.TempDir(), "release")
	if err := Pack(context.Background(), source, release); err != nil {
		t.Fatal(err)
	}
	signed := filepath.Join(t.TempDir(), "signed")
	if err := Sign(context.Background(), release, signed, key); err != nil {
		t.Fatal(err)
	}
	release = signed
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	// Simulate only publisher delivery; install and analysis use production code.
	http.DefaultTransport = releaseTransport(func(req *http.Request) (*http.Response, error) {
		var name string
		switch {
		case req.URL.Hostname() == "raw.githubusercontent.com" && strings.HasSuffix(req.URL.Path, "/plugin.json"):
			name = "plugin.json"
		case req.URL.Hostname() == "github.com" && req.URL.Path == "/example/policies/releases/download/v0.1.0/review.json":
			name = "policies/review.json"
		default:
			return nil, fmt.Errorf("unexpected publisher request %s", req.URL)
		}
		raw, err := os.ReadFile(filepath.Join(release, name))
		if err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(raw)), Request: req}, nil
	})
	resolver := registry.NewResolverWithDir(t.TempDir())
	ref, err := registry.ParseRef("github:example/policies@v0.1.0")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := resolver.InstallRef(ref, ""); err != nil {
		t.Fatal(err)
	}
	policy, err := resolver.LoadInstalledPolicy("community-review", "review")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(release, SuiteFile))
	if err != nil {
		t.Fatal(err)
	}
	var suite Suite
	if err := json.Unmarshal(raw, &suite); err != nil {
		t.Fatal(err)
	}
	snapshot, err := core.Ingest(context.Background(), suite.Cases[0].Input)
	if err != nil {
		t.Fatal(err)
	}
	analysis, err := core.Analyze(context.Background(), snapshot, policy, nil)
	if err != nil || len(analysis.Findings) != 1 || analysis.Findings[0].Action != nil {
		t.Fatalf("installed policy result: %+v, %v", analysis, err)
	}
	if analysis.Findings[0].SnapshotDigest != snapshot.Digest || len(analysis.Findings[0].Evidence) != 1 {
		t.Fatal("finding lost evidence binding")
	}
}
