// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package registry implements the CloudSlash community package manager.
// It fetches, installs, and resolves community plugins and policies from a
// remote GitHub-hosted registry without requiring Go on the end-user machine.
package registry

// DefaultRegistryURL points to the raw policy registry index on GitHub.
const DefaultRegistryURL = "https://raw.githubusercontent.com/wearedevilabs/cloudslash-policies/main/registry.json"

// DefaultBaseURL is the raw content root for downloading individual policy files.
const DefaultBaseURL = "https://raw.githubusercontent.com/wearedevilabs/cloudslash-policies/main"

// DefaultPluginsRegistryURL points to the raw plugin catalog index on GitHub.
const DefaultPluginsRegistryURL = "https://raw.githubusercontent.com/wearedevilabs/cloudslash-plugins/main/registry.json"

// DefaultPluginsBaseURL is the raw content root for downloading plugin files.
const DefaultPluginsBaseURL = "https://raw.githubusercontent.com/wearedevilabs/cloudslash-plugins/main"

// PackageType discriminates between policies (YAML) and plugins (binaries).
type PackageType string

const (
	PackageTypePolicy PackageType = "policy"
	PackageTypePlugin PackageType = "plugin"
)

// PermissionSet declares the cloud IAM actions a plugin needs, split into
// read-only and destructive (mutate) actions so the core can render separate
// least-privilege policies for scan vs. remediation roles.
type PermissionSet struct {
	Read   []string `yaml:"read"   json:"read"`
	Mutate []string `yaml:"mutate" json:"mutate"`
}

// Permissions maps a cloud provider to the plugin's declared action set.
// The core stays cloud-agnostic: these are opaque action strings that the
// permissions renderer turns into provider policy documents.
type Permissions struct {
	AWS   PermissionSet `yaml:"aws,omitempty"   json:"aws,omitempty"`
	GCP   PermissionSet `yaml:"gcp,omitempty"   json:"gcp,omitempty"`
	Azure PermissionSet `yaml:"azure,omitempty" json:"azure,omitempty"`
}

// RegistryIndex is the top-level structure of registry.json.
type RegistryIndex struct {
	Version  int       `json:"version"`
	Packages []Package `json:"packages"`
}

// Package is one entry in the remote registry index.
type Package struct {
	Name        string      `json:"name"`
	Type        PackageType `json:"type"`
	Version     string      `json:"version"`
	Description string      `json:"description"`
	Author      string      `json:"author"`
	Tags        []string    `json:"tags"`
	Path        string      `json:"path"` // Relative path in the registry repo
	Beta        bool        `json:"beta"`
}

// Manifest is the metadata file shipped with every package.
type Manifest struct {
	Name             string            `yaml:"name"     json:"name"`
	Version          string            `yaml:"version"  json:"version"`
	Type             PackageType       `yaml:"type"     json:"type"`
	Author           string            `yaml:"author"   json:"author"`
	Description      string            `yaml:"description" json:"description"`
	Tags             []string          `yaml:"tags"     json:"tags"`
	CloudSlashMinVer string            `yaml:"cloudslash_min_version" json:"cloudslash_min_version"`
	Binaries         map[string]string `yaml:"binaries" json:"binaries"`       // OS-arch -> download URL (plugins only)
	Checksums        map[string]string `yaml:"checksums" json:"checksums"`     // OS-arch -> sha256 hex (plugins only)
	Signature        string            `yaml:"signature" json:"signature"`     // base64 Ed25519 signature over the canonical manifest
	Permissions      Permissions       `yaml:"permissions" json:"permissions"` // declared least-privilege IAM actions
	Platforms        map[string]string `yaml:"platforms" json:"platforms"`     // OS-arch -> download URL (alternative to Binaries)
}

// InstalledPackage represents a package on disk.
type InstalledPackage struct {
	Name    string      `json:"name"`
	Type    PackageType `json:"type"`
	Version string      `json:"version"`
	Dir     string      `json:"dir"` // Absolute path to the installed directory
	Active  bool        `json:"active"`
}
