// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package registry

import (
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/DrSkyle/cloudslash-plugin-sdk/manifest"
)

// manifestLocations are the paths probed, in order, inside a plugin's GitHub
// repository when installing peer-to-peer.
var manifestLocations = []string{
	"plugin.json",             // npm-style root manifest (v2, primary)
	".cloudslash/plugin.json", // monorepo layout
	"manifest.yaml",           // legacy v1 (converted on read)
}

// FetchGitHubManifest fetches and parses the plugin manifest from a GitHub
// repository, probing the known locations. Returns the manifest and the URL
// it was fetched from.
func (r *Resolver) FetchGitHubManifest(ref *Ref) (*manifest.Manifest, string, error) {
	base := ref.GitHubBase()
	for _, loc := range manifestLocations {
		url := base + "/" + loc
		data, err := r.httpGet(url)
		if err != nil {
			continue // probe next location
		}

		if loc == "manifest.yaml" {
			v1, err := manifest.ParseV1YAML(data)
			if err != nil {
				continue
			}
			m, convErr := manifest.ConvertV1(v1)
			if m == nil {
				continue
			}
			return m, url, convErr
		}

		m, err := manifest.Parse(data)
		if err != nil {
			return nil, url, fmt.Errorf("registry: %s is invalid: %w", loc, err)
		}
		return m, url, nil
	}
	return nil, "", fmt.Errorf("registry: no plugin manifest found in %s/%s (looked for %v)",
		ref.Owner, ref.Repo, manifestLocations)
}

// httpGet fetches a URL with the resolver's HTTP client and GITHUB_TOKEN
// (rate-limit relief), returning the body bytes.
func (r *Resolver) httpGet(url string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if r.githubToken != "" {
		req.Header.Set("Authorization", "Bearer "+r.githubToken)
	}
	client := r.httpClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from %s", resp.StatusCode, url)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20)) // 4 MiB cap
}
