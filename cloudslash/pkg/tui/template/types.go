// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package template

import (
	"context"
)

// Types for CloudSlash Template System

// LayoutElement represents a UI component in the template.
type LayoutElement struct {
	// ID is the internal identifier (e.g., "resource_header", "cost_badge")
	ID string

	// Type defines the type of UI element
	Type ElementTypes

	// Visible indicates if the element should be displayed
	Visible bool

	// Required indicates if the element cannot be hidden by plugins
	Required bool

	// Responsive indicates if the element adapts to width changes
	Responsive bool
}

// ElementTypes defines the types of UI elements supported by templates.
type ElementTypes string

const (
	// Header element displays the resource name and lineage
	ElementHeader ElementTypes = "header"

	// Summary provides a brief one-line summary
	ElementSummary ElementTypes = "summary"

	// Details renders detailed resource information
	ElementDetails ElementTypes = "details"

	// Metrics displays measurement fields in a table-like format
	ElementMetrics ElementTypes = "metrics"

	// CostBadge displays cost information with color coding
	ElementCostBadge ElementTypes = "cost_badge"

	// Actions shows action buttons below the resource detail
	ElementActions ElementTypes = "actions"

	// Connections displays cross-cloud connection information
	ElementConnections ElementTypes = "connections"

	// Footer renders footer information
	ElementFooter ElementTypes = "footer"
)

// ResourceMetadata provides classification information for resources.
type ResourceMetadata struct {
	// ID is the unique resource identifier
	ID string

	// Name is the human-readable name of the resource
	Name string

	// Type is the resource type (e.g., "aws/ec2_instance")
	Type string

	// Service is the service name (e.g., "ec2")
	Service string

	// Provider is the cloud provider (e.g., "aws")
	Provider string

	// Region is the AWS region where the resource resides
	Region string

	// Classification describes waste/compliance classification
	// Options: "waste", "compliance", "safe", "block"
	Classification string

	// Tags lists all resource tags
	Tags map[string]string

	// IsWaste indicates if the resource is identified as waste
	IsWaste bool

	// Lifecycle describes the resource lifecycle state
	// Options: "spot", "on_demand", "scheduled"
	Lifecycle string

	// CreatedAt timestamp for resource discovery
	CreatedAt string

	// LastModified timestamp for resource changes
	LastModified string
}

// CostBadgeConfig defines color thresholds for cost visualization.
// Plugins can only modify thresholds, not colors.
type CostBadgeConfig struct {
	// LowCostThreshold configures the minimum cost for "low" badge
	LowCostThreshold float64

	// MediumCostThreshold configures the minimum cost for "medium" badge
	MediumCostThreshold float64

	// HighCostThreshold configures the minimum cost for "high" badge
	HighCostThreshold float64

	// DisplayPrecision configures decimal places for cost display
	DisplayPrecision int
}

// MetricField defines a measurable metric that can be displayed.
type MetricField struct {
	// Name is the metric name (e.g., "cpu_utilization", "memory_bytes")
	Name string

	// Label is the human-readable label (e.g., "CPU Utilization")
	Label string

	// Value is a function that retrieves the metric value
	Value func(ctx context.Context, meta ResourceMetadata) (interface{}, error)

	// Unit is the unit of measurement
	Unit string

	// Format configures how the value is displayed
	// Options: "percentage", "bytes", "count", "duration", "text"
	Format string
}

// Template represents a complete UI template for a resource type.
type Template struct {
	// ResourceType is the resource type identifier (e.g., "aws/ec2_instance")
	ResourceType string

	// ResourceMetadata provides classification configuration
	ResourceMetadata ResourceMetadata

	// Layout defines the structural elements
	Layout LayoutSchema

	// CostBadge defines cost visualization thresholds
	CostBadge CostBadgeConfig

	// Metrics defines displayable metrics
	Metrics []MetricField

	// CustomFields allows plugin-specific metadata display
	CustomFields map[string]interface{}
}

// LayoutSchema defines the structural elements of a template.
// Plugins cannot change the active elements, only customize their display
// through the RenderContext.
type LayoutSchema struct {
	// Elements defines the fixed set of UI elements in the layout
	Elements []LayoutElement

	// SectionOrder defines the display order of elements (lower index = higher priority)
	SectionOrder []string
}

// RenderContext provides data needed for rendering a template.
type RenderContext struct {
	// ResourceMetadata is the metadata to render
	ResourceMetadata ResourceMetadata

	// Configuration passed from the plugin (injected via config)
	Config map[string]interface{}

	// Theme overrides for color customization (only allowed)
	Theme map[string]string

	// Width is the available screen width
	Width int

	// ScrollOffset is the vertical scroll position
	ScrollOffset int

	// Highlighted indicates if this row is currently highlighted
	Highlighted bool
}

// RenderResult contains the rendered output of a template.
type RenderResult struct {
	// Header renders the top section (resource name, lineage, etc.)
	Header string

	// Summary provides a one-line summary
	Summary string

	// Details renders the main content area
	Details string

	// Metrics renders all metrics in a table-like structure
	Metrics string

	// CostBadge renders the cost indicator with color coding
	CostBadge string

	// Actions renders the action buttons
	Actions []Action

	// Connections shows cross-cloud connections
	Connections string

	// Footer renders any footer information
	Footer string
}

// Action represents an action that can be performed on a resource.
// Only core actions are allowed - plugins cannot add new action types.
type Action struct {
	// ID is the unique action identifier
	ID string

	// Label is the human-readable label (e.g., "Restart", "Delete")
	Label string

	// ShortLabel is a single-character shortcut (e.g., "r", "d")
	ShortLabel string

	// Description explains what the action does
	Description string

	// Dangerous indicates if the action could harm the system
	Dangerous bool

	// RequiresConfirmation is true if user confirmation is needed
	RequiresConfirmation bool

	// Enabled determines if the action is available
	Enabled bool
}

// ─── Core Actions ───────────────────────────────────────────────────────────

// ActionDetails - View detailed information about the resource
var ActionDetails = Action{
	ID:                   "details",
	Label:                "Details",
	ShortLabel:           "d",
	Description:          "View detailed information about this resource",
	Dangerous:            false,
	RequiresConfirmation: false,
	Enabled:              true,
}

// ActionQuarantine - Mark resource for cost savings
var ActionQuarantine = Action{
	ID:                   "quarantine",
	Label:                "Quarantine",
	ShortLabel:           "q",
	Description:          "Mark for cost savings (essential only)",
	Dangerous:            true,
	RequiresConfirmation: true,
	Enabled:              true,
}

// ActionIgnore - Mark resource as safe to ignore
var ActionIgnore = Action{
	ID:                   "ignore",
	Label:                "Ignore",
	ShortLabel:           "i",
	Description:          "Mark as safe to ignore",
	Dangerous:            false,
	RequiresConfirmation: false,
	Enabled:              true,
}

// ActionRules - View remediation rules
var ActionRules = Action{
	ID:                   "rules",
	Label:                "Rules",
	ShortLabel:           "r",
	Description:          "View remediation rules and guidelines",
	Dangerous:            false,
	RequiresConfirmation: false,
	Enabled:              true,
}

// ↓ registry helpers (moved from registry.go for circular dependency avoidance)

// CopyToTemplate converts a FallbackTemplate to a non-pointer Template.
func (ft *FallbackTemplate) CopyToTemplate() *Template {
	return &Template{
		ResourceMetadata: ft.ResourceMetadata,
		Layout:           ft.Layout,
		CostBadge:        ft.CostBadge,
		Metrics:          ft.DefaultMetrics,
		CustomFields:     make(map[string]interface{}),
	}
}
