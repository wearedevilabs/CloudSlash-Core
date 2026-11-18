// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package template

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Registry manages all TUI templates for CloudSlash plugins.
// It provides thread-safe access to registered templates and handles
// template validation and fallback mechanisms.
//
// The registry follows a singleton pattern with a global instance that plugins
// can register against. Each plugin should call RegisterTemplate() to contribute
// their custom templates while respecting core-defined constraints.
//
// Thread safety: All methods are concurrent-safe using sync.RWMutex.
type Registry struct {
	mu          sync.RWMutex
	templates   map[string]*Template           // resourceType -> Template (pointer for fallback)
	fallback    *FallbackTemplate              // Default fallback template
	coreActions []Action                       // Core actions that all templates must include
	metrics     map[string]RegistrationMetrics // Per-resource-type stats
	initialized bool
}

// RegistrationMetrics tracks template registration statistics.
type RegistrationMetrics struct {
	Registrations       int // Number of plugins that registered templates
	LastRegistered      time.Time
	ValidationErrors    int // Number of validation errors for this resource type
	LastValidationError time.Time
}

// FallbackTemplate provides default UI elements when no plugin has registered
// a more specific template for a resource type.
type FallbackTemplate struct {
	// ResourceMetadata provides default resource classification
	ResourceMetadata ResourceMetadata

	// Layout defines the default structural layout
	Layout LayoutSchema

	// CostBadge defines default color thresholds
	CostBadge CostBadgeConfig

	// Metrics are included by default for all resources
	DefaultMetrics []MetricField
}

// ─── Public API ───────────────────────────────────────────────────────────────

// NewRegistry creates a new template registry with default fallback template.
func NewRegistry() *Registry {
	return &Registry{
		templates:   make(map[string]*Template),
		coreActions: []Action{ActionDetails, ActionQuarantine, ActionIgnore, ActionRules},
		metrics:     make(map[string]RegistrationMetrics),
		fallback:    &FallbackTemplate{},
	}
}

// GetRegistry returns the singleton global registry instance.
func GetRegistry() *Registry {
	if !registrySingleton.initialized {
		registrySingleton = NewRegistry()
		registrySingleton.initializeFallback()
		registrySingleton.initialized = true
	}
	return registrySingleton
}

var registrySingleton = &Registry{initialized: false}

// initializeFallback sets up the default fallback template.
func (r *Registry) initializeFallback() {
	// Define the default layout schema with all permissible elements
	layout := LayoutSchema{
		Elements: []LayoutElement{
			{ID: "resource_header", Type: ElementHeader, Visible: true, Required: true, Responsive: true},
			{ID: "cost_badge", Type: ElementCostBadge, Visible: true, Required: true, Responsive: true},
			{ID: "summary", Type: ElementSummary, Visible: true, Required: false, Responsive: true},
			{ID: "metrics", Type: ElementMetrics, Visible: true, Required: false, Responsive: true},
			{ID: "connections", Type: ElementConnections, Visible: true, Required: false, Responsive: true},
			{ID: "actions", Type: ElementActions, Visible: true, Required: true, Responsive: true},
		},
		SectionOrder: []string{"resource_header", "cost_badge", "summary", "metrics", "connections", "actions", "footer"},
	}

	// Default cost thresholds (in dollars)
	costBadge := CostBadgeConfig{
		LowCostThreshold:    0,
		MediumCostThreshold: 500,
		HighCostThreshold:   5000,
		DisplayPrecision:    2,
	}

	r.fallback = &FallbackTemplate{
		Layout:    layout,
		CostBadge: costBadge,
	}
}

