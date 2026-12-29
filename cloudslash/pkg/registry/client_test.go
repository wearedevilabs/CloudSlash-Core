// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package registry

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultRegistryURLsPointToWeAreDeviLabs(t *testing.T) {
	if !strings.HasPrefix(DefaultRegistryURL, "https://raw.githubusercontent.com/wearedevilabs/cloudslash-policies/") {
		t.Fatalf("DefaultRegistryURL = %q, want wearedevilabs/cloudslash-policies", DefaultRegistryURL)
	}
	if !strings.HasPrefix(DefaultBaseURL, "https://raw.githubusercontent.com/wearedevilabs/cloudslash-policies/") {
		t.Fatalf("DefaultBaseURL = %q, want wearedevilabs/cloudslash-policies", DefaultBaseURL)
	}
	if !strings.HasPrefix(DefaultPluginsRegistryURL, "https://raw.githubusercontent.com/wearedevilabs/cloudslash-plugins/") {
		t.Fatalf("DefaultPluginsRegistryURL = %q, want wearedevilabs/cloudslash-plugins", DefaultPluginsRegistryURL)
	}
	if !strings.HasPrefix(DefaultPluginsBaseURL, "https://raw.githubusercontent.com/wearedevilabs/cloudslash-plugins/") {
		t.Fatalf("DefaultPluginsBaseURL = %q, want wearedevilabs/cloudslash-plugins", DefaultPluginsBaseURL)
	}
}

func TestClientEnvOverrides(t *testing.T) {
	t.Setenv("CLOUDSLASH_REGISTRY_URL", "https://example.test/custom/registry.json")
	t.Setenv("CLOUDSLASH_REGISTRY_BASE_URL", "https://example.test/custom/")
	c := NewClient()
	if c.registryURL != "https://example.test/custom/registry.json" {
		t.Fatalf("registryURL = %q", c.registryURL)
	}
	if c.baseURL != "https://example.test/custom" {
		t.Fatalf("baseURL = %q, want trailing slash trimmed", c.baseURL)
	}
}

func TestClientFetchSearchInstallPolicy(t *testing.T) {
	index := RegistryIndex{
		Version: 1,
		Packages: []Package{
			{
				Name:        "cost-guardrails",
				Type:        PackageTypePolicy,
				Version:     "1.0.0",
				Author:      "wearedevilabs",
				Description: "Cost governance rules",
				Tags:        []string{"cost", "finops"},
				Path:        "policies/cost-guardrails",
			},
		},
	}
	indexBytes, err := json.Marshal(index)
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/registry.json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(indexBytes)
		case "/policies/cost-guardrails/manifest.yaml":
			_, _ = w.Write([]byte("name: cost-guardrails\nversion: 1.0.0\ntype: policy\n"))
		case "/policies/cost-guardrails/rules.yaml":
			_, _ = w.Write([]byte("version: \"1\"\nrules:\n  - id: r1\n    expression: \"cost > 10.0\"\n    description: \"demo\"\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient().WithRegistryURL(srv.URL + "/registry.json").WithBaseURL(srv.URL)

	idx, err := c.FetchIndex()
	if err != nil {
		t.Fatalf("FetchIndex: %v", err)
	}
	if len(idx.Packages) != 1 || idx.Packages[0].Name != "cost-guardrails" {
		t.Fatalf("unexpected index: %+v", idx)
	}

	results, err := c.Search("finops", PackageTypePolicy)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(results) != 1 || results[0].Name != "cost-guardrails" {
		t.Fatalf("unexpected search results: %+v", results)
	}

	target := t.TempDir()
	if err := c.Install("cost-guardrails", target); err != nil {
		t.Fatalf("Install: %v", err)
	}
	for _, f := range []string{"manifest.yaml", "rules.yaml"} {
		p := filepath.Join(target, "policies", "cost-guardrails", f)
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("expected installed file %s: %v", p, err)
		}
	}
}
