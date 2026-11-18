// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package registry

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCatalogClientUsesPublicCatalog(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/registry/plugins":
			if r.URL.Query().Get("q") != "cost" || r.URL.Query().Get("type") != "analyzer" {
				t.Errorf("unexpected query: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"plugins":[{"plugin_name":"cost","type":"analyzer","repository":"https://github.com/team/cost"}],"has_more":false}`))
		case "/v1/registry/plugins/cost":
			_, _ = w.Write([]byte(`{"plugin_name":"cost","version":"1.2.0","repository":"https://github.com/team/cost","source_available":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	c := &CatalogClient{baseURL: server.URL, http: server.Client()}
	results, err := c.Search("cost", "analyzer")
	if err != nil || len(results) != 1 || results[0].Name != "cost" {
		t.Fatalf("search: results=%+v err=%v", results, err)
	}
	plugin, err := c.Get("cost")
	if err != nil || plugin.Version != "1.2.0" {
		t.Fatalf("get: plugin=%+v err=%v", plugin, err)
	}
	ref, err := plugin.GitHubRef()
	if err != nil || !ref.GitHub || ref.Owner != "team" || ref.Repo != "cost" {
		t.Fatalf("repository ref: %+v err=%v", ref, err)
	}
}

func TestCatalogRejectsNonGitHubInstallSource(t *testing.T) {
	for _, repository := range []string{
		"https://example.com/team/cost", "https://github.com/team/cost/extra", "https://github.com/team/cost?ref=other", "https://evil.example/github.com/team/cost",
	} {
		_, err := (CatalogPlugin{Name: "cost", Repository: repository}).GitHubRef()
		if err == nil || !strings.Contains(err.Error(), "no installable GitHub repository") {
			t.Errorf("accepted %q: %v", repository, err)
		}
	}
}
