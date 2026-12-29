// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package rosetta

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/pricing"
)

// tfStateResource mirrors the Terraform state v4 resource schema at the fields
// we care about. Structural typing: unknown service types are passed through
// as-is — the compiler never rejects a resource it doesn't recognise.
type tfStateResource struct {
	Type      string            `json:"type"`
	Name      string            `json:"name"`
	Module    string            `json:"module"`
	Instances []tfStateInstance `json:"instances"`
}

type tfStateInstance struct {
	Attributes map[string]interface{} `json:"attributes"`
}

type tfState struct {
	Resources []tfStateResource `json:"resources"`
}

// Compiler transforms Terraform state JSON into a PropertyGraph with
// CRN as the intermediate representation. Structural typing ensures that
// any new AWS service is automatically mapped — no hardcoded service list.
type Compiler struct{}

// NewCompiler constructs a Compiler.
func NewCompiler() *Compiler { return &Compiler{} }

// Compile parses TF state JSON and returns an AST PropertyGraph.
// All edge Friction values start at 0.0; call HydratePhysics to populate them.
func (c *Compiler) Compile(stateJSON []byte) (*PropertyGraph, error) {
	var state tfState
	if err := json.Unmarshal(stateJSON, &state); err != nil {
		return nil, fmt.Errorf("rosetta: invalid TF state JSON: %w", err)
	}

	g := NewPropertyGraph()
	// Map from attribute value → CRN for edge inference (e.g. subnet_id cross-refs).
	idToCRN := make(map[string]crn.CRN)

	// Pass 1: build nodes.
	for _, res := range state.Resources {
		for _, inst := range res.Instances {
			id := attrStr(inst.Attributes, "id")
			if id == "" {
				id = res.Name
			}
			account := extractAccount(inst.Attributes)
			reg := attrStr(inst.Attributes, "availability_zone")
			if reg == "" {
				reg = attrStr(inst.Attributes, "region")
			}
			if reg == "" {
				reg = "unknown"
			}

			provider := inferProvider(res.Type)
			c := crn.New(provider, reg, res.Type, res.Type, account, id)
			node := &ASTNode{
				CRN:        c,
				Properties: inst.Attributes,
			}
			// Mass: use EBS size or RDS allocated_storage as a rough proxy.
			if gb, ok := attrFloat(inst.Attributes, "size"); ok {
				node.Mass = gb * 1e9 // bytes
			} else if gb, ok := attrFloat(inst.Attributes, "allocated_storage"); ok {
				node.Mass = gb * 1e9
			}
			g.AddNode(node)
			idToCRN[id] = c
		}
	}

	// Pass 2: infer edges from reference attributes.
	refAttrs := []string{"subnet_id", "vpc_id", "security_group_ids", "db_subnet_group_name", "load_balancer_arn"}
	for _, res := range state.Resources {
		for _, inst := range res.Instances {
			srcID := attrStr(inst.Attributes, "id")
			if srcID == "" {
				srcID = res.Name
			}
			srcCRN, ok := idToCRN[srcID]
			if !ok {
				continue
			}
			for _, attr := range refAttrs {
				if refID := attrStr(inst.Attributes, attr); refID != "" {
					if dstCRN, ok := idToCRN[refID]; ok {
						g.AddEdge(&PropertyEdge{
							Source:  srcCRN,
							Dest:    dstCRN,
							RefAttr: attr,
							// Friction initialised to 0.0; HydratePhysics assigns real values.
						})
					}
				}
			}
		}
	}

	return g, nil
}

// HydratePhysics annotates every edge with the correct egress $/GB based on
// the AZ topology of its source and destination nodes.
//
// Friction rules:
//   - Same AZ                → $0.00/GB (free)
//   - Cross-AZ, same region  → $0.01/GB (AWS data transfer)
//   - Cross-region           → live price from pricing.Client.GetNATGatewayPrice()
//
// Pass nil for client to use the offline fallback (safe for WASM / CI).
func (c *Compiler) HydratePhysics(ctx context.Context, g *PropertyGraph, client *pricing.Client) error {
	for _, edge := range g.Edges() {
		edge.Friction = egressCostPerGB(ctx, edge.Source, edge.Dest, client)
	}
	return nil
}

func egressCostPerGB(ctx context.Context, src, dst crn.CRN, p *pricing.Client) float64 {
	srcBase := baseRegion(src.Region)
	dstBase := baseRegion(dst.Region)
	srcAZ := azFromRegion(src.Region)
	dstAZ := azFromRegion(dst.Region)

	if srcBase == dstBase && srcAZ == dstAZ {
		return 0.00 // same AZ — free
	}
	if srcBase == dstBase {
		return 0.01 // cross-AZ within same region — always $0.01/GB
	}
	// Cross-region: use live NAT pricing as a proxy.
	if p != nil {
		price, err := p.GetNATGatewayPrice(ctx, srcBase)
		if err == nil {
			return price / pricing.HoursPerMonth
		}
	}
	return pricing.DefaultNATPrice
}

// baseRegion strips a single trailing AZ letter from a region string.
// "us-east-1a" → "us-east-1", "us-east-1" → "us-east-1".
func baseRegion(region string) string {
	if len(region) == 0 {
		return region
	}
	last := region[len(region)-1]
	if last >= 'a' && last <= 'f' && len(region) > 9 {
		return region[:len(region)-1]
	}
	return region
}

// azFromRegion extracts the AZ letter suffix (e.g. "us-east-1a" → "a").
// If the region string has no AZ suffix it is treated as a region-level node.
func azFromRegion(region string) string {
	if len(region) == 0 {
		return ""
	}
	last := region[len(region)-1]
	if last >= 'a' && last <= 'f' && len(region) > 9 {
		return string(last)
	}
	return "" // region-level (no AZ suffix)
}

// inferProvider guesses the canonical provider ID from a Terraform resource type.
// It falls back to "unknown" instead of assuming AWS, so the compiler stays
// cloud-agnostic.
func inferProvider(resourceType string) string {
	if strings.HasPrefix(resourceType, "aws_") {
		return "aws"
	}
	if strings.HasPrefix(resourceType, "google_") || strings.HasPrefix(resourceType, "gcp_") {
		return "google"
	}
	if strings.HasPrefix(resourceType, "azurerm_") {
		return "azure"
	}
	if strings.HasPrefix(resourceType, "linode_") {
		return "linode"
	}
	if strings.HasPrefix(resourceType, "digitalocean_") {
		return "digitalocean"
	}
	return "unknown"
}

// --- attribute helpers ---

func attrStr(attrs map[string]interface{}, key string) string {
	if v, ok := attrs[key]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

func attrFloat(attrs map[string]interface{}, key string) (float64, bool) {
	if v, ok := attrs[key]; ok {
		switch n := v.(type) {
		case float64:
			return n, true
		case int:
			return float64(n), true
		}
	}
	return 0, false
}

func extractAccount(attrs map[string]interface{}) string {
	if arn := attrStr(attrs, "arn"); arn != "" {
		// ARN format: arn:aws:<service>:<region>:<account>:<resource>
		parts := strings.SplitN(arn, ":", 6)
		if len(parts) >= 5 {
			return parts[4]
		}
	}
	return ""
}
