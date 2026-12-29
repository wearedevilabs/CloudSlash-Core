// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package registry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	sdkmanifest "github.com/wearedevilabs/cloudslash-plugin-sdk/manifest"
	"gopkg.in/yaml.v3"
)

// Resolver handles the global-vs-local directory precedence and auto-discovery
// of installed policies and plugins.
//
// Resolution order:
//  1. If .cloudslash/ exists in the current working directory, use it.
//  2. Otherwise, use ~/.cloudslash/ (the global default).
type Resolver struct {
	baseDir     string // Resolved base directory
	githubToken string
	httpClient  *http.Client
	// registryClient optionally connects to the gRPC registry service
	// (registry.cloudslash.dev). Nil = peer-to-peer / legacy index only.
	registryClient *GrpcClient
}

// NewResolver creates a resolver by checking CWD then home directory.
func NewResolver() (*Resolver, error) {
	if envDir := strings.TrimSpace(os.Getenv("CLOUDSLASH_HOME")); envDir != "" {
		if err := os.MkdirAll(envDir, 0o755); err != nil {
			return nil, fmt.Errorf("registry: cannot create %s: %w", envDir, err)
		}
		return &Resolver{
			baseDir:     envDir,
			githubToken: os.Getenv("GITHUB_TOKEN"),
			httpClient:  &http.Client{},
		}, nil
	}

	// Check for project-local .cloudslash/ first.
	cwd, err := os.Getwd()
	if err == nil {
		localDir := filepath.Join(cwd, ".cloudslash")
		if info, err := os.Stat(localDir); err == nil && info.IsDir() {
			return &Resolver{
				baseDir:     localDir,
				githubToken: os.Getenv("GITHUB_TOKEN"),
				httpClient:  &http.Client{},
			}, nil
		}
	}

	// Fall back to global ~/.cloudslash/.
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("registry: cannot determine home directory: %w", err)
	}

	globalDir := filepath.Join(home, ".cloudslash")
	if err := os.MkdirAll(globalDir, 0o755); err != nil {
		return nil, fmt.Errorf("registry: cannot create %s: %w", globalDir, err)
	}

	return &Resolver{
		baseDir:     globalDir,
		githubToken: os.Getenv("GITHUB_TOKEN"),
		httpClient:  &http.Client{},
	}, nil
}

// NewResolverWithDir creates a resolver targeting a specific directory (for testing).
func NewResolverWithDir(dir string) *Resolver {
	return &Resolver{
		baseDir:     dir,
		githubToken: os.Getenv("GITHUB_TOKEN"),
		httpClient:  &http.Client{},
	}
}

// WithRegistryClient attaches a gRPC registry client for registry-mediated
// resolution. nil disables it (peer-to-peer only).
func (r *Resolver) WithRegistryClient(g *GrpcClient) *Resolver {
	r.registryClient = g
	return r
}

// BaseDir returns the resolved base directory.
func (r *Resolver) BaseDir() string {
	return r.baseDir
}

// PoliciesDir returns the directory where policy packages are stored.
func (r *Resolver) PoliciesDir() string {
	return filepath.Join(r.baseDir, "policies")
}

// PluginsDir returns the directory where plugin packages are stored.
func (r *Resolver) PluginsDir() string {
	return filepath.Join(r.baseDir, "plugins")
}

// ListInstalled scans the policies/ and plugins/ directories and returns
// all installed packages with their manifest metadata.
func (r *Resolver) ListInstalled() ([]InstalledPackage, error) {
	var packages []InstalledPackage

	// Scan policies.
	policyPkgs, err := r.scanDir(r.PoliciesDir(), PackageTypePolicy)
	if err == nil {
		packages = append(packages, policyPkgs...)
	}

	// Scan plugins.
	pluginPkgs, err := r.scanDir(r.PluginsDir(), PackageTypePlugin)
	if err == nil {
		packages = append(packages, pluginPkgs...)
	}

	return packages, nil
}

