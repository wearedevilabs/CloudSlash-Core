// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package remediation

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/DrSkyle/cloudslash/v2/pkg/resource"
)

// Generator creates remediation plans.
type Generator struct {
	Graph  *graph.Graph
	Logger *slog.Logger
}

// NewGenerator initializes the generator.
func NewGenerator(g *graph.Graph, logger *slog.Logger) *Generator {
	if logger == nil {
		logger = slog.Default()
	}
	return &Generator{Graph: g, Logger: logger}
}

var idRegex = regexp.MustCompile("^[a-zA-Z0-9._/:-]+$")

// PlanAction is a remediation step.
type PlanAction struct {
	ID          string                 `json:"id"`
	Type        string                 `json:"type"`
	Operation   string                 `json:"operation"`
	Description string                 `json:"description"`
	Parameters  map[string]interface{} `json:"parameters,omitempty"`

	// Transaction Safety
	PreConditions  []Condition `json:"pre_conditions,omitempty"`
	PostConditions []Condition `json:"post_conditions,omitempty"`
	Rollback       *PlanAction `json:"rollback,omitempty"`
}

// Condition is a verification check.
type Condition struct {
	Type   string            `json:"type"` // e.g. "EXISTS", "STATUS", "TAG_MATCH"
	Params map[string]string `json:"params"`
}

// TransactionManifest is the remediation log.
type TransactionManifest struct {
	Version     string       `json:"version"`
	GeneratedAt time.Time    `json:"generated_at"`
	Actions     []PlanAction `json:"actions"`
}

// Deprecated: Use TransactionManifest
type RemediationPlan = TransactionManifest

// GenerateRemediationPlan creates a JSON plan.
func (g *Generator) GenerateRemediationPlan(path string) error {
	plan := RemediationPlan{
		Version:     "1.0",
		GeneratedAt: time.Now(),
		Actions:     []PlanAction{},
	}

	g.Graph.Mu.RLock()
	defer g.Graph.Mu.RUnlock()

	for node := range g.Graph.Store.GetAllNodes() {
		if !node.IsWaste {
			continue
		}

		// Parse Resource ID.
		resourceID := extractResourceID(node.IDStr())
		if !idRegex.MatchString(resourceID) {
			// Skip malformed IDs silently or log.
			continue
		}

		// S.A.U. replaces Lazarus: resource CRN is logged as the saga ID for the audit trail.
		// crdt.NewSaga(resourceID) is invoked per-resource in executor.go during execution.
		// No S3 tombstone write required — state is recorded in-process via DeltaState.

		// Phase 2: Action Definition
		action := PlanAction{
			ID:   resourceID,
			Type: node.TypeStr(),
		}

		region := "unknown"
		if r, ok := node.Properties["region"].(string); ok {
			region = r
		}

		expiry := time.Now().AddDate(0, 0, 30).Format("2006-01-02")
		params := map[string]interface{}{
			"Region": region,
			"Tags": map[string]string{
				"CloudSlash:Status":     "Purgatory",
				"CloudSlash:ExpiryDate": expiry,
			},
		}

		// Default Pre-condition: Resource must exist.
		action.PreConditions = append(action.PreConditions, Condition{
			Type:   "EXISTS",
			Params: map[string]string{"ID": resourceID, "Region": region},
		})

		// Resolve a provider-neutral canonical type so the generator switches on
		// vocabulary, not raw provider strings. The provider is taken from the
		// node's CRN; unknown providers fall back to the literal type.
		provider := nodeProvider(node)
		canonical := node.TypeStr()
		if c, ok := resource.CanonicalType(provider, node.TypeStr()); ok {
			canonical = c
		}

		switch canonical {
		case resource.ComputeInstance:
			action.Operation = "STOP"
			action.Description = "Tag and Stop Compute Instance"

			// Post-condition: Instance State = stopped
			action.PostConditions = append(action.PostConditions, Condition{
				Type:   "STATUS_MATCH",
				Params: map[string]string{"ID": resourceID, "Region": region, "Value": "stopped"},
			})

			// Rollback: Start Instance
			action.Rollback = &PlanAction{
				ID: resourceID, Type: node.TypeStr(), Operation: "START",
				Description: "Rollback: Start Instance",
				Parameters:  map[string]interface{}{"Region": region},
			}

		case resource.BlockStorageVolume:
			isGP2 := false
			if v, ok := node.Properties["IsGP2"].(bool); ok && v {
				isGP2 = true
			}

			if isGP2 {
				action.Operation = "MODIFY"
				action.Description = "Upgrade Volume to gp3"
				params["VolumeType"] = "gp3"

				action.PostConditions = append(action.PostConditions, Condition{
					Type:   "PROPERTY_MATCH",
					Params: map[string]string{"ID": resourceID, "Region": region, "Property": "VolumeType", "Value": "gp3"},
				})
			} else {
				action.Operation = "SNAPSHOT_AND_DELETE" // Upgraded from DELETE
				action.Description = "Snapshot, Tag and Delete Block Storage Volume"
			}

		case resource.ManagedDatabase:
			action.Operation = "STOP"
			action.Description = "Tag and Stop Managed Database"
			action.PostConditions = append(action.PostConditions, Condition{
				Type:   "STATUS_MATCH",
				Params: map[string]string{"ID": resourceID, "Region": region, "Value": "stopped"},
			})
			action.Rollback = &PlanAction{
				ID: resourceID, Type: node.TypeStr(), Operation: "START",
				Description: "Rollback: Start Database Instance",
			}

		case resource.NetworkGateway:
			action.Operation = "DELETE"
			action.Description = "Delete Network Gateway"
			action.PostConditions = append(action.PostConditions, Condition{
				Type:   "NOT_EXISTS",
				Params: map[string]string{"ID": resourceID, "Region": region},
			})

		case resource.NetworkAddress:
			action.Operation = "RELEASE"
			action.Description = "Release Network Address"
			action.PostConditions = append(action.PostConditions, Condition{
				Type:   "NOT_EXISTS",
				Params: map[string]string{"ID": resourceID, "Region": region},
			})

		case resource.Image:
			action.Operation = "DEREGISTER"
			action.Description = "Deregister Machine Image"
			action.PostConditions = append(action.PostConditions, Condition{
				Type:   "NOT_EXISTS",
				Params: map[string]string{"ID": resourceID, "Region": region},
			})

		// ... (others keep basic DELETE) ...
		default:
			action.Operation = "DELETE" // Conservative default if known waste
			action.Description = fmt.Sprintf("Delete %s", node.TypeStr())
			action.PostConditions = append(action.PostConditions, Condition{
				Type:   "NOT_EXISTS",
				Params: map[string]string{"ID": resourceID, "Region": region},
			})
		}

		action.Parameters = params
		plan.Actions = append(plan.Actions, action)
	}

	// Ensure deterministic output
	sort.Slice(plan.Actions, func(i, j int) bool {
		return plan.Actions[i].ID < plan.Actions[j].ID
	})

	// Generate Sidecar Script
	if err := g.GenerateBashScript(strings.ReplaceAll(path, ".json", ".sh"), plan); err != nil {
		g.Logger.Warn("Failed to generate safe_cleanup.sh", "error", err)
	}

	// Serialize.
	// Use encoding/json, ensuring imports
	return writeJSON(path, plan)
}

