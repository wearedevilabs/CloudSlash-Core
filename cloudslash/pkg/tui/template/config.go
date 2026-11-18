// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package template

import (
	"encoding/json"
	"fmt"
	"sync"

	"gopkg.in/yaml.v3"
)

// Config holds plugin configuration for templates.
// This is loaded from plugin configuration files and used to customize
// how templates render for specific plugins.
type Config struct {
	mu       sync.RWMutex
	sections map[string]SectionConfig
}

// SectionConfig defines configuration for a specific template section.
type SectionConfig struct {
	// ResourceTypes specifies which resource types this config applies to
	ResourceTypes []string

	// Layout overrides for specific elements
	LayoutOverrides map[string]LayoutOverride

	// CostBadge overrides for specific thresholds
	CostBadgeOverrides CostBadgeOverrides

	// CustomFields allows plugin-specific extensions
	CustomFields map[string]interface{}
}

// LayoutOverride modifies a specific layout element.
type LayoutOverride struct {
	// Visible determines if the element is shown
	Visible *bool

	// Responsive indicates if the element adapts to width changes
	Responsive *bool
}

// CostBadgeOverrides allows modifying threshold values.
type CostBadgeOverrides struct {
	// LowCostThreshold configures the minimum cost for "low" badge
	LowCostThreshold *float64

	// MediumCostThreshold configures the minimum cost for "medium" badge
	MediumCostThreshold *float64

	// HighCostThreshold configures the minimum cost for "high" badge
	HighCostThreshold *float64

	// DisplayPrecision configures decimal places for cost display
	DisplayPrecision *int
}

// PluginConfig represents a complete plugin configuration.
type PluginConfig struct {
	// Name is the plugin identifier (e.g., "aws-plugin", "azure-plugin")
	Name string

	// Version is the plugin version
	Version string

	// Description describes what the plugin does
	Description string

	// Sections defines template configurations organized by resource type
	Sections map[string]SectionConfig

	// GlobalDefaults apply to all resource types
	GlobalDefaults SectionConfig
}

// NewConfig creates a new template configuration with an empty sections map.
func NewConfig() *Config {
	return &Config{
		sections: make(map[string]SectionConfig),
	}
}

// LoadConfig loads configuration from JSON bytes.
func (c *Config) LoadConfig(data []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	var config PluginConfig
	if err := json.Unmarshal(data, &config); err != nil {
		return fmt.Errorf("failed to unmarshal JSON config: %w", err)
	}

	// Apply global defaults first - create wildcard for all resource types
	for _, resType := range config.GlobalDefaults.ResourceTypes {
		wildcard := resType + "*"
		c.sections[wildcard] = config.GlobalDefaults
	}

	// Then apply section-specific configs
	for resType, section := range config.Sections {
		c.sections[resType] = section
	}

	return nil
}

// LoadConfigYAML loads configuration from YAML bytes.
func (c *Config) LoadConfigYAML(data []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	var config PluginConfig
	if err := yaml.Unmarshal(data, &config); err != nil {
		return fmt.Errorf("failed to unmarshal YAML config: %w", err)
	}

	// Apply global defaults first - create wildcard for all resource types
	for _, resType := range config.GlobalDefaults.ResourceTypes {
		wildcard := resType + "*"
		c.sections[wildcard] = config.GlobalDefaults
	}

	// Then apply section-specific configs
	for resType, section := range config.Sections {
		c.sections[resType] = section
	}

	return nil
}

// Merge merges another Config into this one.
// Section configs from the argument take precedence.
func (c *Config) Merge(other *Config) error {
	if other == nil {
		return nil
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	// Copy other's sections into this one
	for key, section := range other.sections {
		c.sections[key] = section
	}

	return nil
}

// GetSection returns the section config for a given resource type.
func (c *Config) GetSection(resourceType string) SectionConfig {
	c.mu.RLock()
	defer c.mu.RUnlock()

	// Look for exact match first
	if section, exists := c.sections[resourceType]; exists {
		return section
	}

	// Look for wildcard match (*)
	for key, section := range c.sections {
		if len(key) > 0 && key[len(key)-1] == '*' {
			return section
		}
	}

	// Return empty config
	return SectionConfig{}
}

// SetSection sets or updates a section config.
func (c *Config) SetSection(section SectionConfig) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if len(section.ResourceTypes) == 0 {
		return fmt.Errorf("resource types cannot be empty")
	}

	for _, resourceType := range section.ResourceTypes {
		c.sections[resourceType] = section
	}

	return nil
}

// DeleteSection removes a section config.
func (c *Config) DeleteSection(resourceType string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	delete(c.sections, resourceType)

	// Also remove wildcard matches of the same pattern
	for key := range c.sections {
		if key == resourceType || (len(key) > 0 && key[len(key)-1] == '*') {
			delete(c.sections, key)
		}
	}
}

