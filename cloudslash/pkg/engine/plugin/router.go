// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package plugin

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// ActivePlugin represents a plugin that has been loaded and is ready for use.
type ActivePlugin struct {
	DiscoveredPlugin
	Manifest *PluginManifest
}

// PluginRouter routes requests to plugins based on capabilities and regions.
type PluginRouter struct {
	byCapability map[string][]*ActivePlugin
	byProvider   map[string]*ActivePlugin
}

// NewPluginRouter creates a new PluginRouter.
func NewPluginRouter() *PluginRouter {
	return &PluginRouter{
		byCapability: make(map[string][]*ActivePlugin),
		byProvider:   make(map[string]*ActivePlugin),
	}
}

// RouteByCapability finds a plugin that supports the specified capability and region.
func (r *PluginRouter) RouteByCapability(capability, region string) (*ActivePlugin, error) {
	plugins, ok := r.byCapability[capability]
	if !ok || len(plugins) == 0 {
		return nil, fmt.Errorf("no plugin found with capability '%s'", capability)
	}

	// First try to find a plugin that supports the specific region
	for _, plugin := range plugins {
		if plugin.Manifest.SupportsRegion(region) {
			return plugin, nil
		}
	}

	return nil, fmt.Errorf("no plugin with capability %q supports region %q", capability, region)
}

// RouteByProvider finds a plugin by its provider name.
func (r *PluginRouter) RouteByProvider(provider string) (*ActivePlugin, error) {
	plugin, ok := r.byProvider[strings.ToLower(provider)]
	if !ok {
		return nil, fmt.Errorf("no plugin found for provider '%s'", provider)
	}
	return plugin, nil
}

// GetAllProviders returns all registered providers.
func (r *PluginRouter) GetAllProviders() []*ActivePlugin {
	providers := make([]*ActivePlugin, 0, len(r.byProvider))
	for _, plugin := range r.byProvider {
		providers = append(providers, plugin)
	}
	return providers
}

// InitializeRouter initializes the router with discovered plugins.
func (r *PluginRouter) InitializeRouter(ctx context.Context, discovered []DiscoveredPlugin) error {
	// Clear existing mappings
	r.byCapability = make(map[string][]*ActivePlugin)
	r.byProvider = make(map[string]*ActivePlugin)
	var manifestErrors []error

	// Process each discovered plugin
	for _, dp := range discovered {
		pluginDir := filepath.Dir(dp.BinaryPath)

		// Routing must use declared capabilities from a valid manifest.
		manifest, err := LoadManifest(pluginDir)
		if err != nil {
			manifestErrors = append(manifestErrors, fmt.Errorf("load manifest for %s: %w", dp.Name, err))
			continue
		}

		// Create active plugin
		activePlugin := &ActivePlugin{
			DiscoveredPlugin: dp,
			Manifest:         manifest,
		}

		// Register by provider name
		r.byProvider[strings.ToLower(dp.ProviderName)] = activePlugin

		// Capabilities are open-ended: community plugins may define new ones.
		for _, capability := range manifest.GetCapabilities() {
			if capability.Name != "" && !capability.Deprecated {
				r.byCapability[capability.Name] = append(r.byCapability[capability.Name], activePlugin)
			}
		}
	}

	if len(r.byProvider) == 0 && len(manifestErrors) > 0 {
		return errors.Join(manifestErrors...)
	}
	return nil
}