func (r *Resolver) scanDir(dir string, pkgType PackageType) ([]InstalledPackage, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var packages []InstalledPackage
	for _, entry := range entries {
		if !entry.IsDir() {
			if pkgType == PackageTypePlugin {
				name := entry.Name()
				if runtime.GOOS == "windows" {
					name = strings.TrimSuffix(name, ".exe")
				}
				if strings.HasPrefix(name, "cloudslash-plugin-") {
					shortName := strings.TrimPrefix(name, "cloudslash-plugin-")
					packages = append(packages, InstalledPackage{
						Name:    shortName,
						Type:    pkgType,
						Version: "dev",
						Dir:     dir,
						Active:  true,
					})
				}
			}
			continue
		}
		pkgDir := filepath.Join(dir, entry.Name())
		_, disabledErr := os.Stat(filepath.Join(pkgDir, ".disabled"))
		isActive := disabledErr != nil

		// Support manifest v2 (plugin.json) installed from the live registry or `cs plugin dev`.
		if pkgType == PackageTypePlugin {
			if m2, m2Err := sdkmanifest.ParseFile(filepath.Join(pkgDir, "plugin.json")); m2Err == nil {
				packages = append(packages, InstalledPackage{
					Name:    m2.Name,
					Type:    pkgType,
					Version: m2.Version,
					Dir:     pkgDir,
					Active:  isActive,
				})
				continue
			}
		}

		manifestPath := filepath.Join(pkgDir, "manifest.yaml")
		manifest, err := readManifest(manifestPath)
		if err != nil {
			// Directory exists but has no valid manifest -- check if it's a plugin directory with a plugin binary
			if pkgType == PackageTypePlugin {
				binaryName := fmt.Sprintf("cloudslash-plugin-%s", entry.Name())
				candidates := []string{
					filepath.Join(pkgDir, binaryName),
					filepath.Join(pkgDir, binaryName+".exe"),
					filepath.Join(pkgDir, entry.Name()),
					filepath.Join(pkgDir, entry.Name()+".exe"),
				}
				hasBin := false
				for _, cand := range candidates {
					if info, err := os.Stat(cand); err == nil && !info.IsDir() {
						hasBin = true
						break
					}
				}
				if hasBin {
					packages = append(packages, InstalledPackage{
						Name:    entry.Name(),
						Type:    pkgType,
						Version: "custom",
						Dir:     pkgDir,
						Active:  isActive,
					})
				}
			}
			continue
		}

		packages = append(packages, InstalledPackage{
			Name:    manifest.Name,
			Type:    pkgType,
			Version: manifest.Version,
			Dir:     pkgDir,
			Active:  isActive,
		})
	}
	return packages, nil
}

// Remove deletes an installed package by name.
func (r *Resolver) Remove(name string) error {
	// Check policies first.
	policyDir := filepath.Join(r.PoliciesDir(), name)
	if _, err := os.Stat(policyDir); err == nil {
		return os.RemoveAll(policyDir)
	}

	// Check plugins.
	pluginDir := filepath.Join(r.PluginsDir(), name)
	if _, err := os.Stat(pluginDir); err == nil {
		return os.RemoveAll(pluginDir)
	}

	return fmt.Errorf("registry: package %q is not installed", name)
}

// LoadAllPolicyFiles reads all rules.yaml files from installed policy packages
// and returns the raw YAML bytes for each. The engine can then parse these into
// DynamicRules via the policy package.
func (r *Resolver) LoadAllPolicyFiles() (map[string][]byte, error) {
	results := make(map[string][]byte)

	policiesDir := r.PoliciesDir()
	entries, err := os.ReadDir(policiesDir)
	if err != nil {
		if os.IsNotExist(err) {
			return results, nil
		}
		return nil, err
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		rulesPath := filepath.Join(policiesDir, entry.Name(), "rules.yaml")
		data, err := os.ReadFile(rulesPath)
		if err != nil {
			continue // Missing rules.yaml -- skip this package.
		}
		results[entry.Name()] = data
	}

	return results, nil
}

