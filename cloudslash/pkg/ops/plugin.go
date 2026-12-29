// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package ops

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	sdkmanifest "github.com/wearedevilabs/cloudslash-plugin-sdk/manifest"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/plugin"
	"github.com/DrSkyle/cloudslash/v2/pkg/registry"
	"github.com/DrSkyle/cloudslash/v2/pkg/version"
	xsemver "golang.org/x/mod/semver"
)

// InstalledPlugin couples a discovered plugin manifest with its on-disk location.
type InstalledPlugin struct {
	Manifest *sdkmanifest.Manifest
	Dir      string
}

// PluginStatus describes one plugin for listing views (CLI table, TUI pane).
type PluginStatus struct {
	Name    string
	Version string
	Type    string
	Source  string // "registry" | "github:owner/repo" | "local"
	Status  string // "loaded" | "installed" | "unsigned"
}

// OutdatedItem reports one installed plugin with a newer upstream version.
type OutdatedItem struct {
	Name    string
	Current string
	Latest  string
	Source  string
}

// UpdateResult reports the outcome of updating one plugin.
type UpdateResult struct {
	Name    string
	From    string
	To      string // set on success
	Skipped string // human-readable reason when the plugin was not updated
	Err     error
}

// InstallResult reports what an install operation did.
type InstallResult struct {
	Manifest   *sdkmanifest.Manifest // manifest-v2 ref installs (github:/name@ver)
	PeerToPeer bool                  // installed straight from GitHub, not registry-verified
	DestPath   string                // legacy GitHub-release installs: binary destination
	Kind       string                // legacy registry installs: "plugin" | "policy"
	InstallDir string                // legacy registry installs: package directory
}

// ListInstalledV2 scans the plugins directory for manifest-v2 installs.
// Plugins installed via the legacy flow (no plugin.json) are skipped.
func ListInstalledV2() []InstalledPlugin {
	resolver, err := registry.NewResolver()
	if err != nil {
		return nil
	}
	entries, err := os.ReadDir(resolver.PluginsDir())
	if err != nil {
		return nil
	}

	var out []InstalledPlugin
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(resolver.PluginsDir(), e.Name())
		m, err := sdkmanifest.ParseFile(filepath.Join(dir, "plugin.json"))
		if err != nil {
			continue // legacy install without manifest v2
		}
		out = append(out, InstalledPlugin{Manifest: m, Dir: dir})
	}
	return out
}

// ListPlugins cross-references installed packages from the registry resolver
// with the engine's plugin discovery to report load state. It never fails:
// when the resolver is unavailable it degrades to a discovery-only view.
func ListPlugins() []PluginStatus {
	var rows []PluginStatus

	discovered := plugin.DiscoverAll()
	loaded := make(map[string]bool, len(discovered))
	for _, p := range discovered {
		loaded[strings.ToLower(p.Name)] = true
	}

	resolver, err := registry.NewResolver()
	if err != nil {
		for name := range loaded {
			rows = append(rows, PluginStatus{Name: name, Type: "provider", Source: "local", Status: "loaded"})
		}
		return rows
	}

	if installed, err := resolver.ListInstalled(); err == nil {
		for _, pkg := range installed {
			row := PluginStatus{
				Name:    pkg.Name,
				Version: pkg.Version,
				Type:    string(pkg.Type),
				Source:  "registry",
				Status:  "active",
			}
			if !pkg.Active {
				row.Status = "inactive"
			} else if loaded[strings.ToLower(pkg.Name)] {
				row.Status = "active"
			}
			// Manifest v2 lock records carry the true source and type.
			if m, err := sdkmanifest.ParseFile(filepath.Join(pkg.Dir, "plugin.json")); err == nil {
				if m.Source != "" {
					row.Source = m.Source
				}
				if m.Type != "" {
					row.Type = m.Type
				}
				if m.Version != "" && (pkg.Version == "dev" || pkg.Version == "custom") {
					row.Version = m.Version
				}
			}
			rows = append(rows, row)
		}
	}

	// Discovered-but-unlisted binaries (manual installs).
	for _, p := range discovered {
		listed := false
		for _, r := range rows {
			if strings.EqualFold(r.Name, p.Name) {
				listed = true
				break
			}
		}
		if !listed {
			rows = append(rows, PluginStatus{
				Name: p.Name, Type: "provider", Source: "local", Status: "loaded",
			})
		}
	}
	return rows
}

