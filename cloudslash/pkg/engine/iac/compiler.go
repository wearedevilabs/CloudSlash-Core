// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package iac

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclparse"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/zclconf/go-cty/cty"

	"github.com/DrSkyle/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// PatchOp defines the type of mutation.
type PatchOp string

const (
	// Path A: Discrete Resource Operations
	OpCreateResource PatchOp = "CREATE_RESOURCE"
	OpDeleteResource PatchOp = "DELETE_RESOURCE"

	// Path B: Token Splicing Operations
	OpModifyAttribute PatchOp = "MODIFY_ATTRIBUTE"
)

// Patch represents a desired change to a Terraform configuration.
type Patch struct {
	Operation    PatchOp
	ResourceType string // e.g., "aws_instance"
	ResourceName string // e.g., "web_server"

	// Path A
	HCLBody string // Complete HCL for new resource (OpCreateResource)

	// Path B
	Attribute string // e.g., "instance_type"
	NewValue  string // e.g., "t3.micro"
}

// ApplyPatch modifies the given Terraform file to apply the patch using the Hybrid Strategy.
// It handles both Discrete Resource (Path A) and Token Splicing (Path B).
func ApplyPatch(tfFilePath string, patch Patch) error {
	// Read file
	src, err := os.ReadFile(tfFilePath)
	if err != nil {
		return fmt.Errorf("failed to read file %s: %w", tfFilePath, err)
	}

	// Parse file
	f, diags := hclwrite.ParseConfig(src, tfFilePath, hcl.InitialPos)
	if diags.HasErrors() {
		return fmt.Errorf("failed to parse HCL: %s", diags.Error())
	}

	rootBody := f.Body()
	var modifyErr error

	// Default to ModifyAttribute for backward compatibility
	if patch.Operation == "" {
		patch.Operation = OpModifyAttribute
	}

	switch patch.Operation {
	case OpCreateResource:
		modifyErr = applyCreateResource(rootBody, patch)
	case OpDeleteResource:
		modifyErr = applyDeleteResource(rootBody, patch)
	case OpModifyAttribute:
		modifyErr = applyModifyAttribute(rootBody, patch)
	default:
		return fmt.Errorf("unknown operation: %s", patch.Operation)
	}

	if modifyErr != nil {
		return modifyErr
	}

	if err := os.WriteFile(tfFilePath, f.Bytes(), 0644); err != nil {
		return fmt.Errorf("failed to write patched file: %w", err)
	}
	return nil
}

// --- Path A: Discrete Resource Pattern ---

func applyCreateResource(root *hclwrite.Body, patch Patch) error {
	// Append raw HCL.
	// We parse the patch.Body as a file and append its blocks.

	patchFile, diags := hclwrite.ParseConfig([]byte(patch.HCLBody), "patch.tf", hcl.InitialPos)
	if diags.HasErrors() {
		return fmt.Errorf("invalid patch HCL: %s", diags.Error())
	}

	// Append each block from patch to root
	for _, block := range patchFile.Body().Blocks() {
		root.AppendBlock(block)
		root.AppendNewline()
	}

	// Also append attributes if any
	for name, attr := range patchFile.Body().Attributes() {
		root.SetAttributeRaw(name, attr.BuildTokens(nil))
	}

	return nil
}

func applyDeleteResource(root *hclwrite.Body, patch Patch) error {
	block := root.FirstMatchingBlock("resource", []string{patch.ResourceType, patch.ResourceName})
	if block == nil {
		return fmt.Errorf("resource to delete not found: %s.%s", patch.ResourceType, patch.ResourceName)
	}
	root.RemoveBlock(block)
	return nil
}

// --- Path B: Token Stream Splicing ---