// DiscoverPluginBinaries returns absolute paths to all installed plugin binaries.
// It discovers both flat binaries directly in plugins/ and directory-based plugins in plugins/<name>/.
func (r *Resolver) DiscoverPluginBinaries() ([]string, error) {
	pluginsDir := r.PluginsDir()
	entries, err := os.ReadDir(pluginsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var binaries []string
	seen := make(map[string]bool)

	for _, entry := range entries {
		if !entry.IsDir() {
			name := entry.Name()
			if runtime.GOOS == "windows" {
				name = strings.TrimSuffix(name, ".exe")
			}
			if strings.HasPrefix(name, "cloudslash-plugin-") {
				binaryPath := filepath.Join(pluginsDir, entry.Name())
				if !seen[binaryPath] {
					seen[binaryPath] = true
					binaries = append(binaries, binaryPath)
				}
			}
			continue
		}

		pluginDir := filepath.Join(pluginsDir, entry.Name())
		candidates := []string{
			filepath.Join(pluginDir, fmt.Sprintf("cloudslash-plugin-%s", entry.Name())),
			filepath.Join(pluginDir, fmt.Sprintf("cloudslash-plugin-%s.exe", entry.Name())),
			filepath.Join(pluginDir, entry.Name()),
			filepath.Join(pluginDir, entry.Name()+".exe"),
		}

		found := false
		for _, cand := range candidates {
			if info, err := os.Stat(cand); err == nil && !info.IsDir() {
				if !seen[cand] {
					seen[cand] = true
					binaries = append(binaries, cand)
				}
				found = true
				break
			}
		}

		if !found {
			// Check if there is any cloudslash-plugin-* binary in the directory
			subEntries, err := os.ReadDir(pluginDir)
			if err == nil {
				for _, se := range subEntries {
					if se.IsDir() {
						continue
					}
					sName := se.Name()
					if runtime.GOOS == "windows" {
						sName = strings.TrimSuffix(sName, ".exe")
					}
					if strings.HasPrefix(sName, "cloudslash-plugin-") {
						cand := filepath.Join(pluginDir, se.Name())
						if !seen[cand] {
							seen[cand] = true
							binaries = append(binaries, cand)
						}
						break
					}
				}
			}
		}
	}
	return binaries, nil
}

func readManifest(path string) (*Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := yaml.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// --- DECENTRALIZED PROTOCOL RESOLVER EXTENSIONS ---

// URI represents a parsed standard GitHub reference: owner/repo[@version][?platform=os/arch]
type URI struct {
	Owner    string
	Repo     string
	Version  string // e.g., "v1.2.0". Empty means "latest"
	Platform string // e.g., "linux/amd64". Empty means auto-detect
}

// ParseURI splits a string like "drskyle/aws-scanner@v1.2.0?platform=linux/amd64" into its components.
func ParseURI(rawURI string) (*URI, error) {
	// Extract platform query parameter if present
	platform := ""
	if idx := strings.Index(rawURI, "?platform="); idx >= 0 {
		platform = rawURI[idx+len("?platform="):]
		rawURI = rawURI[:idx]
	}

	parts := strings.Split(rawURI, "@")
	var version string
	if len(parts) > 1 {
		version = parts[1]
	}

	repoParts := strings.Split(parts[0], "/")
	if len(repoParts) != 2 {
		return nil, fmt.Errorf("invalid URI format. Expected owner/repo[@version][?platform=os/arch]")
	}

	return &URI{
		Owner:    repoParts[0],
		Repo:     repoParts[1],
		Version:  version,
		Platform: platform,
	}, nil
}

// GitHubRelease is a minimal struct to parse the GitHub API response.
type GitHubRelease struct {
	TagName string        `json:"tag_name"`
	Assets  []GitHubAsset `json:"assets"`
}

// GitHubAsset represents a binary or checksum file attached to a release.
type GitHubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

func (r *Resolver) makeAPIRequest(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	if r.githubToken != "" {
		req.Header.Set("Authorization", "token "+r.githubToken)
	}
	req.Header.Set("Accept", "application/vnd.github.v3+json")
	return r.httpClient.Do(req)
}

// FetchPluginMetadata looks up the GitHub API to find the exact binary URL and checksum URL.
func (r *Resolver) FetchPluginMetadata(ctx context.Context, uri *URI) (*GitHubAsset, *GitHubAsset, error) {
	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/%s/releases/latest", uri.Owner, uri.Repo)
	if uri.Version != "" && uri.Version != "latest" {
		apiURL = fmt.Sprintf("https://api.github.com/repos/%s/%s/releases/tags/%s", uri.Owner, uri.Repo, uri.Version)
	}

	resp, err := r.makeAPIRequest(ctx, apiURL)
	if err != nil {
		return nil, nil, fmt.Errorf("github api request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("failed to fetch release metadata: HTTP %d", resp.StatusCode)
	}

	var release GitHubRelease
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return nil, nil, fmt.Errorf("failed to parse github response: %w", err)
	}

	// 2. Asset Matching (The Smart Part)
	// Use platform from URI if specified, otherwise use runtime detection
	platformOS := runtime.GOOS
	platformArch := runtime.GOARCH
	if uri.Platform != "" {
		parts := strings.Split(uri.Platform, "/")
		if len(parts) == 2 {
			platformOS = parts[0]
			platformArch = parts[1]
		}
	}

	binarySuffix := fmt.Sprintf("%s_%s", platformOS, platformArch)
	if platformOS == "windows" {
		binarySuffix += ".exe"
	}

	var binaryAsset *GitHubAsset
	var checksumAsset *GitHubAsset

	for i := range release.Assets {
		asset := &release.Assets[i]
		lowerName := strings.ToLower(asset.Name)

		// Match Binary
		if strings.Contains(lowerName, binarySuffix) && !strings.HasSuffix(lowerName, ".sha256") && !strings.HasSuffix(lowerName, ".txt") && !strings.HasSuffix(lowerName, ".sig") {
			binaryAsset = asset
		}

		// Match Checksums
		if strings.Contains(lowerName, "checksum") || strings.HasSuffix(lowerName, ".sha256") {
			checksumAsset = asset
		}
	}

	if binaryAsset == nil {
		return nil, nil, fmt.Errorf("no matching binary found for host %s %s in release %s", platformOS, platformArch, release.TagName)
	}

	return binaryAsset, checksumAsset, nil
}

// InstallPlugin downloads the binary, cryptographically verifies its checksum, and installs it.
func (r *Resolver) InstallPlugin(ctx context.Context, uri *URI) (string, error) {
	binAsset, sumAsset, err := r.FetchPluginMetadata(ctx, uri)
	if err != nil {
		return "", err
	}

	pluginsDir := r.PluginsDir()
	if err := os.MkdirAll(pluginsDir, 0755); err != nil {
		return "", fmt.Errorf("failed to create plugin directory: %w", err)
	}

	// Target binary path: ~/.cloudslash/plugins/<repo>/cloudslash-plugin-<repo>
	pluginDir := filepath.Join(pluginsDir, uri.Repo)
	if err := os.MkdirAll(pluginDir, 0755); err != nil {
		return "", fmt.Errorf("failed to create specific plugin directory: %w", err)
	}

	binaryName := fmt.Sprintf("cloudslash-plugin-%s", uri.Repo)
	if runtime.GOOS == "windows" {
		binaryName += ".exe"
	}
	destPath := filepath.Join(pluginDir, binaryName)
	tmpPath := destPath + ".tmp"

	// 1. Download Binary to Temp
	if err := r.downloadFile(ctx, binAsset.BrowserDownloadURL, tmpPath); err != nil {
		return "", fmt.Errorf("failed to download binary: %w", err)
	}
	defer os.Remove(tmpPath)

	// 2. Download and Verify Checksum (S.A.U.'s Job)
	if sumAsset != nil {
		sumTmp := filepath.Join(pluginDir, "checksums.txt")
		if err := r.downloadFile(ctx, sumAsset.BrowserDownloadURL, sumTmp); err != nil {
			return "", fmt.Errorf("failed to download checksum: %w", err)
		}
		defer os.Remove(sumTmp)

		if err := r.verifyChecksum(tmpPath, binAsset.Name, sumTmp); err != nil {
			return "", fmt.Errorf("S.A.U. SECURITY VIOLATION: %w", err)
		}
	}

	// 3. Make Executable and Move
	if err := os.Chmod(tmpPath, 0755); err != nil {
		return "", fmt.Errorf("failed to make plugin executable: %w", err)
	}

	if err := os.Rename(tmpPath, destPath); err != nil {
		return "", fmt.Errorf("failed to install plugin binary: %w", err)
	}

	// Create a synthetic manifest so ListInstalled picks it up
	manifest := Manifest{
		Name:    uri.Repo,
		Version: uri.Version,
		Type:    PackageTypePlugin,
	}

	// Write manifest.yaml
	manifestBytes, _ := yaml.Marshal(&manifest)
	os.WriteFile(filepath.Join(pluginDir, "manifest.yaml"), manifestBytes, 0644)

	return destPath, nil
}

func (r *Resolver) downloadFile(ctx context.Context, url string, destPath string) error {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return err
	}

	if r.githubToken != "" {
		req.Header.Set("Authorization", "token "+r.githubToken)
	}
	req.Header.Set("Accept", "application/octet-stream")

	resp, err := r.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d retrieving asset %s", resp.StatusCode, url)
	}

	out, err := os.Create(destPath)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, resp.Body); err != nil {
		return err
	}

	return nil
}