// LatestFor returns the latest available version for an installed plugin:
// the GitHub manifest for peer-to-peer plugins. Registry-mediated lookups
// arrive when the registry service is live; until then non-GitHub sources
// report not found.
func LatestFor(ip InstalledPlugin) (string, bool) {
	m := ip.Manifest
	if m.Source == "" || !strings.HasPrefix(m.Source, "github:") {
		return "", false
	}
	parts := strings.SplitN(strings.TrimPrefix(m.Source, "github:"), "/", 2)
	if len(parts) != 2 {
		return "", false
	}
	ref := &registry.Ref{Owner: parts[0], Repo: parts[1], GitHub: true, Name: m.Source}
	resolver, err := registry.NewResolver()
	if err != nil {
		return "", false
	}
	remote, _, err := resolver.FetchGitHubManifest(ref)
	if err != nil {
		return "", false
	}
	return remote.Version, true
}

// IsOutdated reports whether latest is a newer semver than current.
// Non-semver strings compare as equal (never outdated).
func IsOutdated(current, latest string) bool {
	c, l := xsemver.Canonical(semverV(current)), xsemver.Canonical(semverV(latest))
	if !xsemver.IsValid(c) || !xsemver.IsValid(l) {
		return false
	}
	return xsemver.Compare(l, c) > 0
}

func semverV(v string) string {
	if !strings.HasPrefix(v, "v") {
		return "v" + v
	}
	return v
}

// Outdated returns the installed plugins that have newer upstream versions.
func Outdated() []OutdatedItem {
	var out []OutdatedItem
	for _, ip := range ListInstalledV2() {
		latest, found := LatestFor(ip)
		if found && IsOutdated(ip.Manifest.Version, latest) {
			out = append(out, OutdatedItem{
				Name:    ip.Manifest.Name,
				Current: ip.Manifest.Version,
				Latest:  latest,
				Source:  ip.Manifest.Source,
			})
		}
	}
	return out
}

// Update re-installs outdated plugins from their upstream source. With a
// non-empty name only that plugin is considered; an empty name updates every
// outdated plugin. Peer-to-peer (github:) sources re-fetch from GitHub;
// registry-managed sources are skipped until the registry service is live.
func Update(name string) ([]UpdateResult, error) {
	installed := ListInstalledV2()
	if len(installed) == 0 && name == "" {
		return nil, nil
	}

	if name != "" {
		var filtered []InstalledPlugin
		for _, ip := range installed {
			if ip.Manifest.Name == name || "cloudslash-plugin-"+ip.Manifest.Name == name {
				filtered = append(filtered, ip)
			}
		}
		if len(filtered) == 0 {
			return nil, fmt.Errorf("plugin %q is not installed (or is a legacy install without plugin.json)", name)
		}
		installed = filtered
	}

	resolver, err := registry.NewResolver()
	if err != nil {
		return nil, err
	}

	var results []UpdateResult
	for _, ip := range installed {
		m := ip.Manifest
		latest, found := LatestFor(ip)
		if !found || !IsOutdated(m.Version, latest) {
			continue
		}

		if m.Source == "" || !strings.HasPrefix(m.Source, "github:") {
			results = append(results, UpdateResult{
				Name:    m.Name,
				From:    m.Version,
				Skipped: "registry-managed updates require the registry service (coming soon)",
			})
			continue
		}

		parts := strings.SplitN(strings.TrimPrefix(m.Source, "github:"), "/", 2)
		ref := &registry.Ref{Owner: parts[0], Repo: parts[1], GitHub: true, Name: m.Source, Raw: m.Source}
		if _, err := resolver.InstallRef(ref, version.Current); err != nil {
			results = append(results, UpdateResult{Name: m.Name, From: m.Version, Err: err})
			continue
		}
		results = append(results, UpdateResult{Name: m.Name, From: m.Version, To: latest})
	}
	return results, nil
}