func applyModifyAttribute(root *hclwrite.Body, patch Patch) error {
	block := root.FirstMatchingBlock("resource", []string{patch.ResourceType, patch.ResourceName})
	if block == nil {
		return fmt.Errorf("resource not found: %s.%s", patch.ResourceType, patch.ResourceName)
	}

	// Token Splicing Logic
	// 1. Get existing attribute tokens
	attr := block.Body().GetAttribute(patch.Attribute)
	var comments hclwrite.Tokens

	if attr != nil {
		// Extract comments from existing tokens
		oldTokens := attr.BuildTokens(nil)
		for _, t := range oldTokens {
			if t.Type == hclsyntax.TokenComment {
				comments = append(comments, t)
			}
		}
	}

	// 2. Set new value
	block.Body().SetAttributeValue(patch.Attribute, cty.StringVal(patch.NewValue))

	// 3. Re-inject comments (if any)
	if len(comments) > 0 {
		newAttr := block.Body().GetAttribute(patch.Attribute)
		if newAttr != nil {
			// Get clean tokens from the new value
			newTokens := newAttr.BuildTokens(nil)

			// Append space + comments
			newTokens = append(newTokens, &hclwrite.Token{
				Type:  hclsyntax.TokenIdent,
				Bytes: []byte(" "),
			})
			newTokens = append(newTokens, comments...)

			block.Body().SetAttributeRaw(patch.Attribute, newTokens)
		}
	}

	return nil
}

// --- State-Seeded Evaluation ---

type Evaluator struct {
	Graph *graph.Graph
}

func NewEvaluator(g *graph.Graph) *Evaluator {
	return &Evaluator{Graph: g}
}

// EvaluateModule scans a local directory, resolving data blocks against the Graph.
func (e *Evaluator) EvaluateModule(dir string) ([]*graph.Node, error) {
	parser := hclparse.NewParser()
	var files []*hcl.File

	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to read directory: %w", err)
	}

	for _, entry := range entries {
		if filepath.Ext(entry.Name()) == ".tf" {
			f, diags := parser.ParseHCLFile(filepath.Join(dir, entry.Name()))
			if diags.HasErrors() {
				return nil, fmt.Errorf("HCL parse error in %s: %s", entry.Name(), diags.Error())
			}
			files = append(files, f)
		}
	}

	// 1. Scan for Data Blocks (Dependencies on Live State)
	evalCtx := &hcl.EvalContext{
		Variables: make(map[string]cty.Value),
	}

	// We build a map: data.<type>.<name> -> Object
	dataMap := make(map[string]map[string]cty.Value)

	for _, file := range files {
		body := file.Body
		content, _, _ := body.PartialContent(&hcl.BodySchema{
			Blocks: []hcl.BlockHeaderSchema{
				{Type: "data", LabelNames: []string{"type", "name"}},
			},
		})

		for _, block := range content.Blocks {
			if block.Type == "data" {
				resourceType := block.Labels[0]
				resourceName := block.Labels[1]

				// Resolve against Graph
				props, _ := e.resolveDataResource(block.Body, resourceType)
				if props != nil {
					if _, ok := dataMap[resourceType]; !ok {
						dataMap[resourceType] = make(map[string]cty.Value)
					}
					// Convert props map to cty.Value
					obj := convertToCty(props)
					dataMap[resourceType][resourceName] = obj
				}
			}
		}
	}

	// Inject into EvalContext
	dataVal := make(map[string]cty.Value)
	for k, v := range dataMap {
		dataVal[k] = cty.ObjectVal(v)
	}
	evalCtx.Variables["data"] = cty.ObjectVal(dataVal)

	// 2. Scan Metadata (Ignores) using hclwrite
	metaMap := scanMetadata(dir)

	// 3. Decode Resources using Seeded Context
	var nodes []*graph.Node

	for _, file := range files {
		// Full decode with context
		// Implementation simplified: we iterate blocks and extract attributes.
		// Real implementation would use gohcl.DecodeBody into a struct.
		// For Phase 7 demo, we just extract resource blocks.

		content, _, _ := file.Body.PartialContent(&hcl.BodySchema{
			Blocks: []hcl.BlockHeaderSchema{
				{Type: "resource", LabelNames: []string{"type", "name"}},
			},
		})

		for _, block := range content.Blocks {
			rType := block.Labels[0]
			rName := block.Labels[1]

			// Resolve Attributes
			attrs, _ := block.Body.JustAttributes()
			props := make(map[string]interface{})

			for name, attr := range attrs {
				val, err := attr.Expr.Value(evalCtx)
				if err == nil {
					props[name] = val.AsString() // Simple string conversion
				} else {
					props[name] = "unresolved" // Or handle gracefully
				}
			}

			// Check for Comments/Annotations
			key := fmt.Sprintf("%s.%s", rType, rName)
			if ignores, ok := metaMap[key]; ok {
				// Add to traits or properties
				// Format: "ignore:rule_id"
				for _, rule := range ignores {
					props["ignore:"+rule] = true
				}
			}

			n := &graph.Node{
				CRN: crn.CRN{
					Provider: "",        // resolved by provider plugin
					Service:  "unknown", // map rType
					Type:     rType,
					Region:   "", // resolved by provider plugin
					Account:  "",
					ID:       rName,
				},
				Properties: props,
				GraphID:    0, // Will be assigned by OverlayGraph
			}
			nodes = append(nodes, n)
		}
	}

	return nodes, nil
}