// GenerateBashScript creates a shell script from the plan.
//
// The script is provider-neutral: remediation execution is delegated to the
// CloudSlash CLI itself ('cloudslash remediate --file'), which dispatches each
// action to the responsible provider plugin over gRPC. The core never emits
// cloud-specific CLI commands.
func (g *Generator) GenerateBashScript(path string, plan TransactionManifest) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	fmt.Fprintf(f, "#!/bin/bash\n")
	fmt.Fprintf(f, "# CloudSlash Safe Cleanup Script v%s\n", plan.Version)
	fmt.Fprintf(f, "# Generated: %s\n\n", plan.GeneratedAt)
	fmt.Fprintf(f, "set -e\n\n")

	fmt.Fprintf(f, "# Review the actions below, then execute the plan through the plugin system:\n")
	fmt.Fprintf(f, "#   cloudslash remediate --file '%s' --dry-run   # preview blast radius\n", filepath.Base(path))
	fmt.Fprintf(f, "#   cloudslash remediate --file '%s'             # execute (asks for confirmation)\n\n", filepath.Base(path))

	for _, action := range plan.Actions {
		fmt.Fprintf(f, "printf \"[%%s] %%s — %%s (%%s)\\n\" '%s' '%s' '%s' '%s'\n",
			strings.ReplaceAll(action.ID, "'", "'\\''"),
			strings.ReplaceAll(action.Operation, "'", "'\\''"),
			strings.ReplaceAll(action.Description, "'", "'\\''"),
			strings.ReplaceAll(action.Type, "'", "'\\''"))
	}

	return os.Chmod(path, 0755)
}

