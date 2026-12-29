// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package drift

import (
	"fmt"
	"strings"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/zclconf/go-cty/cty"
)

// Surgeon manages the bi-directional GitOps reverse compilation.
type Surgeon struct {
	LiveGraph *graph.Graph
	CodeGraph *graph.Graph
}

// NewSurgeon initializes the Drift Surgeon.
func NewSurgeon(live, code *graph.Graph) *Surgeon {
	return &Surgeon{
		LiveGraph: live,
		CodeGraph: code,
	}
}

// DetectAndOperate finds drift and generates the remediation PR payload.
func (s *Surgeon) DetectAndOperate() (string, error) {
	drifts := s.DetectDrift()
	if len(drifts) == 0 {
		return "", nil
	}

	return s.ReverseCompile(drifts)
}

// DetectDrift identifies nodes present in Live but missing in Code.
func (s *Surgeon) DetectDrift() []*graph.Node {
	var drifted []*graph.Node

	s.LiveGraph.Mu.RLock()
	defer s.LiveGraph.Mu.RUnlock()

	// Simplistic Drift: In Live but not in Code.
	for liveNode := range s.LiveGraph.Store.GetAllNodes() {
		// Does this exact CRN exist in the Code Graph?
		if _, ok := s.CodeGraph.Store.GetNodeID(liveNode.CRN); !ok {
			drifted = append(drifted, liveNode)
		}
	}
	return drifted
}

// ReverseCompile generates native HCL blocks for the given Cloud Nodes.
func (s *Surgeon) ReverseCompile(nodes []*graph.Node) (string, error) {
	f := hclwrite.NewEmptyFile()
	rootBody := f.Body()

	// Track required providers
	providersList := make(map[string]map[string]bool)

	for _, n := range nodes {
		// 1. Identify Provider requirements mapping (CRN -> TF Resource)
		tfType := mapCRNToTF(n.CRN)
		providerName := n.CRN.Provider
		region := n.CRN.Region

		if providersList[providerName] == nil {
			providersList[providerName] = make(map[string]bool)
		}
		if region != "" {
			providersList[providerName][region] = true
		}

		// 2. Build the Resource Block
		resBlock := rootBody.AppendNewBlock("resource", []string{tfType, sanitizeName(n.CRN.ID)})
		resBody := resBlock.Body()

		// 3. Inject Properties with Surgeon Safety constraints
		for k, v := range n.Properties {
			if isSensitive(k) {
				// Never write secret values into the generated HCL; use a variable reference.
				resBody.SetAttributeRaw(k, hclwrite.TokensForIdentifier("var.secret_placeholder_replace_me"))
				resBody.AppendNewline() // Just aesthetics
				continue
			}

			// Map value types to HCL types
			injectProperty(resBody, k, v)
		}
		rootBody.AppendNewline()

		// 3.5. Inject State-Sync Directive (Terraform 1.5+ import block)
		importBlock := rootBody.AppendNewBlock("import", nil)
		importBody := importBlock.Body()
		importBody.SetAttributeRaw("to", hclwrite.TokensForIdentifier(fmt.Sprintf("%s.%s", tfType, sanitizeName(n.CRN.ID))))
		// Convert CRN ID to physical ID for Terraform. Often this is just n.CRN.ID but some resources need ARN.
		// For simplicity, we use n.CRN.ID.
		importBody.SetAttributeValue("id", cty.StringVal(n.CRN.ID))
		rootBody.AppendNewline()
	}

	// 4. Generate Provider/Alias Blocks
	// Append them at the top of the file
	providerAST := hclwrite.NewEmptyFile()
	for provider, regions := range providersList {
		for region := range regions {
			pBlock := providerAST.Body().AppendNewBlock("provider", []string{provider})
			pBlock.Body().SetAttributeValue("region", cty.StringVal(region))
			// If it's a specific non-default region, add an alias. We omit logic here for brevity.
			providerAST.Body().AppendNewline()
		}
	}

	finalCode := string(providerAST.Bytes()) + "\n" + string(f.Bytes())
	return finalCode, nil
}

// mapCRNToTF translates our generic canonical CRN to Terraform's specific resource type logic.
func mapCRNToTF(c crn.CRN) string {
	// Example: crn:devi:aws:us-east-1:ec2:instance:1234:i-1 -> aws_instance
	return fmt.Sprintf("%s_%s", c.Provider, c.Type)
}

func sanitizeName(id string) string {
	return strings.ReplaceAll(strings.ReplaceAll(id, "-", "_"), ".", "_")
}

// isSensitive handles Surgeon Safety constraints.
func isSensitive(key string) bool {
	k := strings.ToLower(key)
	return strings.Contains(k, "password") ||
		strings.Contains(k, "secret") ||
		strings.Contains(k, "token") ||
		strings.Contains(k, "key")
}

func injectProperty(body *hclwrite.Body, k string, v interface{}) {
	switch val := v.(type) {
	case string:
		body.SetAttributeValue(k, cty.StringVal(val))
	case int:
		body.SetAttributeValue(k, cty.NumberIntVal(int64(val)))
	case int64:
		body.SetAttributeValue(k, cty.NumberIntVal(val))
	case float64:
		body.SetAttributeValue(k, cty.NumberFloatVal(val))
	case bool:
		body.SetAttributeValue(k, cty.BoolVal(val))
	case []interface{}:
		// Create a cty List or Tuple
		// For simplicity, converting strings only here
		var listVals []cty.Value
		for _, item := range val {
			if s, ok := item.(string); ok {
				listVals = append(listVals, cty.StringVal(s))
			}
		}
		if len(listVals) > 0 {
			body.SetAttributeValue(k, cty.TupleVal(listVals))
		}
	}
}
