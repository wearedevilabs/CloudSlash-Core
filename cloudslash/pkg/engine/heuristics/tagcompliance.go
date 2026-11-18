// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package heuristics

import (
	"context"
	"fmt"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// TagComplianceHeuristic is a provider-agnostic heuristic that flags nodes
// missing required tags. It inspects only graph node properties.
type TagComplianceHeuristic struct {
	RequiredTags []string
}

func (h *TagComplianceHeuristic) Name() string { return "TagComplianceHeuristic" }

func (h *TagComplianceHeuristic) Run(ctx context.Context, g *graph.Graph, sc *ScannerContext) (*HeuristicStats, error) {
	if sc.Config.RequiredTags != "" {
		h.RequiredTags = strings.Split(sc.Config.RequiredTags, ",")
	}
	if len(h.RequiredTags) == 0 {
		return nil, nil
	}
	stats := &HeuristicStats{}

	g.Mu.Lock()
	defer g.Mu.Unlock()

	for node := range g.Store.GetAllNodes() {
		tags, _ := node.Properties["Tags"].(map[string]string)

		missing := []string{}
		for _, req := range h.RequiredTags {
			if _, exists := tags[req]; !exists {
				missing = append(missing, req)
			}
		}

		if len(missing) > 0 {
			if !node.IsWaste {
				node.IsWaste = true
				node.RiskScore = 40
				node.Properties["Reason"] = fmt.Sprintf("Compliance Violation: Missing Tags: %s", strings.Join(missing, ", "))
				stats.ItemsFound++
			} else {
				currentReason, _ := node.Properties["Reason"].(string)
				node.Properties["Reason"] = currentReason + fmt.Sprintf("; Compliance: Missing %s", strings.Join(missing, ", "))
			}
		}
	}
	return stats, nil
}

func init() {
	Register(&TagComplianceHeuristic{})
}
