// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package plugin

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	sdkmanifest "github.com/wearedevilabs/cloudslash-plugin-sdk/manifest"
	"gopkg.in/yaml.v3"
)

// Capability represents a single capability with version and deprecation info.
type Capability struct {
	Name         string
	Version      string
	Effect       string
	Environments []string
	Deprecated   bool
}

// PluginManifest represents the parsed plugin metadata used by the core engine
// for routing, capability negotiation, and signature verification.
type PluginManifest struct {
	Raw                  *sdkmanifest.Manifest `json:"-"`
	Name                 string
	Version              string
	Type                 string
	Author               string
	License              string
	Description          string
	Tags                 []string
	CloudSlashMinVersion string
	SupportedTargets     []string
	Provider             struct {
		Name    string
		Regions []string
	}
	Capabilities struct {
		Items []Capability
	}
	Auth        *sdkmanifest.AuthSpec
	Settings    []sdkmanifest.Setting
	Permissions map[string]map[string][]string
	Signature   string
}

// LoadManifest reads a plugin directory and returns its manifest.
// It reads plugin.json (manifest v2, npm-style) and falls back to the simple
// manifest.yaml / manifest.yml format used by the reference plugins.
func LoadManifest(pluginPath string) (*PluginManifest, error) {
	jsonPath := filepath.Join(pluginPath, "plugin.json")
	data, err := os.ReadFile(jsonPath)
	if err == nil {
		return parsePluginJSON(data)
	}
	if !os.IsNotExist(err) {
		return nil, err
	}
	for _, name := range []string{"manifest.yaml", "manifest.yml"} {
		y, yerr := os.ReadFile(filepath.Join(pluginPath, name))
		if yerr == nil {
			return parseLegacyYAML(y)
		}
	}
	return nil, err
}

// parseLegacyYAML converts the simple manifest.yaml format into a PluginManifest.
func parseLegacyYAML(data []byte) (*PluginManifest, error) {
	var y struct {
		Name             string                `yaml:"name"`
		Version          string                `yaml:"version"`
		Description      string                `yaml:"description"`
		Author           string                `yaml:"author"`
		License          string                `yaml:"license"`
		Provider         any                   `yaml:"provider"`
		Capabilities     any                   `yaml:"capabilities"`
		SupportedRegions []string              `yaml:"supported_regions"`
		Auth             *sdkmanifest.AuthSpec `yaml:"auth"`
		Settings         []sdkmanifest.Setting `yaml:"settings"`
		Signature        string                `yaml:"signature"`
	}
	if err := yaml.Unmarshal(data, &y); err != nil {
		return nil, fmt.Errorf("parse manifest.yaml: %w", err)
	}
	if y.Name == "" {
		return nil, fmt.Errorf("manifest.yaml: missing name")
	}
	pm := &PluginManifest{
		Name: y.Name, Version: y.Version, Type: "scanner", Author: y.Author,
		License: y.License, Description: y.Description, Auth: y.Auth, Settings: y.Settings,
		Signature: y.Signature,
	}
	switch pv := y.Provider.(type) {
	case string:
		pm.Provider.Name = pv
	case map[string]any:
		if n, ok := pv["name"].(string); ok {
			pm.Provider.Name = n
		}
	}
	pm.Provider.Regions = y.SupportedRegions
	var caps []string
	switch cv := y.Capabilities.(type) {
	case []any:
		for _, c := range cv {
			if s, ok := c.(string); ok {
				caps = append(caps, s)
			}
		}
	case map[string]any:
		for k, v := range cv {
			if b, ok := v.(bool); ok && b {
				caps = append(caps, k)
			}
		}
		sort.Strings(caps)
	}
	seen := map[string]bool{}
	for _, c := range caps {
		if c == "scan" {
			c = "discovery" // legacy alias
		}
		if !seen[c] {
			seen[c] = true
			pm.Capabilities.Items = append(pm.Capabilities.Items, Capability{Name: c, Version: "*"})
		}
	}
	if len(pm.Capabilities.Items) == 0 {
		pm.Capabilities.Items = []Capability{{Name: "discovery", Version: "*"}}
	}
	return pm, nil
}

// parsePluginJSON reads a manifest v2 (plugin.json) document and converts it
// to the engine's internal PluginManifest representation.
func parsePluginJSON(data []byte) (*PluginManifest, error) {
	m, err := sdkmanifest.Parse(data)
	if err != nil {
		return nil, err
	}

	pm := &PluginManifest{
		Raw:                  m,
		Name:                 m.Name,
		Version:              m.Version,
		Type:                 m.Type,
		Description:          m.Description,
		CloudSlashMinVersion: m.CloudSlashMinVersion,
		Auth:                 m.Auth,
		Settings:             m.Settings,
		Signature:            m.Signature,
	}

	if m.Author != nil {
		pm.Author = m.Author.Name
	}
	pm.Tags = m.Tags

	// Map SDK capabilities (map[string]bool) → engine capabilities (items).
	for capName, active := range m.Capabilities {
		if !active {
			continue
		}
		// Unpinned boolean capabilities match any runtime capability version
		// unless capability_contracts explicitly pins a version.
		capability := Capability{Name: capName, Version: "*"}
		if contract, ok := m.CapabilityContracts[capName]; ok {
			if contract.Version != "" {
				capability.Version = contract.Version
			}
			capability.Effect = contract.Effect
			capability.Environments = append([]string(nil), contract.Environments...)
		}
		pm.Capabilities.Items = append(pm.Capabilities.Items, capability)
	}

	// Default to discovery (any version) if no capabilities declared.
	if len(pm.Capabilities.Items) == 0 {
		pm.Capabilities.Items = []Capability{{Name: "discovery", Version: "*"}}
	}

	return pm, nil
}

// GetCapabilities returns the list of capabilities declared in this manifest.
func (m *PluginManifest) GetCapabilities() []Capability {
	return m.Capabilities.Items
}

// HasCapability checks if the plugin has a specific capability.
func (m *PluginManifest) HasCapability(capability string) bool {
	for _, item := range m.Capabilities.Items {
		if item.Name == capability && !item.Deprecated {
			return true
		}
	}
	return false
}

// GetCapability returns a specific capability by name, or nil if absent.
func (m *PluginManifest) GetCapability(name string) *Capability {
	for i := range m.Capabilities.Items {
		if m.Capabilities.Items[i].Name == name {
			return &m.Capabilities.Items[i]
		}
	}
	return nil
}

// CanRunCapability reports whether a declared capability is allowed in the
// requested execution environment. Capabilities without an explicit contract
// are local-only for backwards compatibility and cannot enter a hosted runner.
func (m *PluginManifest) CanRunCapability(name, environment string) bool {
	capability := m.GetCapability(name)
	if capability == nil || capability.Deprecated || capability.Effect == "" {
		return environment == "local" && capability != nil && !capability.Deprecated
	}
	for _, allowed := range capability.Environments {
		if allowed == environment {
			return true
		}
	}
	return false
}

// SupportsRegion checks if the plugin supports a specific region.
func (m *PluginManifest) SupportsRegion(region string) bool {
	if len(m.Provider.Regions) == 0 {
		return true
	}
	for _, r := range m.Provider.Regions {
		if r == region {
			return true
		}
	}
	return false
}
