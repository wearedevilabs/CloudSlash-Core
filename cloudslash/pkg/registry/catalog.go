// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package registry

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/config"
)

// CatalogPlugin is the public metadata exposed by the SaaS registry. Plugin
// source and binaries remain with the publisher.
type CatalogPlugin struct {
	Name            string   `json:"plugin_name"`
	Description     string   `json:"description"`
	Version         string   `json:"version"`
	Type            string   `json:"type"`
	Author          string   `json:"author_name"`
	Repository      string   `json:"repository"`
	BinaryURL       string   `json:"binary_url"`
	Checksum        string   `json:"checksum"`
	GRPCEndpoint    string   `json:"grpc_endpoint"`
	SourceAvailable bool     `json:"source_available"`
	Tags            []string `json:"tags"`
}

// CatalogClient reads the same public catalog used by the registry website.
type CatalogClient struct {
	baseURL string
	http    *http.Client
}

func NewCatalogClient() *CatalogClient {
	return &CatalogClient{baseURL: strings.TrimRight(config.HorizonAPIURL(), "/"), http: &http.Client{Timeout: 15 * time.Second}}
}

func (c *CatalogClient) Get(name string) (*CatalogPlugin, error) {
	if name == "" || strings.ContainsAny(name, "/?#") {
		return nil, fmt.Errorf("invalid plugin name %q", name)
	}
	var plugin CatalogPlugin
	if err := c.get("/v1/registry/plugins/"+url.PathEscape(name), &plugin); err != nil {
		return nil, err
	}
	return &plugin, nil
}

func (c *CatalogClient) Search(query, typ string) ([]CatalogPlugin, error) {
	var result []CatalogPlugin
	for page := 1; page <= 100; page++ {
		params := url.Values{"q": {query}, "type": {typ}, "page": {fmt.Sprint(page)}, "limit": {"100"}}
		var response struct {
			Plugins []CatalogPlugin `json:"plugins"`
			HasMore bool            `json:"has_more"`
		}
		if err := c.get("/v1/registry/plugins?"+params.Encode(), &response); err != nil {
			return nil, err
		}
		result = append(result, response.Plugins...)
		if !response.HasMore {
			return result, nil
		}
	}
	return nil, fmt.Errorf("catalog search exceeds 100 pages; narrow the query")
}

func (c *CatalogClient) get(path string, result any) error {
	resp, err := c.http.Get(c.baseURL + path)
	if err != nil {
		return fmt.Errorf("catalog request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("catalog returned HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(result); err != nil {
		return fmt.Errorf("catalog response: %w", err)
	}
	return nil
}

// GitHubRef converts a publisher repository URL to a plugin install ref.
// Repository ownership is publisher supplied, so installation must retain the
// normal manifest and checksum verification done by Resolver.InstallRef.
func (p CatalogPlugin) GitHubRef() (*Ref, error) {
	u, err := url.Parse(p.Repository)
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Hostname(), "github.com") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("plugin %q has no installable GitHub repository", p.Name)
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil, fmt.Errorf("plugin %q has no installable GitHub repository", p.Name)
	}
	repo := strings.TrimSuffix(parts[1], ".git")
	return ParseRef("github:" + parts[0] + "/" + repo)
}