// Install installs a plugin by npm-style ref. Accepted forms:
//
//	aws                    public catalog, latest
//	aws@v2.0.0             public catalog, exact version
//	github:owner/repo      peer-to-peer from GitHub
//	github:owner/repo@v1   peer-to-peer, pinned ref
//	owner/repo             legacy GitHub-release form
func Install(ctx context.Context, ref string) (*InstallResult, error) {
	// Direct publisher repository installs use the same verified manifest flow.
	if r, err := registry.ParseRef(ref); err == nil && r.GitHub {
		resolver, err := registry.NewResolver()
		if err != nil {
			return nil, fmt.Errorf("resolver init failed: %w", err)
		}
		m, err := resolver.InstallRef(r, version.Current)
		if err != nil {
			return nil, err
		}
		return &InstallResult{Manifest: m, PeerToPeer: r.GitHub}, nil
	}

	// Catch fully qualified URIs pointing directly to GitHub releases.
	if strings.Contains(ref, "/") {
		uri, err := registry.ParseURI(ref)
		if err != nil {
			return nil, fmt.Errorf("invalid URI: %w", err)
		}
		resolver, err := registry.NewResolver()
		if err != nil {
			return nil, fmt.Errorf("resolver init failed: %w", err)
		}
		destPath, err := resolver.InstallPlugin(ctx, uri)
		if err != nil {
			return nil, err
		}
		return &InstallResult{DestPath: destPath}, nil
	}

	parsed, err := registry.ParseRef(ref)
	if err != nil {
		return nil, err
	}
	listed, err := registry.NewCatalogClient().Get(parsed.Name)
	if err != nil {
		return nil, fmt.Errorf("catalog lookup failed: %w", err)
	}
	if parsed.Version != "" && parsed.Version != listed.Version && strings.TrimPrefix(parsed.Version, "v") != strings.TrimPrefix(listed.Version, "v") {
		return nil, fmt.Errorf("catalog lists %s at %s, not %s", parsed.Name, listed.Version, parsed.Version)
	}
	if !listed.SourceAvailable {
		return nil, fmt.Errorf("%s does not publish a CLI-installable source manifest; hosted plugins can be added in the CloudSlash app", parsed.Name)
	}
	githubRef, err := listed.GitHubRef()
	if err != nil {
		return nil, err
	}
	if parsed.Version != "" {
		githubRef.GitRef = parsed.Version
	} else if listed.Version != "" {
		githubRef.Version = listed.Version
	}
	resolver, err := registry.NewResolver()
	if err != nil {
		return nil, fmt.Errorf("resolver init failed: %w", err)
	}
	m, err := resolver.InstallCatalogPlugin(githubRef, version.Current, listed)
	if err != nil {
		return nil, err
	}
	return &InstallResult{Manifest: m, InstallDir: filepath.Join(resolver.PluginsDir(), m.Name), Kind: "plugin"}, nil
}

// findInstalledPluginDir searches plugin roots for non-destructive state changes
// (enable/disable/toggle) so they work even if a stray ./.cloudslash directory
// exists in CWD. When CLOUDSLASH_HOME is set, only that home is searched.
func findInstalledPluginDir(name string) (string, error) {
	var roots []string
	if csHome := os.Getenv("CLOUDSLASH_HOME"); csHome != "" {
		roots = append(roots, filepath.Join(csHome, "plugins"))
	} else {
		if resolver, err := registry.NewResolver(); err == nil {
			roots = append(roots, resolver.PluginsDir())
		}
		if home, err := os.UserHomeDir(); err == nil {
			roots = append(roots, filepath.Join(home, ".cloudslash", "plugins"))
		}
		roots = append(roots, filepath.Join(".cloudslash", "plugins"))
	}

	seen := make(map[string]bool)
	for _, root := range roots {
		abs, err := filepath.Abs(root)
		if err != nil {
			abs = root
		}
		if seen[abs] {
			continue
		}
		seen[abs] = true
		candidate := filepath.Join(abs, name)
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("plugin %q is not installed", name)
}

// TogglePlugin enables or disables an installed plugin by removing or creating
// a .disabled marker file in its plugin directory. Returns true if the plugin
// is now enabled, false if disabled.
func TogglePlugin(name string) (bool, error) {
	pluginDir, err := findInstalledPluginDir(name)
	if err != nil {
		return false, err
	}
	marker := filepath.Join(pluginDir, ".disabled")
	if _, err := os.Stat(marker); err == nil {
		if err := os.Remove(marker); err != nil {
			return false, err
		}
		return true, nil
	}
	if err := os.WriteFile(marker, []byte("disabled\n"), 0o644); err != nil {
		return false, err
	}
	return false, nil
}

// SetPluginEnabled explicitly enables or disables an installed plugin using the
// same .disabled marker honored by DiscoverAll() and TUI Mode 7.
func SetPluginEnabled(name string, enabled bool) error {
	pluginDir, err := findInstalledPluginDir(name)
	if err != nil {
		return err
	}
	marker := filepath.Join(pluginDir, ".disabled")
	if enabled {
		if err := os.Remove(marker); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	return os.WriteFile(marker, []byte("disabled\n"), 0o644)
}

// Uninstall removes an installed plugin or policy package by name and
// reports which kind was removed ("plugin" or "policy").
func Uninstall(name string) (string, error) {
	resolver, err := registry.NewResolver()
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(resolver.PluginsDir(), name)); err == nil {
		if err := os.RemoveAll(filepath.Join(resolver.PluginsDir(), name)); err != nil {
			return "plugin", fmt.Errorf("failed to remove plugin: %w", err)
		}
		return "plugin", nil
	}
	if _, err := os.Stat(filepath.Join(resolver.PoliciesDir(), name)); err == nil {
		if err := os.RemoveAll(filepath.Join(resolver.PoliciesDir(), name)); err != nil {
			return "policy", fmt.Errorf("failed to remove policy: %w", err)
		}
		return "policy", nil
	}
	return "", fmt.Errorf("package %q not found in installed plugins or policies", name)
}
