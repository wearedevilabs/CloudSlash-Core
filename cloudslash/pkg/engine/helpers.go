// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package engine

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/history"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/notifier"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/policy"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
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

// runPolicyEngine discovers and executes all active CEL policies
// (~/.cloudslash/policies/*.yaml, installed packs, and explicit --rules).
func runPolicyEngine(ctx context.Context, rulesFile string, g *graph.Graph) error {
	sources, rules, err := policy.LoadActivePolicies(rulesFile)
	if err != nil {
		return err
	}
	if len(rules) == 0 {
		return nil
	}

	eng, err := policy.NewCELEngine()
	if err != nil {
		return err
	}

	slog.Info("Compiling CEL policies", "sources", len(sources), "rules", len(rules))
	if err := eng.Compile(rules); err != nil {
		return err
	}
	// Sync global engine so S.A.U. guardrails see the same active rules.
	if global := policy.GetGlobalEngine(); global != nil {
		_ = global.Compile(rules)
	}

	// Phase 1: Read-only evaluation.
	g.Mu.RLock()
	type violation struct {
		Node    *graph.Node
		Matches []policy.DynamicRule
	}
	var pendingUpdates []violation

	for node := range g.GetNodes() {
		evalCtx := policy.EvalContextFromNode(node)
		matches, evalErr := eng.Evaluate(ctx, evalCtx)
		if evalErr != nil || len(matches) == 0 {
			continue
		}
		pendingUpdates = append(pendingUpdates, violation{Node: node, Matches: matches})
	}
	g.Mu.RUnlock()

	// Phase 2: Apply policy verdicts & reasons back onto the graph.
	if len(pendingUpdates) > 0 {
		g.Mu.Lock()
		defer g.Mu.Unlock()

		for _, v := range pendingUpdates {
			if v.Node.Properties == nil {
				v.Node.Properties = make(map[string]interface{})
			}
			var ruleIDs []string
			blocked := false
			for _, m := range v.Matches {
				ruleIDs = append(ruleIDs, m.ID)
				if m.Action == "block" && m.EnforcementMode != "shadow" {
					blocked = true
				}
			}
			v.Node.Properties["policy_violations"] = ruleIDs
			// The report grades a finding by its most severe matching rule, so a
			// rule that says "critical" is not reported as "info" because the
			// resource's own risk score happens to be low.
			v.Node.Properties["policy_severity"] = mostSevere(v.Matches)
			v.Node.Properties["policy_message"] = v.Matches[0].Message

			if blocked {
				v.Node.Properties["policy_blocked"] = true
				v.Node.Properties["policy_verdict"] = "BLOCK"
				if v.Node.RiskScore < 95 {
					v.Node.RiskScore = 95
				}
			} else {
				v.Node.IsWaste = true
				v.Node.Properties["is_waste"] = true
				if _, alreadyBlocked := v.Node.Properties["policy_blocked"]; !alreadyBlocked {
					v.Node.Properties["policy_verdict"] = "FLAG"
				}
			}

			reason := fmt.Sprintf("[Policy:%s] %s", v.Matches[0].ID, v.Matches[0].Message)
			if len(v.Matches) > 1 {
				reason += fmt.Sprintf(" (+%d more)", len(v.Matches)-1)
			}
			if v.Node.WasteReason == "" {
				v.Node.WasteReason = reason
			} else if !strings.Contains(v.Node.WasteReason, "[Policy:"+v.Matches[0].ID+"]") {
				v.Node.WasteReason += " | " + reason
			}
		}
	}

	slog.Info("Policy Scan Complete", "violations", len(pendingUpdates), "rules", len(rules))
	return nil
}

// mostSevere returns the highest severity declared by the matching rules.
func mostSevere(rules []policy.DynamicRule) string {
	best := ""
	for _, r := range rules {
		if severityRank(r.Severity) > severityRank(best) {
			best = strings.ToLower(strings.TrimSpace(r.Severity))
		}
	}
	return best
}

func severityRank(s string) int {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "critical":
		return 3
	case "warning":
		return 2
	case "info":
		return 1
	}
	return 0
}
