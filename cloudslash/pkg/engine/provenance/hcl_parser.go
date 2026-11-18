// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package provenance

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclparse"
	"github.com/zclconf/go-cty/cty"
)

// ResourceLocation defines a resource block position.
type ResourceLocation struct {
	FilePath  string
	StartLine int
	EndLine   int
}

// FindResourceInDir scans directory for a resource.
// Deprecated: Use FindResourceRecursive instead.
func FindResourceInDir(dir string, resourceType, resourceName string) (*ResourceLocation, error) {
	return FindResourceRecursive(dir, resourceType, resourceName, nil)
}

// FindResourceRecursive scans for a resource, traversing modules if needed.
func FindResourceRecursive(dir string, resType, resName string, modulePath []string) (*ResourceLocation, error) {
	// Optimization: Reuse parser to cache file reads
	parser := hclparse.NewParser()
	return findResourceRecursive(parser, dir, resType, resName, modulePath)
}

// findResourceRecursive recursively searches for a resource.
// modulePath is a list of module names to traverse (e.g. ["storage", "db"]).
func findResourceRecursive(parser *hclparse.Parser, dir string, resType, resName string, modulePath []string) (*ResourceLocation, error) {

	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to read dir %s: %w", dir, err)
	}

	// 1. If we are at the target (modulePath is empty), look for the resource.
	if len(modulePath) == 0 {
		for _, f := range files {
			if f.IsDir() || !strings.HasSuffix(f.Name(), ".tf") {
				continue
			}

			path := filepath.Join(dir, f.Name())
			hclFile, diags := parser.ParseHCLFile(path)
			if diags.HasErrors() {
				continue
			}

			if loc := findInFile(hclFile, resType, resName); loc != nil {
				loc.FilePath = path
				return loc, nil
			}
		}
		return nil, fmt.Errorf("resource %s.%s not found in %s", resType, resName, dir)
	}

	// 2. If we need to traverse a module (modulePath > 0)
	nextModule := modulePath[0]
	remainingPath := modulePath[1:]

	for _, f := range files {
		if f.IsDir() || !strings.HasSuffix(f.Name(), ".tf") {
			continue
		}

		path := filepath.Join(dir, f.Name())
		hclFile, diags := parser.ParseHCLFile(path)
		if diags.HasErrors() {
			continue
		}

		// Look for `module "nextModule" { source = "..." }`
		if source, limitReached := findModuleSource(hclFile, nextModule); source != "" {
			if limitReached {
				// Remote Module Fallback: Return the location of the *module call*
				// We need to find the line number of the module block itself.
				modLoc := findModuleBlock(hclFile, nextModule)
				if modLoc != nil {
					modLoc.FilePath = path
					return modLoc, nil
				}
			}

			// Resolve local path
			// source is usually "./modules/foo" or "../modules/foo" relative to current file
			fullSourcePath := filepath.Join(dir, source)
			return findResourceRecursive(parser, fullSourcePath, resType, resName, remainingPath)
		}
	}

	return nil, fmt.Errorf("module %s not found in %s", nextModule, dir)
}

// findModuleSource returns the source string and whether it is a remote module (limit reached).
func findModuleSource(f *hcl.File, moduleName string) (string, bool) {
	body := f.Body
	content, _, _ := body.PartialContent(schema)

	for _, block := range content.Blocks {
		if block.Type == "module" && len(block.Labels) == 1 && block.Labels[0] == moduleName {
			// Extract source attribute
			attrs, _ := block.Body.JustAttributes()
			if srcAttr, ok := attrs["source"]; ok {
				val, _ := srcAttr.Expr.Value(nil)
				if val.Type().Equals(cty.String) {
					src := val.AsString()
					// Check if remote
					if strings.HasPrefix(src, "git::") || strings.HasPrefix(src, "http") || strings.HasPrefix(src, "s3") {
						return src, true // Remote
					}
					// Also if it doesn't start with ./ or ../ it might be a registry module
					if !strings.HasPrefix(src, "./") && !strings.HasPrefix(src, "../") {
						return src, true // Registry/Remote
					}
					return src, false // Local
				}
			}
		}
	}
	return "", false
}

func findModuleBlock(f *hcl.File, moduleName string) *ResourceLocation {
	body := f.Body
	content, _, _ := body.PartialContent(schema)
	for _, block := range content.Blocks {
		if block.Type == "module" && len(block.Labels) == 1 && block.Labels[0] == moduleName {
			rng := block.DefRange
			return &ResourceLocation{
				StartLine: rng.Start.Line,
				EndLine:   rng.End.Line,
			}
		}
	}
	return nil
}

func findInFile(f *hcl.File, wantType, wantName string) *ResourceLocation {
	body := f.Body
	content, _, _ := body.PartialContent(schema) // basic schema to just look for blocks

	for _, block := range content.Blocks {
		if block.Type == "resource" && len(block.Labels) == 2 {
			resType := block.Labels[0]
			resName := block.Labels[1]

			if resType == wantType && resName == wantName {
				// HCL ranges are 1-based.
				rng := block.DefRange
				return &ResourceLocation{
					StartLine: rng.Start.Line,
					EndLine:   rng.End.Line,
				}
			}
		}
	}
	return nil
}

// Schema matches top-level blocks.
var schema = &hcl.BodySchema{
	Blocks: []hcl.BlockHeaderSchema{
		{Type: "resource", LabelNames: []string{"type", "name"}},
		{Type: "module", LabelNames: []string{"name"}},
		{Type: "data", LabelNames: []string{"type", "name"}},
		{Type: "variable", LabelNames: []string{"name"}},
		{Type: "output", LabelNames: []string{"name"}},
		{Type: "locals", LabelNames: nil},
		{Type: "terraform", LabelNames: nil},
		{Type: "provider", LabelNames: []string{"name"}},
	},
}