// GetSections returns all registered sections.
func (c *Config) GetSections() map[string]SectionConfig {
	c.mu.RLock()
	defer c.mu.RUnlock()

	// Return a copy to prevent external mutation
	return copySectionMap(c.sections)
}

// HasConfigFor returns true if there is any configuration for the given resource type.
func (c *Config) HasConfigFor(resourceType string) bool {
	return len(c.GetSection(resourceType).ResourceTypes) > 0
}

// ApplyToTemplate applies plugin configuration to a template.
// Returns the template with overrides applied.
func (c *Config) ApplyToTemplate(resourceType string, template *Template) (*Template, error) {
	section := c.GetSection(resourceType)
	if len(section.ResourceTypes) == 0 {
		return template, nil // No override needed
	}

	// Create a copy of the template to avoid mutating the original
	overrides := template.Copy()

	// Apply layout overrides
	if section.LayoutOverrides != nil {
		overrides.applyLayoutOverrides(section.LayoutOverrides)
	}

	// Apply cost badge overrides
	if section.CostBadgeOverrides.LowCostThreshold != nil {
		overrides.CostBadge.LowCostThreshold = *section.CostBadgeOverrides.LowCostThreshold
	}
	if section.CostBadgeOverrides.MediumCostThreshold != nil {
		overrides.CostBadge.MediumCostThreshold = *section.CostBadgeOverrides.MediumCostThreshold
	}
	if section.CostBadgeOverrides.HighCostThreshold != nil {
		overrides.CostBadge.HighCostThreshold = *section.CostBadgeOverrides.HighCostThreshold
	}
	if section.CostBadgeOverrides.DisplayPrecision != nil {
		overrides.CostBadge.DisplayPrecision = *section.CostBadgeOverrides.DisplayPrecision
	}

	// Merge custom fields (if any)
	// Note: Custom fields are stored in the template, not the config object

	return overrides, nil
}

// Validate validates the entire configuration.
func (c *Config) Validate() error {
	c.mu.RLock()
	defer c.mu.RUnlock()

	for resourceType, section := range c.sections {
		if err := section.Validate(); err != nil {
			return fmt.Errorf("section config for %s: %w", resourceType, err)
		}
	}

	return nil
}

// ToJSON converts the configuration to JSON bytes.
func (c *Config) ToJSON() ([]byte, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	// Build a config object for serialization
	config := &PluginConfig{
		Name:     "template-config",
		Version:  "1.0.0",
		Sections: c.sections,
		GlobalDefaults: SectionConfig{
			ResourceTypes: []string{"*"}, // Wildcard for all resource types
		},
	}

	return json.MarshalIndent(config, "", "  ")
}

// Validation rules for SectionConfig

func (sc SectionConfig) Validate() error {
	if len(sc.ResourceTypes) == 0 {
		return fmt.Errorf("resource types cannot be empty")
	}

	// Validate each resource type
	for _, resType := range sc.ResourceTypes {
		if resType == "" {
			return fmt.Errorf("resource type cannot be empty")
		}
		if len(resType) > 100 {
			return fmt.Errorf("resource type exceeds maximum length of 100")
		}
	}

	// Validate layout overrides
	if sc.LayoutOverrides != nil {
		for elementID, override := range sc.LayoutOverrides {
			if err := override.Validate(); err != nil {
				return fmt.Errorf("layout override for element %s: %w", elementID, err)
			}
		}
	}

	return nil
}

func (lo LayoutOverride) Validate() error {
	// LayoutOverride does not have a Required field
	return nil
}

// Helper functions

func copySectionMap(src map[string]SectionConfig) map[string]SectionConfig {
	// Return a copy to prevent external mutation
	result := make(map[string]SectionConfig)
	for k, v := range src {
		result[k] = v
	}
	return result
}

// TemplateCopy copies a template to avoid mutation
func (t *Template) Copy() *Template {
	// Deep copy the custom fields
	customFieldsCopy := make(map[string]interface{})
	for k, v := range t.CustomFields {
		customFieldsCopy[k] = v
	}

	return &Template{
		ResourceType:     t.ResourceType,
		ResourceMetadata: t.ResourceMetadata,
		Layout:           t.Layout,
		CostBadge:        t.CostBadge,
		Metrics:          t.Metrics,
		CustomFields:     customFieldsCopy,
	}
}

func (t *Template) applyLayoutOverrides(overrides map[string]LayoutOverride) {
	for elementID, override := range overrides {
		for i := range t.Layout.Elements {
			if t.Layout.Elements[i].ID == elementID {
				if override.Visible != nil {
					t.Layout.Elements[i].Visible = *override.Visible
				}
				if override.Responsive != nil {
					t.Layout.Elements[i].Responsive = *override.Responsive
				}
				break
			}
		}
	}
}
