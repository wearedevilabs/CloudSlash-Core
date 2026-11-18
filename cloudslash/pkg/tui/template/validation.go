// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package template

import (
	"fmt"
	"regexp"
	"strings"
)

// Validator performs comprehensive validation of templates and configurations.
// It ensures that all templates respect core-defined constraints before registration.
type Validator struct {
	r *Registry
}

// NewValidator creates a new validator for a given registry.
func NewValidator(r *Registry) *Validator {
	return &Validator{r: r}
}

// ValidateTemplate performs a comprehensive validation of a template.
// Returns nil on success, or a detailed error describing any violations.
func (v *Validator) ValidateTemplate(template Template) error {
	// Run all validation checks
	// 1. Basic structure validation
	if err := v.validateBasicStructure(template); err != nil {
		return err
	}

	// 2. Resource metadata validation
	if err := v.validateResourceMetadata(&template.ResourceMetadata); err != nil {
		return err
	}

	// 3. Layout structure validation
	if err := v.validateLayoutStructure(&template.Layout); err != nil {
		return err
	}

	// 4. Section order validation
	if err := v.validateSectionOrder(&template.Layout); err != nil {
		return err
	}

	// 5. Element presence validation
	if err := v.validateRequiredElements(&template.Layout); err != nil {
		return err
	}

	// 6. Cost badge validation
	if err := v.validateCostThresholds(&template.CostBadge); err != nil {
		return err
	}

	// 7. Metrics validation
	for i, metric := range template.Metrics {
		if err := v.validateMetric(&metric, i); err != nil {
			return err
		}
	}

	// 8. Custom fields validation
	if err := v.validateCustomFields(template.CustomFields); err != nil {
		return err
	}

	// 9. Allowed protocols validation
	if err := v.validateAllowedProtocols(template); err != nil {
		return err
	}

	return nil
}

// validateBasicStructure validates the template's basic structure.
func (v *Validator) validateBasicStructure(template Template) error {
	if template.ResourceType == "" {
		return &TemplateValidationError{
			TemplateType: template.ResourceType,
			Field:        "ResourceType",
			Message:      "resource type cannot be empty",
		}
	}

	if len(template.ResourceType) > 100 {
		return &TemplateValidationError{
			TemplateType: template.ResourceType,
			Field:        "ResourceType",
			Message:      "resource type exceeds maximum allowed length of 100 characters",
		}
	}

	// Validate resource type follows naming convention
	if !matchResourceTypeName(template.ResourceType) {
		return &ValidationError{
			Name:  "Template",
			Field: "ResourceType",
			Limit: -1,
			Value: template.ResourceType,
			Message: fmt.Sprintf(
				"resource type '%s' must follow format '<provider>/<resource_type>' (e.g., 'aws/ec2_instance', 'aws/s3_bucket')",
				template.ResourceType,
			),
		}
	}

	// Validate resource ID format
	if !validateResourceID(template.ResourceMetadata.ID) {
		return &TemplateValidationError{
			TemplateType: template.ResourceType,
			Field:        "ResourceMetadata.ID",
			Message:      "resource ID must be a valid alphanumeric identifier",
		}
	}

	// Validate resource name is not empty
	if template.ResourceMetadata.Name == "" {
		return &TemplateValidationError{
			TemplateType: template.ResourceType,
			Field:        "ResourceMetadata.Name",
			Message:      "resource name cannot be empty",
		}
	}

	if len(template.ResourceMetadata.Name) > 200 {
		return &TemplateValidationError{
			TemplateType: template.ResourceType,
			Field:        "ResourceMetadata.Name",
			Message:      "resource name exceeds maximum length of 200 characters",
		}
	}

	return nil
}

// validateResourceMetadata validates resource metadata.
func (v *Validator) validateResourceMetadata(meta *ResourceMetadata) error {
	if meta.Type == "" {
		return &TemplateValidationError{
			TemplateType: "resource",
			Field:        "Type",
			Message:      "resource type cannot be empty",
		}
	}

	// Validate provider name is from allowed providers
	if !isValidProvider(meta.Provider) {
		return &TemplateValidationError{
			TemplateType: meta.Type,
			Field:        "Provider",
			Message:      fmt.Sprintf("unrecognized provider '%s', allowed providers are: aws, azure, gcp, kubernetes", meta.Provider),
		}
	}

	// Validate region format
	if meta.Region != "" && !isValidRegion(meta.Region) {
		return &TemplateValidationError{
			TemplateType: meta.Type,
			Field:        "Region",
			Message:      fmt.Sprintf("invalid region format: '%s'", meta.Region),
		}
	}

	// Validate classification
	if meta.Classification != "" && !isValidClassification(meta.Classification) {
		return &TemplateValidationError{
			TemplateType: meta.Type,
			Field:        "Classification",
			Message:      fmt.Sprintf("invalid classification '%s', must be one of: waste, compliance, safe, block", meta.Classification),
		}
	}

	// Validate lifecycle state
	if meta.Lifecycle != "" && !isValidLifecycle(meta.Lifecycle) {
		return &TemplateValidationError{
			TemplateType: meta.Type,
			Field:        "Lifecycle",
			Message:      fmt.Sprintf("invalid lifecycle state '%s', must be one of: spot, on_demand, scheduled", meta.Lifecycle),
		}
	}

	return nil
}