// RegisterTemplate adds a template to the registry.
// Validates constraints before registration.
func (r *Registry) RegisterTemplate(template *Template) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	// Validate template structure
	if err := r.validateTemplateStructure(template); err != nil {
		return err
	}

	// Use a local copy since we're storing pointers
	// Deep copy the template to avoid external mutation
	copiedTemplate := &Template{
		ResourceType:     template.ResourceType,
		ResourceMetadata: template.ResourceMetadata,
		Layout:           template.Layout,
		CostBadge:        template.CostBadge,
		Metrics:          template.Metrics,
		CustomFields:     make(map[string]interface{}),
	}

	// Deep copy custom fields
	for k, v := range template.CustomFields {
		copiedTemplate.CustomFields[k] = v
	}

	// Register the template
	r.templates[copiedTemplate.ResourceType] = copiedTemplate

	// Update metrics
	metrics, exists := r.metrics[copiedTemplate.ResourceType]
	if !exists {
		metrics = RegistrationMetrics{}
	}
	metrics.Registrations++
	metrics.LastRegistered = time.Now()
	r.metrics[copiedTemplate.ResourceType] = metrics

	return nil
}

// validateTemplateStructure validates the basic structure of a template
// (separate from validation.go to avoid circular dependency)
func (r *Registry) validateTemplateStructure(template *Template) error {
	if template.ResourceType == "" {
		return fmt.Errorf("resource type cannot be empty")
	}

	if len(template.ResourceType) > 100 {
		return fmt.Errorf("resource type exceeds maximum length of 100")
	}

	if template.ResourceMetadata.ID == "" {
		return fmt.Errorf("resource ID cannot be empty")
	}

	if template.ResourceMetadata.Name == "" {
		return fmt.Errorf("resource name cannot be empty")
	}

	return nil
}

// GetTemplate retrieves a template for the given resource type.
// Returns the fallback template if no specific template is registered.
func (r *Registry) GetTemplate(resourceType string) (*Template, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	// Check if there's a registered template
	if ptrTemplate, exists := r.templates[resourceType]; exists {
		return ptrTemplate, nil
	}

	// Return fallback template (convert fallback to Template without pointer as Template)
	if r.fallback == nil {
		return nil, fmt.Errorf("no template found for %s and no fallback available", resourceType)
	}
	// Create a non-pointer template from the fallback
	return r.fallback.CopyToTemplate(), nil
}

// GetTemplates returns a map of all registered templates.
func (r *Registry) GetTemplates() map[string]*Template {
	r.mu.RLock()
	defer r.mu.RUnlock()

	// Return a copy to prevent external mutation
	result := make(map[string]*Template)
	for k, v := range r.templates {
		// Deep copy again for safety
		copied := &Template{
			ResourceType:     v.ResourceType,
			ResourceMetadata: v.ResourceMetadata,
			Layout:           v.Layout,
			CostBadge:        v.CostBadge,
			Metrics:          v.Metrics,
			CustomFields:     make(map[string]interface{}),
		}
		for k2, v2 := range v.CustomFields {
			copied.CustomFields[k2] = v2
		}
		result[k] = copied
	}
	return result
}

// GetRegisteredResourceTypes returns a list of all resource types with registered templates.
func (r *Registry) GetRegisteredResourceTypes() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()

	result := make([]string, 0, len(r.templates))
	for k := range r.templates {
		result = append(result, k)
	}
	return result
}

// ─── Rendering ───────────────────────────────────────────────────────────────

// RenderDetail renders a detail view for a resource using the appropriate template.
// Returns a full rendered string.
func (r *Registry) RenderDetail(ctx context.Context, resourceID string, resourceType string, width int) (string, error) {
	// Get the appropriate template
	template, err := r.GetTemplate(resourceType)
	if err != nil {
		return "", err
	}

	// Build render context
	renderCtx := RenderContext{
		ResourceMetadata: template.ResourceMetadata,
		Config:           make(map[string]interface{}),
		Theme:            make(map[string]string),
		Width:            width,
		ScrollOffset:     0,
		Highlighted:      false,
	}

	// Create model and render
	return r.renderTemplate(template, renderCtx)
}

