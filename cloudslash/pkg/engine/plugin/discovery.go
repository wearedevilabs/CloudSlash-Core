// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package plugin

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	sdkmanifest "github.com/wearedevilabs/cloudslash-plugin-sdk/manifest"
)

// FindPlugin searches for a plugin executable by name.
// It checks:
// 1. ./plugins/ (Local development)
// 2. ~/.cloudslash/plugins/ (User install)
// 3. $PATH (System install)
func FindPlugin(name string) (string, error) {
	// 1. Check ./plugins/
	cwd, err := os.Getwd()
	if err == nil {
		if p, ok := resolveFile(filepath.Join(cwd, "plugins", name)); ok {
			return p, nil
		}
		// Also check bin/plugins (common in Makefiles)
		if p, ok := resolveFile(filepath.Join(cwd, "bin", "plugins", name)); ok {
			return p, nil
		}
	}

	// 2. Check ~/.cloudslash/plugins/
	home, err := os.UserHomeDir()
	if err == nil {
		if p, ok := resolveFile(filepath.Join(home, ".cloudslash", "plugins", name)); ok {
			return p, nil
		}
		provider := strings.TrimPrefix(name, "cloudslash-plugin-")
		if p, ok := resolveFile(filepath.Join(home, ".cloudslash", "plugins", provider, name)); ok {
			return p, nil
		}
	}

	// 3. Check $PATH
	path, err := exec.LookPath(name)
	if err == nil {
		return path, nil
	}

	return "", fmt.Errorf("plugin %q not found in ./plugins, ~/.cloudslash/plugins, or $PATH", name)
}

// resolveFile returns the path of an existing file. On Windows a path without
// an extension also matches its ".exe" form, and the returned path includes it
// so the caller can launch the file directly.
func resolveFile(path string) (string, bool) {
	if runtime.GOOS == "windows" && filepath.Ext(path) == "" {
		path += ".exe"
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return "", false
	}
	return path, true
}

func fileExists(path string) bool {
	_, ok := resolveFile(path)
	return ok
}

// DiscoveredPlugin represents a plugin binary found at runtime.
type DiscoveredPlugin struct {
	// Name is the human-readable provider label, e.g. "DigitalOcean" from "cloudslash-plugin-digitalocean".
	Name string
	// ProviderName is the raw provider identifier, e.g. "digitalocean". Used for capability filtering.
	ProviderName string
	// BinaryPath is the absolute path to the plugin executable.
	BinaryPath string
}