// validateLayoutStructure validates the layout structure.
func (v *Validator) validateLayoutStructure(layout *LayoutSchema) error {
	if len(layout.Elements) == 0 {
		return &TemplateValidationError{
			TemplateType: "layout",
			Field:        "Elements",
			Message:      "layout must contain at least one element",
		}
	}

	// Check for duplicate element IDs
	idCount := make(map[string]int)
	for _, element := range layout.Elements {
		if element.ID == "" {
			return &TemplateValidationError{
				TemplateType: "layout",
				Field:        "Elements[].ID",
				Message:      "element ID cannot be empty",
			}
		}
		idCount[element.ID]++
		if idCount[element.ID] > 1 {
			return &TemplateValidationError{
				TemplateType: "layout",
				Field:        "Elements[].ID",
				Message:      fmt.Sprintf("element ID '%s' is not unique", element.ID),
			}
		}

		// Validate element type
		if !isValidElementType(element.Type) {
			return &TemplateValidationError{
				TemplateType: "layout",
				Field:        "Elements[].Type",
				Message:      fmt.Sprintf("invalid element type '%s'", element.Type),
			}
		}

		// Validate element visibility logic
		if element.Required && !element.Visible {
			return &TemplateValidationError{
				TemplateType: "layout",
				Field:        fmt.Sprintf("Elements[%s].Required", element.ID),
				Message:      "required elements must be visible (visible=true)",
			}
		}
	}

	return nil
}

// validateSectionOrder validates the section order array.
func (v *Validator) validateSectionOrder(layout *LayoutSchema) error {
	if len(layout.SectionOrder) == 0 {
		return &TemplateValidationError{
			TemplateType: "layout",
			Field:        "SectionOrder",
			Message:      "section order cannot be empty",
		}
	}

	// Check that all elements in SectionOrder exist in Elements
	elementsMap := make(map[string]bool)
	for _, element := range layout.Elements {
		elementsMap[element.ID] = true
	}

	for i, id := range layout.SectionOrder {
		if !elementsMap[id] {
			return &TemplateValidationError{
				TemplateType: "layout",
				Field:        fmt.Sprintf("SectionOrder[%d]", i),
				Message:      fmt.Sprintf("section order references non-existent element ID: '%s'", id),
			}
		}
	}

	// Validate uniqueness of section order
	orderMap := make(map[string]bool)
	for _, id := range layout.SectionOrder {
		if orderMap[id] {
			return &TemplateValidationError{
				TemplateType: "layout",
				Field:        "SectionOrder",
				Message:      fmt.Sprintf("section order contains duplicate element ID: '%s'", id),
			}
		}
		orderMap[id] = true
	}

	return nil
}

// validateRequiredElements ensures all core-required elements are present.
func (v *Validator) validateRequiredElements(layout *LayoutSchema) error {
	coreRequired := map[string]bool{
		"resource_header": true,
		"cost_badge":      true,
		"actions":         true,
	}

	for _, element := range layout.Elements {
		if coreRequired[element.ID] && !element.Required {
			return &TemplateValidationError{
				TemplateType: "layout",
				Field:        fmt.Sprintf("Elements[%s].Required", element.ID),
				Message:      fmt.Sprintf("core-required element '%s' must be marked as Required=true", element.ID),
			}
		}
	}

	return nil
}

// validateCostThresholds validates cost badge thresholds.
func (v *Validator) validateCostThresholds(config *CostBadgeConfig) error {
	// Check thresholds are in ascending order
	if config.MediumCostThreshold < config.LowCostThreshold {
		return &TemplateValidationError{
			TemplateType: "cost_badge",
			Field:        "MediumCostThreshold",
			Message:      "MediumCostThreshold must be >= LowCostThreshold",
		}
	}

	if config.HighCostThreshold < config.MediumCostThreshold {
		return &TemplateValidationError{
			TemplateType: "cost_badge",
			Field:        "HighCostThreshold",
			Message:      "HighCostThreshold must be >= MediumCostThreshold",
		}
	}

	// Validate precision is within range
	if config.DisplayPrecision < 0 || config.DisplayPrecision > 4 {
		return &TemplateValidationError{
			TemplateType: "cost_badge",
			Field:        "DisplayPrecision",
			Message:      "DisplayPrecision must be between 0 and 4 inclusive",
		}
	}

	return nil
}

