// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/aibridge"
	"github.com/DrSkyle/cloudslash/v2/pkg/agent/guardrail"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/remediation"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/DrSkyle/cloudslash/v2/pkg/snap"
	"github.com/spf13/cobra"
)

// AICmd groups local Any-AI Bridge response handling commands.
var AICmd = &cobra.Command{
	Use:   "ai",
	Short: "Validate and compile replies pasted from any AI chat (never executes)",
	Long: `Processes fenced ` + "```cloudslash" + ` JSON blocks returned by any external AI chat.
All actions are validated locally against your capsule mapping, compiled through
CloudSlash's remediation planner, and checked by safety guardrails. Nothing is
ever executed automatically.`,
}

var aiPasteCmd = &cobra.Command{
	Use:   "paste [file|-]",
	Short: "Parse, validate, and de-redact an AI response block (dry-run only)",
	Long: `Reads an AI response from the OS clipboard (no argument), stdin ('-'), or a file.
Extracts exactly one fenced ` + "```cloudslash" + ` JSON block, validates its schema
strictly, de-pseudonymizes resource IDs using ~/.cloudslash/ai/capsules/, and:

  - propose_plan: evaluates guardrails, prints a dry-run table, writes a
                  reviewable plan file to ~/.cloudslash/ai/plans/<id>.json,
                  and NEVER executes.
  - query:        runs the read-only query against the local snapshot.
  - explain:      prints the structured explanation cleanly.`,
	Args: cobra.MaximumNArgs(1),
	RunE: runAIPaste,
}

func init() {
	AICmd.AddCommand(aiPasteCmd)
}

func readInputSource(args []string) (string, error) {
	if len(args) == 0 || args[0] == "" {
		return aibridge.ReadClipboard()
	}
	if args[0] == "-" {
		raw, err := io.ReadAll(os.Stdin)
		if err != nil {
			return "", fmt.Errorf("read stdin: %w", err)
		}
		return string(raw), nil
	}
	raw, err := os.ReadFile(args[0])
	if err != nil {
		return "", fmt.Errorf("read %s: %w", args[0], err)
	}
	return string(raw), nil
}

func runAIPaste(cmd *cobra.Command, args []string) error {
	raw, err := readInputSource(args)
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("resolve home directory: %w", err)
	}
	baseDir := filepath.Join(home, ".cloudslash")
	return processAIPasteInput(cmd.Context(), baseDir, raw, os.Stdout, os.Stderr)
}