// DiscoverAll scans the standard plugin directories and returns every binary
// that follows the naming convention "cloudslash-plugin-<provider>".
// It is called at startup so the TUI can populate its tab list dynamically.
//
// Supports two install layouts:
//   - Flat:      <dir>/cloudslash-plugin-<name>              (PATH / legacy)
//   - Directory: <dir>/<name>/cloudslash-plugin-<name>       (registry install via cs plugin install)
//
// Search order (first match wins per plugin name):
//  1. ./plugins/            — local development
//  2. ~/.cloudslash/plugins/ — user-installed plugins (both layouts)
//  3. $PATH                 — system-wide flat binaries
func DiscoverAll() []DiscoveredPlugin {
	const prefix = "cloudslash-plugin-"

	seen := make(map[string]bool)
	var discovered []DiscoveredPlugin

	// scanDir scans a single directory for both flat binaries and directory bundles.
	scanDir := func(dir string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			if !e.IsDir() {
				// ── Flat binary layout ──────────────────────────────────────────
				name := e.Name()
				if runtime.GOOS == "windows" {
					name = strings.TrimSuffix(name, ".exe")
				}
				if !strings.HasPrefix(name, prefix) {
					continue
				}
				provider := name[len(prefix):]
				if provider == "" || seen[provider] {
					continue
				}
				full := filepath.Join(dir, e.Name())
				info, err := e.Info()
				if err != nil || info.Mode()&0o111 == 0 {
					continue
				}
				seen[provider] = true
				discovered = append(discovered, DiscoveredPlugin{
					Name:         canonicalName(provider),
					ProviderName: provider,
					BinaryPath:   full,
				})
			} else {
				// ── Directory bundle layout (registry install) ─────────────────
				// Convention: <dir>/<provider>/ contains cloudslash-plugin-<provider>
				subdirName := e.Name()
				if seen[subdirName] {
					continue
				}
				pluginDir := filepath.Join(dir, subdirName)
				// Respect inactive toggle (.disabled marker).
				if _, err := os.Stat(filepath.Join(pluginDir, ".disabled")); err == nil {
					continue
				}
				// Try manifest v2 binary entrypoint first, then standard name candidates.
				var candidates []string
				if m2, err := sdkmanifest.ParseFile(filepath.Join(pluginDir, "plugin.json")); err == nil &&
					m2.Entrypoints != nil && m2.Entrypoints.Binary != nil && m2.Entrypoints.Binary.Command != "" {
					candidates = append(candidates, filepath.Join(pluginDir, filepath.Base(m2.Entrypoints.Binary.Command)))
				}
				candidates = append(candidates,
					filepath.Join(pluginDir, prefix+subdirName),
					filepath.Join(pluginDir, prefix+subdirName+".exe"),
					filepath.Join(pluginDir, subdirName),
					filepath.Join(pluginDir, subdirName+".exe"),
				)
				for _, cand := range candidates {
					info, err := os.Stat(cand)
					if err != nil || info.IsDir() || info.Mode()&0o111 == 0 {
						continue
					}
					seen[subdirName] = true
					discovered = append(discovered, DiscoveredPlugin{
						Name:         canonicalName(subdirName),
						ProviderName: subdirName,
						BinaryPath:   cand,
					})
					break
				}
			}
		}
	}

	// 0. Explicit $CLOUDSLASH_HOME/plugins (if configured)
	if envHome := strings.TrimSpace(os.Getenv("CLOUDSLASH_HOME")); envHome != "" {
		scanDir(filepath.Join(envHome, "plugins"))
	}

	// 1. Local dev & project-scoped installs: ./plugins/, ./bin/plugins/, ./.cloudslash/plugins/
	if cwd, err := os.Getwd(); err == nil {
		scanDir(filepath.Join(cwd, "plugins"))
		scanDir(filepath.Join(cwd, "bin", "plugins"))
		scanDir(filepath.Join(cwd, ".cloudslash", "plugins"))
	}

	// 2. User install: ~/.cloudslash/plugins/ (supports both flat and directory bundles)
	if home, err := os.UserHomeDir(); err == nil {
		scanDir(filepath.Join(home, ".cloudslash", "plugins"))
	}

	// 3. $PATH: look for any cloudslash-plugin-* flat binaries.
	pathDirs := filepath.SplitList(os.Getenv("PATH"))
	for _, dir := range pathDirs {
		scanDir(dir)
	}

	return discovered
}

// DiscoverWithCapability scans for plugins and filters them based on capability.
func DiscoverWithCapability(capability string) []DiscoveredPlugin {
	discovered := DiscoverAll()

	// If no capability filtering needed, return all
	if capability == "" {
		return discovered
	}

	// Filter plugins by capability
	var filtered []DiscoveredPlugin
	for _, plugin := range discovered {
		// Determine plugin directory from binary path (works for both flat and bundle layouts)
		pluginDir := filepath.Dir(plugin.BinaryPath)

		// Try to load the manifest
		manifest, err := LoadManifest(pluginDir)
		if err != nil {
			// If manifest loading fails, assume basic discovery capability
			if capability == "discovery" {
				filtered = append(filtered, plugin)
			}
			continue
		}

		// Check if plugin has the required capability
		if manifest.HasCapability(capability) {
			filtered = append(filtered, plugin)
		}
	}

	return filtered
}

// canonicalName converts a plugin ID to a display label.
// "digitalocean" -> "DigitalOcean", "gcp" -> "GCP", "aws" -> "AWS".
func canonicalName(id string) string {
	overrides := map[string]string{
		"aws":          "AWS",
		"gcp":          "GCP",
		"azure":        "AZURE",
		"digitalocean": "DigitalOcean",
		"hetzner":      "Hetzner",
		"linode":       "Linode",
		"cloudflare":   "Cloudflare",
	}
	if v, ok := overrides[strings.ToLower(id)]; ok {
		return v
	}
	// Title-case fallback.
	if len(id) == 0 {
		return id
	}
	return strings.ToUpper(id[:1]) + id[1:]
}
