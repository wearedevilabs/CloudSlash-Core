// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	sdkmanifest "github.com/wearedevilabs/cloudslash-plugin-sdk/manifest"
	"github.com/DrSkyle/cloudslash/v2/pkg/permissions"
	"github.com/DrSkyle/cloudslash/v2/pkg/registry"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

var (
	permissionsPlugin   string
	permissionsProvider string // deprecated compatibility filter
	permissionsFormat   string
	permissionsOutput   string
	permissionsManifest string
)

// PermissionsCmd renders a least-privilege IAM policy from the action
// declarations in installed plugin manifests. The core never touches a provider
// SDK: it only aggregates the declared action strings and formats a policy.
var PermissionsCmd = &cobra.Command{
	Use:   "permissions",
	Short: "Render a least-privilege IAM policy from installed plugin declarations",
	Long: `Renders the permissions declared by installed plugins. By default every
	installed plugin is rendered separately so one plugin can never silently inherit
	another plugin's credentials.

Examples:
  cloudslash permissions                         # Per-plugin JSON document
  cloudslash permissions --plugin aws             # One plugin's permissions
  cloudslash permissions --plugin aws --format=terraform
  cloudslash permissions --save policy.json`,
	RunE: runPermissions,
}

func init() {
	PermissionsCmd.Flags().StringVar(&permissionsPlugin, "plugin", "", "Plugin name to render; omit for all installed plugins")
	PermissionsCmd.Flags().StringVar(&permissionsProvider, "provider", "", "Deprecated provider filter; use --plugin")
	PermissionsCmd.Flags().StringVar(&permissionsFormat, "format", "json", "Output format: json, terraform")
	PermissionsCmd.Flags().StringVar(&permissionsOutput, "save", "", "Write the policy to a file instead of stdout")
	PermissionsCmd.Flags().StringVar(&permissionsManifest, "manifest", "", "Also include permissions from this manifest file")
}

func runPermissions(cmd *cobra.Command, args []string) error {
	sets := make(map[string]permissionDeclaration)

	// Aggregate from all installed plugin manifests.
	resolver, err := registry.NewResolver()
	if err == nil {
		entries, err := os.ReadDir(resolver.PluginsDir())
		if err == nil {
			for _, entry := range entries {
				if !entry.IsDir() {
					continue
				}
				pluginDir := filepath.Join(resolver.PluginsDir(), entry.Name())
				if m := readSDKPermissionsManifest(filepath.Join(pluginDir, "plugin.json")); m != nil {
					sets[m.Name] = permissionDeclaration{Permissions: m.Permissions}
					continue
				}
				if m := readPermissionsManifest(filepath.Join(pluginDir, "manifest.yaml")); m != nil {
					name := m.Name
					if name == "" {
						name = entry.Name()
					}
					sets[name] = permissionDeclaration{Permissions: legacyPermissions(m.Permissions)}
				}
			}
		}
	}

	// Optionally include an explicit manifest (e.g. the in-repo reference plugin).
	if permissionsManifest != "" {
		if m := readPermissionsManifest(permissionsManifest); m != nil {
			name := m.Name
			if name == "" {
				name = filepath.Base(filepath.Dir(permissionsManifest))
			}
			sets[name] = permissionDeclaration{Permissions: legacyPermissions(m.Permissions)}
		} else {
			return fmt.Errorf("cannot read manifest %s", permissionsManifest)
		}
	}

	if permissionsPlugin == "" && permissionsProvider != "" {
		return fmt.Errorf("--provider is deprecated; use --plugin to scope permissions to a plugin")
	}
	if permissionsPlugin != "" {
		set, ok := sets[permissionsPlugin]
		if !ok {
			return fmt.Errorf("plugin %q is not installed or has no readable manifest", permissionsPlugin)
		}
		sets = map[string]permissionDeclaration{permissionsPlugin: set}
	}

	if len(sets) == 0 {
		return fmt.Errorf("no installed plugin manifests found")
	}

	if permissionsFormat == "terraform" && len(sets) != 1 {
		return fmt.Errorf("terraform output requires exactly one plugin; pass --plugin")
	}

	if len(sets) > 1 {
		if permissionsFormat != "json" {
			return fmt.Errorf("unsupported format %q for multiple plugins (use json or pass --plugin)", permissionsFormat)
		}
		output, err := json.MarshalIndent(renderPluginPolicies(sets), "", "  ")
		if err != nil {
			return err
		}
		return writePermissionsOutput(output, permissionsOutput)
	}

	var set permissionDeclaration
	pluginName := ""
	for name, value := range sets {
		pluginName, set = name, value
	}
	var output string
	switch permissionsFormat {
	case "terraform":
		aws, ok := set.Permissions["aws"]
		if !ok || (len(aws.Read) == 0 && len(aws.Mutate) == 0) {
			return fmt.Errorf("plugin %q does not declare AWS permissions; terraform output is AWS-specific", pluginName)
		}
		output = permissions.RenderAWSTerraform(aws.Read, aws.Mutate)
	case "json":
		b, err := json.MarshalIndent(pluginPolicy{
			Plugin:      pluginName,
			Permissions: set.Permissions,
		}, "", "  ")
		if err != nil {
			return err
		}
		output = string(b)
	default:
		return fmt.Errorf("unsupported format %q (want json, terraform)", permissionsFormat)
	}

	return writePermissionsOutput([]byte(output), permissionsOutput)
}

type pluginPolicy struct {
	Plugin      string                               `json:"plugin"`
	Permissions map[string]sdkmanifest.PermissionSet `json:"permissions"`
}

type permissionDeclaration struct {
	Permissions map[string]sdkmanifest.PermissionSet
}

func renderPluginPolicies(sets map[string]permissionDeclaration) map[string]pluginPolicy {
	out := make(map[string]pluginPolicy, len(sets))
	for name, set := range sets {
		out[name] = pluginPolicy{
			Plugin:      name,
			Permissions: set.Permissions,
		}
	}
	return out
}

func legacyPermissions(p registry.Permissions) map[string]sdkmanifest.PermissionSet {
	return map[string]sdkmanifest.PermissionSet{
		"aws":   {Read: p.AWS.Read, Mutate: p.AWS.Mutate},
		"gcp":   {Read: p.GCP.Read, Mutate: p.GCP.Mutate},
		"azure": {Read: p.Azure.Read, Mutate: p.Azure.Mutate},
	}
}

func writePermissionsOutput(output []byte, path string) error {
	if path != "" {
		if err := os.WriteFile(path, output, 0o644); err != nil {
			return err
		}
		fmt.Printf("Policy written to %s\n", path)
		return nil
	}
	fmt.Print(string(output))
	return nil
}

func readPermissionsManifest(path string) *registry.Manifest {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var m registry.Manifest
	if err := yaml.Unmarshal(data, &m); err != nil {
		return nil
	}
	return &m
}

func readSDKPermissionsManifest(path string) *sdkmanifest.Manifest {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	m, err := sdkmanifest.Parse(data)
	if err != nil {
		return nil
	}
	return m
}
