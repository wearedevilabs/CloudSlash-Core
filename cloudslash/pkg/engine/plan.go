// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Terraform plan scanning: turns `terraform show -json` output (either a plan
// or a state file) into a graph of resource nodes for shift-left analysis.
package engine

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// tfResource is a single resource entry common to plan and state JSON.
type tfResource struct {
	Address      string    `json:"address"`
	Type         string    `json:"type"`
	ProviderName string    `json:"provider_name"`
	Change       *tfChange `json:"change"`
}

type tfChange struct {
	Actions []string `json:"actions"`
}

type tfPlan struct {
	ResourceChanges []tfResource `json:"resource_changes"`
	Values          *tfValues    `json:"values"`
}

type tfValues struct {
	RootModule tfRootModule `json:"root_module"`
}

type tfRootModule struct {
	Resources []tfResource `json:"resources"`
}

// BuildGraphFromPlanFile parses a `terraform show -json` output file (plan or
// state) into a graph of resource nodes for static shift-left scanning.
func BuildGraphFromPlanFile(path string) (*graph.Graph, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read plan file: %w", err)
	}

	var plan tfPlan
	if err := json.Unmarshal(data, &plan); err != nil {
		return nil, fmt.Errorf("parse plan JSON: %w", err)
	}

	var resources []tfResource
	if len(plan.ResourceChanges) > 0 {
		resources = plan.ResourceChanges
	} else if plan.Values != nil {
		resources = plan.Values.RootModule.Resources
	}
	if len(resources) == 0 {
		return nil, fmt.Errorf("no resources found in plan file")
	}

	g := graph.NewGraph()
	for _, r := range resources {
		if r.Address == "" {
			continue
		}
		provider := providerFromName(r.ProviderName)
		resourceType := r.Type
		if resourceType == "" {
			resourceType = "resource"
		}
		id := r.Address

		props := map[string]interface{}{
			"address":  r.Address,
			"type":     resourceType,
			"provider": provider,
		}
		if r.Change != nil && len(r.Change.Actions) > 0 {
			props["plan_actions"] = strings.Join(r.Change.Actions, ",")
		}

		nodeCRN := crn.New(provider, "unknown", "terraform", resourceType, "", id)
		if err := g.AddNode(nodeCRN, props); err != nil {
			return nil, fmt.Errorf("add %s to graph: %w", r.Address, err)
		}
	}
	// AddNode only queues the node. Wait for the queue to drain so callers can
	// read the graph straight away; without this the scan saw zero resources.
	g.Sync()
	return g, nil
}

// providerFromName maps a Terraform provider source string to a short cloud
// provider identifier ("aws", "gcp", "azure", ...).
func providerFromName(name string) string {
	parts := strings.Split(name, "/")
	if len(parts) == 0 {
		return "unknown"
	}
	last := strings.ToLower(parts[len(parts)-1])
	switch last {
	case "azurerm":
		return "azure"
	case "google", "google-beta":
		return "gcp"
	default:
		return last
	}
}
