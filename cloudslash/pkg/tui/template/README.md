# CloudSlash Template System

## Overview

The CloudSlash Template System allows plugins to customize the appearance of resources in the TUI while respecting core-defined constraints. This ensures consistent UI behavior across all plugins while allowing for provider-specific customization.

## Architecture

```
┌─────────────────────────────────────────────────────────────┐
│                     Template Registry                         │
│  - Singleton management                                     │
│  - Thread-safe template registration                        │
│  - Fallback mechanism for unknown resources                │
└─────────────────────────────────────────────────────────────┘
                              ↓
┌─────────────────────────────────────────────────────────────┐
│                    Template Types                            │
│  - LayoutSchema: Fixed UI elements + display order         │
│  - ResourceMetadata: Classification and metadata            │
│  - CostBadge: Threshold-based cost visualization            │
│  - Metrics: Custom measurement fields                       │
└─────────────────────────────────────────────────────────────┘
                              ↓
┌─────────────────────────────────────────────────────────────┐
│                     Plugin Config                            │
│  - Load configuration from JSON/YAML                        │
│  - Apply overrides for specific resource types             │
│  - Merge configurations from multiple sources                │
└─────────────────────────────────────────────────────────────┘
                              ↓
┌─────────────────────────────────────────────────────────────┐
│                   Template Validator                          │
│  - Structure validation                                     │
│  - Prevent forbidden patterns                               │
│  - Ensure constraints are met                               │
└─────────────────────────────────────────────────────────────┘
```

## File Overview

| File | Purpose |
|------|---------|
| `registry.go` | Core registry with singleton pattern, fallback templates, and rendering logic |
| `config.go` | Plugin configuration loading and applying |
| `types.go` | All type definitions (public API) |
| `validation.go` | Comprehensive validation pipeline |

## Core Constraints

### ✅ Allowed Customizations (plugins CAN do)
- Adjust cost badge thresholds
- Add custom metrics
- Customize layout visibility (some overrides)
- Add plugin-specific custom fields

### ❌ Forbidden (plugins CANNOT do)
- Change layout structure (add/remove elements)
- Modify core action identifiers
- Change core colors (only thresholds)
- Add custom action buttons
- Bypass validation

## Quick Start

### 1. Define a Template

```go
package myplugin

import (
    "github.com/DrSkyle/cloudslash/v2/pkg/tui/template"
)

func RegisterTemplates(registry *template.Registry) error {
    template := &template.Template{
        ResourceType: "mycloud/my_resource",
        ResourceMetadata: template.ResourceMetadata{
            ID:   "res-12345",
            Name: "Production Database",
            Type: "mycloud/my_resource",
            Service: "database",
            Provider: "mycloud",
            Region: "us-east-1",
            Classification: "waste",
            IsWaste: true,
            Tags: map[string]string{"Environment": "prod"},
        },
        Layout: template.LayoutSchema{
            Elements: []template.LayoutElement{
                {ID: "resource_header", Type: template.ElementHeader, Visible: true, Required: true},
                {ID: "cost_badge", Type: template.ElementCostBadge, Visible: true, Required: true},
                {ID: "actions", Type: template.ElementActions, Visible: true, Required: true},
            },
            SectionOrder: []string{"resource_header", "cost_badge", "actions"},
        },
        CostBadge: template.CostBadgeConfig{
            LowCostThreshold:    100,
            MediumCostThreshold: 1000,
            HighCostThreshold:   10000,
            DisplayPrecision:    2,
        },
        Metrics: []template.MetricField{
            {
                Name:  "cpu_utilization",
                Label: "CPU Utilization",
                Value: func(ctx context.Context, meta template.ResourceMetadata) (interface{}, error) {
                    return 85.5, nil
                },
                Unit: "percentage",
                Format: "percentage",
            },
        },
    }

    return registry.RegisterTemplate(template)
}
```

### 2. Load Configuration

```go
import (
    "github.com/DrSkyle/cloudslash/v2/pkg/tui/template"
    "gopkg.in/yaml.v3"
)

func LoadConfiguration(data []byte) (*template.Config, error) {
    config := template.NewConfig()
    return config, config.LoadConfigYAML(data)
}
```