func processAIPasteInput(ctx context.Context, baseDir, raw string, out, errOut io.Writer) error {
	resp, err := aibridge.ParseResponse(raw)
	if err != nil {
		return err
	}

	mapping, err := aibridge.LoadMapping(baseDir, resp.CapsuleID)
	if err != nil {
		return err
	}

	switch resp.Type {
	case aibridge.TypeExplain:
		fmt.Fprintf(out, "EXPLANATION (capsule %s)\n", resp.CapsuleID)
		fmt.Fprintln(out, strings.Repeat("─", 60))
		fmt.Fprintln(out, strings.TrimSpace(resp.Explanation))
		fmt.Fprintf(out, "\nNext: continue this thread with 'cs ask \"<follow-up>\" --continue %s'\n", resp.CapsuleID)
		return nil

	case aibridge.TypeQuery:
		srv := newMCPServer(baseDir)
		res, err := srv.toolQueryResources(ctx, map[string]any{
			"provider":   resp.Query.Provider,
			"region":     resp.Query.Region,
			"query":      resp.Query.Text,
			"waste_only": resp.Query.WasteOnly,
			"min_cost":   resp.Query.MinCost,
			"limit":      resp.Query.Limit,
		})
		if err != nil {
			return err
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(res); err != nil {
			return err
		}
		fmt.Fprintf(errOut, "\n[cloudslash] read-only query complete. Continue with: cs ask \"<follow-up>\" --continue %s\n", resp.CapsuleID)
		return nil

	case aibridge.TypeProposePlan:
		return compileAndPrintAIPlan(baseDir, resp, mapping, out, errOut)

	default:
		return fmt.Errorf("unsupported response type %q", resp.Type)
	}
}

func compileAndPrintAIPlan(baseDir string, resp *aibridge.Response, mapping *aibridge.Mapping, out, errOut io.Writer) error {
	resolved, warnings, err := aibridge.ResolvePlanItems(resp, mapping)
	if err != nil {
		return err
	}
	for _, w := range warnings {
		fmt.Fprintf(errOut, "[cloudslash] warning: %s\n", w)
	}
	if len(resolved) == 0 {
		return fmt.Errorf("no valid resources remained after de-pseudonymizing capsule %s", resp.CapsuleID)
	}

	g, _, err := snap.Load(baseDir)
	if err != nil {
		return fmt.Errorf("load local snapshot: %w", err)
	}
	if g == nil {
		return fmt.Errorf("no local snapshot found in %s — run 'cs scan' first", baseDir)
	}

	// Build remediation candidates through Core's authoritative plan compiler path
	// (matching cloudslash_compile_plan in mcp.go) and evaluate safety guardrails.
	candidates := make([]remediation.Candidate, 0, len(resolved))
	type evalRow struct {
		item       aibridge.ResolvedPlanItem
		decision   guardrail.Decision
		violations []guardrail.Violation
		blocked    bool
		inPlan     bool
	}
	rows := make([]evalRow, 0, len(resolved))
	evaluator := guardrail.NewPolicyEvaluator(g)

	for _, item := range resolved {
		parsedCRN, pErr := crn.Parse(item.CRN)
		var node *graph.Node
		if pErr == nil {
			node = g.GetNode(parsedCRN)
		}
		var props map[string]any
		resType := "resource"
		cost := item.EstMonthlySavings
		blastScore := 0

		if node != nil {
			resType = node.CRN.Service + "/" + node.CRN.Type
			if node.Cost > 0 {
				cost = node.Cost
			}
			props = make(map[string]any, len(node.Properties)+1)
			for k, v := range node.Properties {
				props[k] = v
			}
			g.Mu.RLock()
			deps := len(g.GetReverseEdges(node.GraphID))
			g.Mu.RUnlock()
			if deps > 0 {
				blastScore = deps * 25
				if blastScore > 100 {
					blastScore = 100
				}
			}
		} else {
			props = map[string]any{}
		}

		// Map AI action verb onto remediation.ResolveActionVerb's supported verbs.
		switch item.Action {
		case aibridge.ActionResize:
			props["suggested_action"] = "shrink"
		case aibridge.ActionDelete, aibridge.ActionQuarantine:
			props["suggested_action"] = item.Action
		case aibridge.ActionTag:
			// Tagging is non-destructive; preserve as advisory action.
			props["suggested_action"] = "review"
		}
		if item.EstMonthlySavings > 0 {
			props["projected_savings_usd"] = item.EstMonthlySavings
		}

		blocked := remediation.IsBlocked(props)
		if !blocked {
			candidates = append(candidates, remediation.Candidate{
				CRN:          item.CRN,
				ResourceType: resType,
				Cost:         cost,
				IsWaste:      true,
				Reason:       item.Reason,
				Props:        props,
			})
		}

		guardAction := "MODIFY"
		if item.Action == aibridge.ActionDelete {
			guardAction = "DELETE"
		}
		var dec guardrail.Decision
		var violations []guardrail.Violation
		if blocked {
			dec = guardrail.Blocked
			violations = []guardrail.Violation{{
				Type:        "policy_blocked",
				Message:     "Resource is blocked by policy or PII classification",
				ResourceCRN: item.CRN,
			}}
		} else if pErr == nil {
			dec, violations = evaluator.EvaluateWithViolations(guardrail.ActionIntention{
				TargetCRN:        parsedCRN,
				Action:           guardAction,
				BlastRadiusScore: blastScore,
			})
		} else {
			dec = guardrail.RequiresApproval
		}

		rows = append(rows, evalRow{
			item:       item,
			decision:   dec,
			violations: violations,
			blocked:    blocked,
			inPlan:     !blocked && item.Action != aibridge.ActionTag,
		})
	}

	plan := remediation.BuildPlanFromCandidates(candidates, "ai-bridge:"+resp.CapsuleID)

	// Print dry-run table (NEVER executes).
	fmt.Fprintf(out, "AI-PROPOSED PLAN (DRY-RUN ONLY — NOTHING EXECUTED)\n")
	fmt.Fprintf(out, "Capsule: %s | Plan ID: %s\n\n", resp.CapsuleID, plan.PlanID)

	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "ALIAS\tACTION\tEST $/MO\tGUARDRAIL\tRESOURCE\tNOTES")
	var totalSavings float64
	for _, r := range rows {
		notes := r.item.Reason
		if len(r.violations) > 0 {
			msgs := make([]string, 0, len(r.violations))
			for _, v := range r.violations {
				msgs = append(msgs, v.Type+": "+v.Message)
			}
			notes = strings.Join(msgs, "; ")
		}
		if !r.blocked {
			totalSavings += r.item.EstMonthlySavings
		}
		fmt.Fprintf(tw, "%s\t%s\t%.2f\t%s\t%s\t%s\n",
			r.item.Alias, r.item.Action, r.item.EstMonthlySavings, r.decision, r.item.CRN, notes)
	}
	_ = tw.Flush()

	plansDir := filepath.Join(baseDir, "ai", "plans")
	if err := os.MkdirAll(plansDir, 0o700); err != nil {
		return fmt.Errorf("create AI plans dir: %w", err)
	}
	_ = os.Chmod(plansDir, 0o700)
	planPath := filepath.Join(plansDir, plan.PlanID+".json")

	rawPlan, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal plan: %w", err)
	}
	if err := os.WriteFile(planPath, append(rawPlan, '\n'), 0o600); err != nil {
		return fmt.Errorf("write plan file: %w", err)
	}

	fmt.Fprintf(out, "\nEstimated monthly savings: $%.2f (%d compilable action(s), %d skipped/advisory)\n",
		totalSavings, len(plan.Actions), len(rows)-len(plan.Actions))
	fmt.Fprintf(out, "Saved reviewable plan: %s\n", planPath)
	fmt.Fprintf(out, "Next (dry-run review): cs remediate --file %s --dry-run\n", planPath)
	fmt.Fprintf(out, "Pending approvals:     cs approval list\n")
	return nil
}
