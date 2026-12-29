// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package registry

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Client communicates with the remote CloudSlash registry.
type Client struct {
	registryURL string
	baseURL     string
	httpClient  *http.Client
}

// NewClient creates a registry client with sensible defaults.
// CLOUDSLASH_REGISTRY_URL and CLOUDSLASH_REGISTRY_BASE_URL may override the
// default GitHub-hosted policy registry endpoints.
func NewClient() *Client {
	registryURL := strings.TrimSpace(os.Getenv("CLOUDSLASH_REGISTRY_URL"))
	if registryURL == "" {
		registryURL = DefaultRegistryURL
	}
	baseURL := strings.TrimSpace(os.Getenv("CLOUDSLASH_REGISTRY_BASE_URL"))
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	return &Client{
		registryURL: registryURL,
		baseURL:     strings.TrimRight(baseURL, "/"),
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

// WithRegistryURL overrides the default registry index URL (useful for testing).
func (c *Client) WithRegistryURL(url string) *Client {
	c.registryURL = url
	return c
}

// WithBaseURL overrides the default raw content base URL (useful for testing).
func (c *Client) WithBaseURL(url string) *Client {
	c.baseURL = strings.TrimRight(url, "/")
	return c
}

// FetchIndex downloads and parses the remote registry.json.
func (c *Client) FetchIndex() (*RegistryIndex, error) {
	resp, err := c.httpClient.Get(c.registryURL)
	if err != nil {
		return nil, fmt.Errorf("registry: failed to fetch index: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("registry: index returned HTTP %d", resp.StatusCode)
	}

	var idx RegistryIndex
	if err := json.NewDecoder(resp.Body).Decode(&idx); err != nil {
		return nil, fmt.Errorf("registry: malformed index: %w", err)
	}
	return &idx, nil
}

// Search fetches the index and filters by query and optional type filter.
// Query matches against name, description, and tags (case-insensitive).
func (c *Client) Search(query string, typeFilter PackageType) ([]Package, error) {
	idx, err := c.FetchIndex()
	if err != nil {
		return nil, err
	}

	q := strings.ToLower(query)
	var results []Package
	for _, pkg := range idx.Packages {
		// Type filter.
		if typeFilter != "" && pkg.Type != typeFilter {
			continue
		}

		// Query match: name, description, or tags.
		if q == "" {
			results = append(results, pkg)
			continue
		}
		if strings.Contains(strings.ToLower(pkg.Name), q) ||
			strings.Contains(strings.ToLower(pkg.Description), q) {
			results = append(results, pkg)
			continue
		}
		for _, tag := range pkg.Tags {
			if strings.Contains(strings.ToLower(tag), q) {
				results = append(results, pkg)
				break
			}
		}
	}
	return results, nil
}

// Install downloads and installs a package to the target directory.
// For policies, it downloads rules.yaml. For plugins, it downloads the
// pre-built binary matching the current OS/architecture.
func (c *Client) Install(name string, targetDir string) error {
	idx, err := c.FetchIndex()
	if err != nil {
		return err
	}

	// Find the package in the index.
	var pkg *Package
	for i := range idx.Packages {
		if idx.Packages[i].Name == name {
			pkg = &idx.Packages[i]
			break
		}
	}
	if pkg == nil {
		return fmt.Errorf("registry: package %q not found", name)
	}

	switch pkg.Type {
	case PackageTypePolicy:
		return c.installPolicy(pkg, targetDir)
	case PackageTypePlugin:
		return c.installPlugin(pkg, targetDir)
	default:
		return fmt.Errorf("registry: unknown package type %q", pkg.Type)
	}
}

func (c *Client) installPolicy(pkg *Package, targetDir string) error {
	// Create target directory.
	policyDir := filepath.Join(targetDir, "policies", pkg.Name)
	if err := os.MkdirAll(policyDir, 0o755); err != nil {
		return fmt.Errorf("registry: failed to create directory: %w", err)
	}

	// Download manifest.yaml.
	manifestURL := fmt.Sprintf("%s/%s/manifest.yaml", c.baseURL, pkg.Path)
	if err := c.downloadFile(manifestURL, filepath.Join(policyDir, "manifest.yaml")); err != nil {
		return fmt.Errorf("registry: failed to download manifest: %w", err)
	}

	// Download rules.yaml.
	rulesURL := fmt.Sprintf("%s/%s/rules.yaml", c.baseURL, pkg.Path)
	if err := c.downloadFile(rulesURL, filepath.Join(policyDir, "rules.yaml")); err != nil {
		return fmt.Errorf("registry: failed to download rules: %w", err)
	}

	return nil
}

func (c *Client) installPlugin(pkg *Package, targetDir string) error {
	// Fetch manifest to get binary download URLs.
	manifestURL := fmt.Sprintf("%s/%s/manifest.yaml", c.baseURL, pkg.Path)
	resp, err := c.httpClient.Get(manifestURL)
	if err != nil {
		return fmt.Errorf("registry: failed to fetch plugin manifest: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("registry: plugin manifest returned HTTP %d", resp.StatusCode)
	}

	var manifest Manifest
	if err := yaml.NewDecoder(resp.Body).Decode(&manifest); err != nil {
		return fmt.Errorf("registry: malformed plugin manifest: %w", err)
	}

	// Find binary for current OS/arch.
	key := fmt.Sprintf("%s-%s", runtime.GOOS, runtime.GOARCH)
	binaryURL, ok := manifest.Binaries[key]
	if !ok {
		return fmt.Errorf("registry: no binary available for %s (available: %v)",
			key, mapKeys(manifest.Binaries))
	}

	// Create target directory.
	pluginDir := filepath.Join(targetDir, "plugins", pkg.Name)
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		return fmt.Errorf("registry: failed to create directory: %w", err)
	}

	// Save manifest.
	manifestDst := filepath.Join(pluginDir, "manifest.yaml")
	manifestBytes, _ := yaml.Marshal(&manifest)
	if err := os.WriteFile(manifestDst, manifestBytes, 0o644); err != nil {
		return fmt.Errorf("registry: failed to write manifest: %w", err)
	}

	// Download binary.
	binaryName := fmt.Sprintf("cloudslash-plugin-%s", pkg.Name)
	binaryDst := filepath.Join(pluginDir, binaryName)
	if err := c.downloadFile(binaryURL, binaryDst); err != nil {
		return fmt.Errorf("registry: failed to download plugin binary: %w", err)
	}

	// Verify integrity before marking the binary executable or trusted.
	if want, ok := manifest.Checksums[key]; ok {
		if err := verifyBinaryChecksum(binaryDst, want); err != nil {
			return fmt.Errorf("registry: checksum verification failed for %s: %w", pkg.Name, err)
		}
	}
	if pub, ok := PinnedPublicKey(); ok && manifest.Signature != "" {
		if err := VerifyManifestSignature(&manifest, manifest.Signature, pub); err != nil {
			return fmt.Errorf("registry: signature verification failed for %s: %w", pkg.Name, err)
		}
	}

	// Mark executable.
	if err := os.Chmod(binaryDst, 0o755); err != nil {
		return fmt.Errorf("registry: failed to set executable permission: %w", err)
	}

	return nil
}

func (c *Client) downloadFile(url, dst string) error {
	resp, err := c.httpClient.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d from %s", resp.StatusCode, url)
	}

	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer f.Close()

	_, err = io.Copy(f, resp.Body)
	return err
}

func mapKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}