### 3. Validate Template

```go
validator := template.NewValidator(registry)
if err := validator.ValidateTemplate(someTemplate); err != nil {
    // Handle validation error
    log.Printf("Template invalid: %v", err)
}
```

## Example Configuration

```yaml
# plugin_config.yaml
name: my-aws-plugin
version: "1.0.0"
description: AWS resource template customization

# Default settings for all resource types
global_defaults:
  resource_types:
    - "*"

# Specific overrides for AWS EC2 instances
sections:
  aws/ec2_instance:
    resource_types:
      - "aws/ec2"
    layout_overrides:
      resource_header:
        visible: true
        priority: 1
      metrics:
        visible: true
    cost_badge_overrides:
      low_cost_threshold: 100
      medium_cost_threshold: 500
      high_cost_threshold: 2000

  aws/s3_bucket:
    resource_types:
      - "aws/s3"
    metrics:
      - name: storage_used
        label: Storage Used
        format: bytes
```

## API Reference

### Registry API

```go
// GetRegistry returns the singleton registry
registry := template.GetRegistry()

// Register a new template
err := registry.RegisterTemplate(template *Template)

// Get a template for a resource type
template, err := registry.GetTemplate("aws/ec2_instance")

// Get all registered resource types
types := registry.GetRegisteredResourceTypes()

// Render detail view for a resource
content, err := registry.RenderDetail(ctx, resourceID, resourceType, width)
```

### Config API

```go
// Load JSON config
config.LoadConfig(jsonData)

// Load YAML config
config.LoadConfigYAML(yamlData)

// Merge another config
config.Merge(otherConfig)

// Apply config to a template
template, err := config.ApplyToTemplate(resourceType, template)

// Get section config for a resource type
section := config.GetSection("aws/ec2_instance")
```

## Design Patterns

### 1. Singleton Pattern
The registry follows a singleton pattern with lazy initialization:

```go
registry := template.GetRegistry()  // First call initializes
registry := template.GetRegistry()  // Returns existing instance
```

### 2. Fallback Mechanism
When no specific template is registered for a resource type, the registry returns a fallback template:

```go
// No specific template for "azure/unknown_resource" exists
// Returns fallback with default layout
tmpl, _ := registry.GetTemplate("azure/unknown_resource")
```

### 3. Template Copying
Templates are deeply copied on registration to prevent external mutation:

```go
// Safe to share template outside the registry
shared := &template.Template{...}
registry.RegisterTemplate(shared)  // Creates its own copy
```

### 4. Validation First
Templates are validated before registration. Complex validation rules are separated:

```go
// Basic validation (registry.go)
if err := registry.validateTemplateStructure(template); err != nil {
    return err
}

// Comprehensive validation (validator.go)
validator := NewValidator(registry)
if err := validator.ValidateTemplate(template); err != nil {
    return err
}
```

## Thread Safety

All public methods are protected by `sync.RWMutex`:

- **Read operations**: Lock held with `RLock`
- **Write operations**: Lock held with `Lock`

Operations like `GetTemplate`, `GetTemplates`, and `GetRegisteredResourceTypes` use read locks.
Registering new templates, merging configs, etc., use write locks.

## Testing

```bash
# Build the template package
go build ./pkg/tui/template/...

# Run tests (if added)
go test ./pkg/tui/template/...

# Build all TUI code
go build ./pkg/tui/...
```

## Performance Considerations

1. **Lazy Initialization**: Registry creates fallback templates on first use
2. **Memory**: Templates are stored as pointers with deep copying
3. **Concurrency**: RLock used for read-heavy operations
4. **Validation**: O(n) complexity where n = number of elements + metrics

## Future Enhancements

Possible additions:
- [ ] Template versioning for backward compatibility
- [ ] Template composition (inheritance)
- [ ] Real-time template hot-reload
- [ ] Dynamic theme support
- [ ] Internationalization (i18n)

## License

AGPL-3.0-or-later - See LICENSE file
