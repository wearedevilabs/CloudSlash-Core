// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package iac provides the "Project Genesis" reverse compiler:
// it transforms a Rosetta PropertyGraph (CRN AST) back into ready-to-apply
// Terraform HCL, optionally targeting a different cloud provider or region.
//
// Cross-cloud translation is driven by the Attribute Translation Matrix in
// cloud_map.go — a full struct-per-resource-type that renames, drops, and
// injects attributes rather than doing a naive type-name swap.
package iac

import (
	"fmt"
	"sort"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/rosetta"
)

// TargetOptions describes where the generated HCL should run.
type TargetOptions struct {
	Provider string // "aws" | "google" | "azurerm"
	Region   string // e.g. "us-west-2" or "us-central1"
}

// Generator emits Terraform HCL from a PropertyGraph.
type Generator struct{}

// NewGenerator constructs a Generator.
func NewGenerator() *Generator { return &Generator{} }

// Generate converts the AST into a single HCL string.
// It emits a provider block followed by one resource block per node.
// Attribute translation is applied when crossing cloud boundaries.
func (g *Generator) Generate(pg *rosetta.PropertyGraph, opts TargetOptions) (string, error) {
	var sb strings.Builder

	// Provider block
	sb.WriteString(fmt.Sprintf("provider %q {\n  region = %q\n}\n\n", opts.Provider, opts.Region))

	nodes := pg.Nodes()
	// Sort for deterministic output
	sort.Slice(nodes, func(i, j int) bool {
		return nodes[i].CRN.String() < nodes[j].CRN.String()
	})

	for _, node := range nodes {
		srcType := node.CRN.Service
		resourceName := sanitizeName(node.CRN.ID)

		targetType, attrs := translateResource(srcType, node.Properties, opts.Provider)

		sb.WriteString(fmt.Sprintf("resource %q %q {\n", targetType, resourceName))
		for _, k := range sortedKeys(attrs) {
			v := attrs[k]
			sb.WriteString(fmt.Sprintf("  %s = %s\n", k, hclValue(v)))
		}
		sb.WriteString("}\n\n")
	}

	return sb.String(), nil
}

// translateResource applies the Attribute Translation Matrix for the given
// source resource type and returns the target type + translated attribute map.
func translateResource(srcType string, props map[string]interface{}, targetProvider string) (string, map[string]interface{}) {
	// Only cross-cloud translation needs the matrix; same-provider = pass-through.
	if targetProvider == "aws" || targetProvider == "" {
		return srcType, props
	}

	mapping, ok := CloudMap[srcType]
	if !ok {
		// Fallback: strip "aws_" prefix and prepend provider.
		stripped := strings.TrimPrefix(srcType, "aws_")
		fallback := targetProvider + "_" + stripped
		return fallback, addTODOComment(props, srcType)
	}

	// Build translated attribute map.
	out := make(map[string]interface{})

	// Inject defaults first (lowest priority).
	for k, v := range mapping.Defaults {
		out[k] = v
	}

	// Build a set of attrs to drop.
	dropSet := make(map[string]bool, len(mapping.DropAttrs))
	for _, d := range mapping.DropAttrs {
		dropSet[d] = true
	}

	for k, v := range props {
		if dropSet[k] {
			continue // AWS-only attribute — omit from GCP output
		}
		if renamed, ok := mapping.AttrMap[k]; ok {
			out[renamed] = v // key renamed (e.g. instance_type → machine_type)
		} else {
			// Unknown attribute — emit with a TODO comment key so it's visible.
			out["# TODO:verify_gcp "+k] = v
		}
	}

	return mapping.TargetType, out
}

// addTODOComment wraps all props in TODO keys for unknown resource types.
func addTODOComment(props map[string]interface{}, srcType string) map[string]interface{} {
	out := map[string]interface{}{
		"# TODO: no mapping for " + srcType: "",
	}
	for k, v := range props {
		out["# TODO:verify_gcp "+k] = v
	}
	return out
}

// --- HCL formatting helpers ---

func hclValue(v interface{}) string {
	switch val := v.(type) {
	case string:
		return fmt.Sprintf("%q", val)
	case bool:
		if val {
			return "true"
		}
		return "false"
	case float64:
		return fmt.Sprintf("%g", val)
	case int:
		return fmt.Sprintf("%d", val)
	default:
		return fmt.Sprintf("%q", fmt.Sprint(val))
	}
}

func sanitizeName(id string) string {
	replacer := strings.NewReplacer("-", "_", ".", "_", "/", "_")
	name := replacer.Replace(id)
	if name == "" {
		return "resource"
	}
	return name
}

func sortedKeys(m map[string]interface{}) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