// validateMetric validates a single metric field.
func (v *Validator) validateMetric(metric *MetricField, index int) error {
	if metric.Name == "" {
		return &ValidationError{
			Name:    "MetricField",
			Field:   fmt.Sprintf("Metrics[%d].Name", index),
			Limit:   0,
			Value:   "<empty>",
			Message: "metric field name cannot be empty",
		}
	}

	// Validate metric name format
	if !matchResourceTypeName(metric.Name) {
		return &ValidationError{
			Name:  "MetricField",
			Field: fmt.Sprintf("Metrics[%d].Name", index),
			Limit: 50,
			Value: metric.Name,
			Message: fmt.Sprintf(
				"metric name '%s' must follow format '<provider>/<metric_name>' or be a core-defined metric",
				metric.Name,
			),
		}
	}

	if len(metric.Name) > 50 {
		return &ValidationError{
			Name:    "MetricField",
			Field:   fmt.Sprintf("Metrics[%d].Name", index),
			Limit:   50,
			Value:   metric.Name,
			Message: "metric name exceeds maximum length of 50 characters",
		}
	}

	if metric.Label == "" {
		return &ValidationError{
			Name:    "MetricField",
			Field:   fmt.Sprintf("Metrics[%d].Label", index),
			Limit:   0,
			Value:   "<empty>",
			Message: "metric label cannot be empty",
		}
	}

	if metric.Label != "" && len(metric.Label) > 80 {
		return &ValidationError{
			Name:    "MetricField",
			Field:   fmt.Sprintf("Metrics[%d].Label", index),
			Limit:   80,
			Value:   metric.Label,
			Message: "metric label exceeds maximum length of 80 characters",
		}
	}

	if metric.Unit != "" && len(metric.Unit) > 20 {
		return &ValidationError{
			Name:    "MetricField",
			Field:   fmt.Sprintf("Metrics[%d].Unit", index),
			Limit:   20,
			Value:   metric.Unit,
			Message: "metric unit exceeds maximum length of 20 characters",
		}
	}

	// Validate metric format
	if metric.Format != "" && !isValidMetricFormat(metric.Format) {
		return &ValidationError{
			Name:  "MetricField",
			Field: fmt.Sprintf("Metrics[%d].Format", index),
			Limit: -1,
			Value: metric.Format,
			Message: fmt.Sprintf(
				"invalid metric format '%s', must be one of: percentage, bytes, count, duration, text",
				metric.Format,
			),
		}
	}

	// Validate value function is not nil
	if metric.Value == nil {
		return &ValidationError{
			Name:    "MetricField",
			Field:   fmt.Sprintf("Metrics[%d].Value", index),
			Limit:   0,
			Value:   nil,
			Message: "metric value function cannot be nil",
		}
	}

	return nil
}

// validateCustomFields validates custom fields.
func (v *Validator) validateCustomFields(customFields map[string]interface{}) error {
	if customFields == nil {
		return nil
	}

	for key := range customFields {
		// Validate key does not conflict with core elements
		if !isValidCustomFieldKey(key) {
			return &TemplateValidationError{
				TemplateType: "custom_fields",
				Field:        key,
				Message:      fmt.Sprintf("custom field name '%s' conflicts with reserved element", key),
			}
		}

		// Validate value types
		value := customFields[key]
		switch t := value.(type) {
		case string:
			if len(t) > 5000 {
				return &TemplateValidationError{
					TemplateType: "custom_fields",
					Field:        key,
					Message:      "custom field value exceeds maximum length of 5000 characters",
				}
			}
		case int, int32, int64, float32, float64:
			// Numeric types are fine
		case []byte:
			// For safety, limit bytes length
			if len(t) > 10000 {
				return &TemplateValidationError{
					TemplateType: "custom_fields",
					Field:        key,
					Message:      "custom field value exceeds maximum length of 10KB",
				}
			}
		case map[string]interface{}:
			// Nested structures are okay but recursively validate
			if err := v.validateCustomFields(t); err != nil {
				return err
			}
		default:
			return &TemplateValidationError{
				TemplateType: "custom_fields",
				Field:        key,
				Message:      fmt.Sprintf("custom field value type '%T' not supported", value),
			}
		}
	}

	return nil
}