// resolveDataResource queries the graph for a matching resource.
func (e *Evaluator) resolveDataResource(body hcl.Body, resourceType string) (map[string]interface{}, error) {
	// 1. Extract filter attributes (e.g. tags, id, name)
	// Removed unused attrs attribute.

	// 2. Build Query
	// Simple implementation: look for 'tags' map or specific fields.
	// If 'id' is provided, it's easy.
	// If 'filter' block is used (typical in AWS data sources), we need to parse it.

	// Demo: Resolve by finding ANY resource of that type? No, too dangerous.
	// Let's look for 'id' attribute or 'name' tag.

	// We try to find match in index.
	// This requires interpreting the filter expression.
	// For Phase 7, we stub this:
	// "If we find a node of Type=resourceType, return it."

	// Real logic: e.Graph.QueryIndex("type", resourceType)
	// Then filter results by attributes.

	bm := e.Graph.Store.QueryIndex("type", resourceType)
	if bm.IsEmpty() {
		return nil, fmt.Errorf("no match")
	}

	// Return the first match's properties
	iterator := bm.Iterator()
	if iterator.HasNext() {
		id := iterator.Next()
		node := e.Graph.Store.GetNode(int64(id))
		if node != nil {
			return node.Properties, nil
		}
	}

	return nil, nil
}

func convertToCty(props map[string]interface{}) cty.Value {
	// Helper to convert Go map to cty.Object
	vals := make(map[string]cty.Value)
	for k, v := range props {
		if str, ok := v.(string); ok {
			vals[k] = cty.StringVal(str)
		}
		// Add more types...
	}
	return cty.ObjectVal(vals)
}

// scanMetadata parses files using hclwrite to find comments.
// It looks for "# cloudslash:ignore(rule)" inside resource blocks.
func scanMetadata(dir string) map[string][]string {
	meta := make(map[string][]string)
	files, _ := os.ReadDir(dir)

	// Regex for robust parsing: allows whitespace
	// e.g. # cloudslash:ignore ( rule_1 )
	re := regexp.MustCompile(`cloudslash:ignore\s*\(\s*([a-zA-Z0-9_]+)\s*\)`)

	for _, f := range files {
		if filepath.Ext(f.Name()) != ".tf" {
			continue
		}

		src, err := os.ReadFile(filepath.Join(dir, f.Name()))
		if err != nil {
			continue
		}

		file, diags := hclwrite.ParseConfig(src, f.Name(), hcl.InitialPos)
		if diags.HasErrors() {
			continue
		}

		for _, block := range file.Body().Blocks() {
			if block.Type() != "resource" {
				continue
			}

			resType := block.Labels()[0]
			resName := block.Labels()[1]
			key := fmt.Sprintf("%s.%s", resType, resName)

			// Scan tokens in body for comments
			for _, tok := range block.Body().BuildTokens(nil) {
				if tok.Type == hclsyntax.TokenComment {
					text := string(tok.Bytes)
					matches := re.FindAllStringSubmatch(text, -1)
					for _, match := range matches {
						if len(match) > 1 {
							meta[key] = append(meta[key], match[1])
						}
					}
				}
			}
		}
	}
	return meta
}