func (r *Resolver) verifyChecksum(binaryPath, binaryName, checksumListPath string) error {
	f, err := os.Open(binaryPath)
	if err != nil {
		return err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	actualHash := hex.EncodeToString(h.Sum(nil))

	checksumBytes, err := os.ReadFile(checksumListPath)
	if err != nil {
		return err
	}
	checksums := string(checksumBytes)

	lines := strings.Split(checksums, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		parts := strings.Fields(line)
		if len(parts) >= 2 {
			hashStr := parts[0]
			fileStr := parts[1]

			if strings.Contains(fileStr, binaryName) || len(lines) == 1 {
				if hashStr == actualHash {
					return nil // MATCH PASSED
				}
				return fmt.Errorf("signature mismatch for %s; expected %s, got %s", binaryName, hashStr, actualHash)
			}
		} else if len(parts) == 1 && len(parts[0]) == 64 {
			if parts[0] == actualHash {
				return nil
			}
		}
	}

	return fmt.Errorf("checksum for %s not found in signature file", binaryName)
}

// FetchPolicy fetches the raw policy rules.yaml directly from GitHub.
func (r *Resolver) FetchPolicy(ctx context.Context, uri *URI) ([]byte, error) {
	branch := "main"
	if uri.Version != "" && uri.Version != "latest" {
		branch = uri.Version
	}

	var rawURL string
	if r.githubToken == "" {
		rawURL = fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s/rules.yaml", uri.Owner, uri.Repo, branch)
	} else {
		rawURL = fmt.Sprintf("https://api.github.com/repos/%s/%s/contents/rules.yaml?ref=%s", uri.Owner, uri.Repo, branch)
	}

	req, err := http.NewRequestWithContext(ctx, "GET", rawURL, nil)
	if err != nil {
		return nil, err
	}

	if r.githubToken != "" {
		req.Header.Set("Authorization", "token "+r.githubToken)
		req.Header.Set("Accept", "application/vnd.github.v3.raw")
	}

	resp, err := r.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to fetch policy (HTTP %d): %s", resp.StatusCode, rawURL)
	}

	return io.ReadAll(resp.Body)
}