// validateAllowedProtocols ensures no forbidden patterns are used.
func (v *Validator) validateAllowedProtocols(template Template) error {
	customFields := template.CustomFields
	if customFields == nil {
		return nil
	}

	// Check for forbidden patterns in custom fields
	fory := map[string]bool{
		"layout_modify":      true,
		"add_element":        true,
		"remove_element":     true,
		"add_action":         true,
		"modify_color":       true,
		"bypass_layout":      true,
		"custom_terminology": true,
	}

	for key := range customFields {
		keyLower := strings.ToLower(key)
		for forbidden := range fory {
			if strings.Contains(keyLower, forbidden) {
				return &TemplateValidationError{
					TemplateType: "custom_fields",
					Field:        key,
					Message:      fmt.Sprintf("custom field name '%s' is forbidden and violates core constraints", key),
				}
			}
		}
	}

	return nil
}

// ─── Helper functions ───────────────────────────────────────────────────────────

func matchResourceTypeName(name string) bool {
	// Match <provider>/<resource_type> format
	matched, _ := regexp.MatchString(`^[a-z0-9]+/[a-z0-9_]+$`, strings.ToLower(name))
	return matched
}

func validateResourceID(id string) bool {
	// Match alphanumeric with hyphens and dots
	matched, _ := regexp.MatchString(`^[a-z0-9-\.]+$`, id)
	return matched
}

func isValidProvider(provider string) bool {
	validProviders := map[string]bool{
		"aws":        true,
		"azure":      true,
		"gcp":        true,
		"kubernetes": true,
		"alibaba":    true,
		"oracle":     true,
		"ibm":        true,
		"canonical":  true,
		"core":       true,
	}

	return validProviders[strings.ToLower(provider)]
}

func isValidRegion(region string) bool {
	// Region should follow standard format
	matched, _ := regexp.MatchString(`^[a-z]{2}(-[a-z]{2}-[0-9]+)?(\.[a-z]{2})?$`, region)
	return matched
}

func isValidClassification(classification string) bool {
	valids := map[string]bool{
		"waste":      true,
		"compliance": true,
		"safe":       true,
		"block":      true,
	}
	return valids[classification]
}

func isValidLifecycle(lifecycle string) bool {
	valids := map[string]bool{
		"spot":      true,
		"on_demand": true,
		"scheduled": true,
	}
	return valids[lifecycle]
}

func isValidElementType(elementType ElementTypes) bool {
	valids := map[ElementTypes]bool{
		ElementHeader:      true,
		ElementSummary:     true,
		ElementDetails:     true,
		ElementMetrics:     true,
		ElementCostBadge:   true,
		ElementActions:     true,
		ElementConnections: true,
		ElementFooter:      true,
	}
	return valids[elementType]
}

func isValidMetricFormat(format string) bool {
	valids := map[string]bool{
		"percentage": true,
		"bytes":      true,
		"count":      true,
		"duration":   true,
		"text":       true,
	}
	return valids[format]
}

func isValidCustomFieldKey(key string) bool {
	// Reject keys that core framework defines
	coreKeys := map[string]bool{
		"resource_header":   true,
		"cost_badge":        true,
		"summary":           true,
		"metrics":           true,
		"connections":       true,
		"actions":           true,
		"footer":            true,
		"layout_schema":     true,
		"resource_metadata": true,
		"cost_badge_config": true,
		"custom_metrics":    true,
		"resource_id":       true,
		"resource_name":     true,
		"resource_type":     true,
		"service":           true,
		"provider":          true,
		"region":            true,
		"classification":    true,
		"tags":              true,
		"is_waste":          true,
		"lifecycle":         true,
		"created_at":        true,
		"last_modified":     true,
	}

	return !coreKeys[strings.ToLower(key)]
}

// ValidationError represents a validation error.
type ValidationError struct {
	Name    string
	Field   string
	Limit   int
	Value   interface{}
	Message string
}

func (e *ValidationError) Error() string {
	if e.Limit > 0 {
		return fmt.Sprintf("%s.%s: value %v exceeds limit %d (this is core-defined constraint)", e.Name, e.Field, e.Value, e.Limit)
	}
	if e.Value == nil {
		return fmt.Sprintf("%s.%s: %s", e.Name, e.Field, e.Message)
	}
	return fmt.Sprintf("%s.%s: value %v violates constraint: %s", e.Name, e.Field, e.Value, e.Message)
}

// TemplateValidationError represents a specific validation error from template registration.
type TemplateValidationError struct {
	TemplateType string
	Field        string
	Message      string
}

func (e *TemplateValidationError) Error() string {
	if e.Field == "" {
		return fmt.Sprintf("template error (%s): %s", e.TemplateType, e.Message)
	}
	return fmt.Sprintf("template error (%s).%s: %s", e.TemplateType, e.Field, e.Message)
}