// GenerateRestorationPlan creates a restoration plan.
func (g *Generator) GenerateRestorationPlan(path string) error {
	plan := TransactionManifest{
		Version:     "2.0",
		GeneratedAt: time.Now(),
		Actions:     []PlanAction{},
	}

	g.Graph.Mu.RLock()
	defer g.Graph.Mu.RUnlock()

	for node := range g.Graph.Store.GetAllNodes() {
		if !node.IsWaste {
			continue
		}

		resourceID := extractResourceID(node.IDStr())
		if !idRegex.MatchString(resourceID) {
			continue
		}

		action := PlanAction{
			ID:   resourceID,
			Type: node.TypeStr(),
		}

		// Resolve provider-neutral canonical type, falling back to the literal
		// type for unknown providers.
		provider := nodeProvider(node)
		canonical := node.TypeStr()
		if c, ok := resource.CanonicalType(provider, node.TypeStr()); ok {
			canonical = c
		}

		// Common properties
		if tfAddr, ok := node.Properties["TF_ADDRESS"].(string); ok {
			action.Parameters = map[string]interface{}{"TF_ADDRESS": tfAddr}
		} else {
			action.Parameters = make(map[string]interface{})
		}

		switch canonical {
		case resource.ComputeInstance:
			action.Operation = "RESTORE_INSTANCE"
			action.Description = "Start Instance and Import to State"
			plan.Actions = append(plan.Actions, action)

		case resource.BlockStorageVolume:
			action.Operation = "RESTORE_VOLUME"
			action.Description = "Re-attach Volume or Restore from Snapshot"
			if atts, ok := node.Properties["Attachments"].([]interface{}); ok && len(atts) > 0 {
				action.Parameters["Attachments"] = atts
			}
			plan.Actions = append(plan.Actions, action)

		case resource.ManagedDatabase:
			action.Operation = "RESTORE_RDS"
			action.Description = "Start DB Instance"
			plan.Actions = append(plan.Actions, action)
		}
	}

	return writeJSON(path, plan)
}

// GenerateIgnorePlan creates an ignore plan.
func (g *Generator) GenerateIgnorePlan(path string) error {
	plan := TransactionManifest{
		Version:     "2.0",
		GeneratedAt: time.Now(),
		Actions:     []PlanAction{},
	}

	g.Graph.Mu.RLock()
	defer g.Graph.Mu.RUnlock()

	// Sort for deterministic output
	type wasteItem struct {
		Node *graph.Node
	}
	var items []wasteItem

	for node := range g.Graph.Store.GetAllNodes() {
		if node.IsWaste && !node.Justified {
			items = append(items, wasteItem{Node: node})
		}
	}

	sort.Slice(items, func(i, j int) bool {
		return items[i].Node.IDStr() < items[j].Node.IDStr()
	})

	for _, item := range items {
		node := item.Node
		resourceID := extractResourceID(node.IDStr())
		if !idRegex.MatchString(resourceID) {
			continue
		}

		action := PlanAction{
			ID:          resourceID,
			Type:        node.TypeStr(),
			Operation:   "TAG_IGNORE",
			Description: "Apply cloudslash:ignore tag",
			Parameters: map[string]interface{}{
				"Tags": map[string]string{"cloudslash:ignore": "true"},
				"ARN":  node.IDStr(),
			},
		}
		plan.Actions = append(plan.Actions, action)
	}

	return writeJSON(path, plan)
}

func extractResourceID(id string) string {
	// 1. Try CRN
	if strings.HasPrefix(id, "crn:") {
		if parsed, err := crn.Parse(id); err == nil {
			return parsed.ID
		}
	}

	// 2. Try ARN
	if resource, ok := arnResource(id); ok {
		// Use fields function to split by / or : safely
		parts := strings.FieldsFunc(resource, func(r rune) bool {
			return r == '/' || r == ':'
		})
		if len(parts) > 0 {
			return parts[len(parts)-1]
		}
		return resource
	}
	return id
}

// nodeProvider returns the lowercase provider segment of a node's CRN
// (e.g. "aws", "gcp", "azure"), or "" when the node carries no CRN.
func nodeProvider(node *graph.Node) string {
	if node == nil {
		return ""
	}
	return strings.ToLower(node.CRN.Provider)
}

// arnResource returns the resource segment of an AWS ARN
// (arn:partition:service:region:account:resource), or ok=false if id is not a
// well-formed ARN. This replaces aws-sdk-go-v2/aws/arn.Parse so the core
// remediation package stays provider-agnostic.
func arnResource(id string) (string, bool) {
	if !strings.HasPrefix(id, "arn:") {
		return "", false
	}
	// Split into 6 components; resource is everything after the 5th colon.
	parts := strings.SplitN(id, ":", 6)
	if len(parts) < 6 {
		return "", false
	}
	return parts[5], true
}

func writeJSON(path string, data interface{}) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	encoder := json.NewEncoder(f)
	encoder.SetIndent("", "  ")
	return encoder.Encode(data)
}
