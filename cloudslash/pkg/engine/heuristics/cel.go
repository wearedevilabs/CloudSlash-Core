// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package heuristics

import (
	"context"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/policy"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// CelHeuristic evaluates the user-defined CEL policies (PolicyMesh) against
// every node in the graph and flags matches as waste. Rules are authored as
// YAML/JSON and loaded at runtime by the daemon (via the REST API or the
// ~/.cloudslash/policies loader) into policy.GetGlobalEngine — they are never
// hardcoded in the core. The AWS plugin contributes no heuristics; it only adds
// generic properties (e.g. metrics_cpu_max_7d) that these rules evaluate.
type CelHeuristic struct {
	// engine, when non-nil, is used instead of the global singleton. It exists
	// for tests that want to evaluate a private rule set.
	engine *policy.CELEngine
}

// NewCelHeuristic returns a CEL heuristic that evaluates the given engine's
// rules. Passing nil selects the global (user-configured) policy engine.
func NewCelHeuristic(e *policy.CELEngine) *CelHeuristic {
	return &CelHeuristic{engine: e}
}

// Name returns the heuristic name.
func (h *CelHeuristic) Name() string { return "PolicyMesh" }

// Run evaluates all compiled CEL rules against every node, marking matches with
// a block or warn action as waste.
func (h *CelHeuristic) Run(ctx context.Context, g *graph.Graph, _ *ScannerContext) (*HeuristicStats, error) {
	eng := h.engine
	if eng == nil {
		eng = policy.GetGlobalEngine()
	}
	if eng == nil {
		return nil, nil
	}

	stats := &HeuristicStats{}

	g.Mu.Lock()
	defer g.Mu.Unlock()

	for node := range g.Store.GetAllNodes() {
		tags, _ := node.Properties["Tags"].(map[string]string)

		ec := policy.EvaluationContext{
			ID:       node.IDStr(),
			Kind:     kindOf(node),
			Cost:     node.Cost,
			Tags:     tags,
			Traits:   node.Traits,
			Provider: node.CRN.Provider,
			Region:   node.CRN.Region,
			Props:    node.Properties,
			Resource: node.TypedData,
		}

		matches, err := eng.Evaluate(ctx, ec)
		if err != nil || len(matches) == 0 {
			continue
		}

		for _, r := range matches {
			if r.Action != "block" && r.Action != "warn" {
				continue
			}
			if !node.IsWaste {
				node.IsWaste = true
				stats.ItemsFound++
			}
			if r.Priority > node.RiskScore {
				node.RiskScore = r.Priority
			}
			if r.Message != "" {
				reason, _ := node.Properties["Reason"].(string)
				if reason != "" {
					reason += "; "
				}
				node.Properties["Reason"] = reason + r.Message
			}
		}
	}

	return stats, nil
}

// kindOf derives the CEL `kind` value from a node's CRN (service:type), e.g.
// "ec2:instance" or "s3:bucket". It is reliable for both plugin-streamed nodes
// and locally-constructed graphs because the CRN always carries service/type.
func kindOf(node *graph.Node) string {
	if node.CRN.Service == "" {
		return node.TypeStr()
	}
	k := node.CRN.Service + ":" + node.CRN.Type
	return k
}

func init() {
	Register(&CelHeuristic{})
}
