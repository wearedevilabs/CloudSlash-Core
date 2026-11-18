// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package engine

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/history"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/notifier"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/policy"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"gopkg.in/yaml.v3"
)

// performSignalAnalysis detects cost anomalies.
func performSignalAnalysis(g *graph.Graph, slack *notifier.SlackClient, hClient *history.Client) {
	// Snapshot state.
	s := history.Snapshot{
		Timestamp:      time.Now().Unix(),
		ResourceCounts: make(map[string]int),
	}

	g.Mu.RLock()
	for n := range g.GetNodes() {
		s.TotalMonthlyCost += n.Cost
		s.ResourceCounts[n.TypeStr()]++
		if n.IsWaste {
			s.WasteCount++
		}
	}
	g.Mu.RUnlock()

	// Persist
	if err := hClient.Append(s); err != nil {
		// Non-critical failure, just log to debug if needed
	}

	// Analyze window.
	window, err := hClient.LoadWindow(10)
	if err == nil {
		// Analyze with zero budget.
		res := history.Analyze(window, 0)

		// Alert critical signals.
		if len(res.Alerts) > 0 {
			fmt.Println("\n[ COST ANOMALY DETECTED ]")
			for _, alert := range res.Alerts {
				fmt.Printf(" %s\n", alert)
			}
			fmt.Printf(" Current Velocity: %+.2f $/mo per hour\n", res.Velocity)
			if res.Acceleration > 0 {
				fmt.Printf(" Acceleration:     %+.2f $/mo/h^2 (SPEND ACCELERATING)\n", res.Acceleration)

				// Budget alert.
				if slack != nil && res.Acceleration > 20.0 {
					slack.SendBudgetAlert(res.Velocity, res.Acceleration)
				}
			}
			fmt.Println("-----------------------------------------------------------------")
		} else if res.Velocity != 0 {

		}
	}
}

// runPolicyEngine executes CEL policies.
func runPolicyEngine(ctx context.Context, rulesFile string, g *graph.Graph) error {
	// Read rules.
	data, err := os.ReadFile(rulesFile)
	if err != nil {
		return fmt.Errorf("failed to read rules file: %w", err)
	}

	type RuleConfig struct {
		Rules []policy.DynamicRule `yaml:"rules"`
	}
	var config RuleConfig
	if err := yaml.Unmarshal(data, &config); err != nil {
		return fmt.Errorf("failed to parse rules yaml: %w", err)
	}

	// Initialize CEL.
	engine, err := policy.NewCELEngine()
	if err != nil {
		return err
	}

	// Compile rules.
	slog.Info("Compiling Rules", "count", len(config.Rules))
	if err := engine.Compile(config.Rules); err != nil {
		return err
	}

	// Evaluate nodes.
	// Phase 1: Read-only analysis.
	g.Mu.RLock()

	type violation struct {
		Node    *graph.Node
		Matches []policy.DynamicRule
	}
	var pendingUpdates []violation
	violations := 0

	for node := range g.GetNodes() {
		// Create evaluation context.
		evalCtx := policy.EvaluationContext{
			ID:       node.IDStr(),
			Kind:     node.TypeStr(),
			Cost:     node.Cost,
			Tags:     make(map[string]string),
			Resource: node.TypedData,
		}

		// Safely extract tags.
		if tags, ok := node.Properties["Tags"].(map[string]string); ok {
			evalCtx.Tags = tags
		}

		// Evaluate rules.
		// Rules are sorted by priority.
		matches, err := engine.Evaluate(ctx, evalCtx)
		if err != nil {
			continue
		}

		if len(matches) > 0 {
			pendingUpdates = append(pendingUpdates, violation{Node: node, Matches: matches})
		}
	}
	g.Mu.RUnlock()

	// Phase 2: Apply changes.
	if len(pendingUpdates) > 0 {
		g.Mu.Lock()
		defer g.Mu.Unlock()

		violations = len(pendingUpdates)
		for _, v := range pendingUpdates {
			// Mark as waste.
			v.Node.IsWaste = true

			// Append reason.
			// But we log all matching policies for audit trail
			v.Node.WasteReason += fmt.Sprintf("[Policy:%s(P%d)] ", v.Matches[0].ID, v.Matches[0].Priority)

			if len(v.Matches) > 1 {
				v.Node.WasteReason += fmt.Sprintf("(+%d others)", len(v.Matches)-1)
			}
		}
	}

	slog.Info("Policy Scan Complete", "violations", violations)
	return nil
}