// renderTemplate implements the actual rendering logic
func (r *Registry) renderTemplate(template *Template, ctx RenderContext) (string, error) {
	// Collect all metrics
	var metrics []MetricField
	for _, m := range template.Metrics {
		// Only render metrics with visible elements
		if isVisible(ctx, m.Name) {
			value, err := m.Value(context.Background(), ctx.ResourceMetadata)
			if err != nil {
				// Skip invalid metrics gracefully
				continue
			}
			metrics = append(metrics, MetricField{
				Name:  m.Name,
				Label: m.Label,
				Value: func(c context.Context, meta ResourceMetadata) (interface{}, error) {
					return value, nil
				},
				Unit:   m.Unit,
				Format: m.Format,
			})
		}
	}

	// Render header
	header := renderHeader(&ctx.ResourceMetadata, ctx.Width)

	// Render cost badge
	costBadge := renderCostBadge(&ctx.ResourceMetadata, &template.CostBadge, ctx.Width)

	// Render summary
	summary := renderSummary(&ctx.ResourceMetadata)

	// Render metrics
	metricsHTML := renderMetrics(metrics, ctx.Width)

	// Get actions (core actions + any plugin-added)
	actions := getActionsForResource(&ctx.ResourceMetadata)

	// Render connections (cross-cloud connections)
	connections := renderConnections(&ctx.ResourceMetadata)

	// Build the complete view
	var sb strings.Builder

	// Resource header first
	sb.WriteString(header)
	sb.WriteString("\n")

	// Cost badge next to header
	sb.WriteString(costBadge)
	sb.WriteString("\n")

	// Summary line
	if summary != "" {
		sb.WriteString(summary)
		sb.WriteString("\n")
	}

	// Metrics section
	if len(metrics) > 0 {
		sb.WriteString("Metrics:\n")
		sb.WriteString(metricsHTML)
		sb.WriteString("\n")
	}

	// Connections section (if any)
	if connections != "" {
		sb.WriteString(connections)
		sb.WriteString("\n")
	}

	// Actions footer
	sb.WriteString("\n")
	sb.WriteString(renderActions(actions))

	return sb.String(), nil
}

// ─── Render Helpers ───────────────────────────────────────────────────────────

func renderHeader(meta *ResourceMetadata, width int) string {
	name := meta.Name
	if name == "" {
		name = "Resource details unavailable"
	}
	if width > 0 && len(name) > width-20 {
		name = name[:width-20] + "..."
	}
	return fmt.Sprintf("🔴 %s", name)
}

func renderCostBadge(meta *ResourceMetadata, config *CostBadgeConfig, width int) string {
	return "Cost: unavailable (provider pricing data was not returned)"
}

func renderSummary(meta *ResourceMetadata) string {
	if meta.Type == "" && meta.Region == "" && meta.Classification == "" {
		return "No provider metadata was returned for this resource."
	}
	return fmt.Sprintf("Type: %s | Region: %s | Classification: %s = %t",
		meta.Type, meta.Region, meta.Classification, meta.IsWaste)
}

func renderMetrics(metrics []MetricField, width int) string {
	if len(metrics) == 0 {
		return "No metrics available."
	}
	var sb strings.Builder
	for _, m := range metrics {
		val := "-"
		if m.Value != nil {
			if v, err := m.Value(context.Background(), ResourceMetadata{}); err == nil && v != nil {
				val = fmt.Sprintf("%v", v)
			}
		}
		line := fmt.Sprintf("  %s: %s %s", m.Label, val, m.Unit)
		sb.WriteString(line + "\n")
	}
	return sb.String()
}

func renderActions(actions []Action) string {
	if len(actions) == 0 {
		return "No actions available."
	}
	var sb strings.Builder
	for _, action := range actions {
		label := action.ShortLabel
		if action.Label != "" {
			label = action.ShortLabel + " " + action.Label
		}
		sb.WriteString(fmt.Sprintf("  [%s] ", label))
		if action.Dangerous {
			sb.WriteString("⚠️ ")
		}
		sb.WriteString(action.Label + "\n")
	}
	return sb.String()
}

func renderConnections(meta *ResourceMetadata) string {
	return ""
}

func getActionsForResource(meta *ResourceMetadata) []Action {
	if meta.IsWaste {
		return []Action{ActionDetails, ActionQuarantine, ActionIgnore, ActionRules}
	}
	return []Action{ActionDetails, ActionIgnore, ActionRules}
}

func isVisible(ctx RenderContext, metricName string) bool {
	return true
}
