// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/audit"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/capsule"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
)

var (
	revertLimit         int
	revertPlanID        string
	revertLast          bool
	revertDryRun        bool
	revertForce         bool
	revertAllowUnsigned bool
)

// pluginRollbackCaller is injectable for tests; defaults to the live gRPC bridge.
var pluginRollbackCaller = callPluginVerb

// RevertCmd lists reversible S.A.U. interventions and executes single-resource
// or whole-plan (LIFO) rollbacks through the originating provider plugins.
// Core stays 100% cloud-agnostic: it hands the opaque State Capsule captured
// during execution straight back to `cloudslash-plugin-<provider>`.
var RevertCmd = &cobra.Command{
	Use:     "revert [crn]",
	Aliases: []string{"rollback"},
	Short:   "Reverse a single resource or an entire remediation plan via S.A.U.",
	Long: `Reverses CloudSlash remediations using the S.A.U. State Capsules captured
before each change. Core remains cloud-agnostic and delegates execution to the
originating provider plugin in exact reverse (LIFO) order.

Examples:
  cs revert                            # List recent reversible interventions & plans
  cs revert <crn>                      # Revert a single resource
  cs revert --plan <plan_id>           # Revert an entire plan / deployment in reverse order
  cs revert --last                     # Undo the most recent intervention (single or whole plan)
  cs revert --plan <plan_id> --dry-run # Preflight-verify rollback without mutating`,
	Args: cobra.MaximumNArgs(1),
	RunE: runRevert,
}

func init() {
	RevertCmd.Flags().IntVar(&revertLimit, "limit", 20, "Maximum number of entries to show when listing")
	RevertCmd.Flags().StringVar(&revertPlanID, "plan", "", "Revert an entire plan / batch in reverse LIFO order")
	RevertCmd.Flags().BoolVar(&revertLast, "last", false, "Revert the most recent un-reverted intervention (single or whole plan)")
	RevertCmd.Flags().BoolVar(&revertDryRun, "dry-run", false, "Preflight-verify rollback with provider plugin(s) without mutating")
	RevertCmd.Flags().BoolVar(&revertForce, "force", false, "Skip interactive confirmation prompt")
	RevertCmd.Flags().BoolVar(&revertAllowUnsigned, "allow-unsigned", false, "Allow unsigned local provider plugins")
}

func runRevert(cmd *cobra.Command, args []string) error {
	capStore, err := capsule.OpenDefault()
	if err != nil {
		return fmt.Errorf("cannot open S.A.U. capsule store: %w", err)
	}

	// Execution mode: single CRN, whole plan, or --last.
	if len(args) == 1 || revertPlanID != "" || revertLast {
		var targets []capsule.Capsule
		var scopeLabel string
		switch {
		case revertPlanID != "":
			targets, err = capStore.PendingForPlan(revertPlanID)
			scopeLabel = fmt.Sprintf("plan %s", revertPlanID)
		case revertLast:
			targets, err = capStore.LatestPendingBatch()
			scopeLabel = "latest intervention"
		default:
			c, cErr := capStore.LatestPendingForCRN(args[0])
			err = cErr
			if c != nil {
				targets = []capsule.Capsule{*c}
			}
			scopeLabel = args[0]
		}
		if err != nil {
			return fmt.Errorf("load S.A.U. capsules: %w", err)
		}
		if len(targets) == 0 {
			return fmt.Errorf("no un-reverted S.A.U. state capsule found for %s", scopeLabel)
		}

		title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00FF99"))
		dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#9D8FB0"))
		fmt.Printf("\n%s (%s — %d action(s) in reverse LIFO order)\n\n", title.Render("S.A.U. ROLLBACK PLAN"), scopeLabel, len(targets))
		for i, c := range targets {
			fmt.Printf("  %d. %-10s %s  %s\n", i+1, c.RollbackAction, c.CRN, dim.Render(fmt.Sprintf("(was: %s, capsule: %s)", c.Action, c.ID)))
		}
		fmt.Println()

		if !revertDryRun && !revertForce {
			fmt.Printf("Type 'yes' to revert %d action(s): ", len(targets))
			scanner := bufio.NewScanner(os.Stdin)
			scanner.Scan()
			if strings.TrimSpace(scanner.Text()) != "yes" {
				fmt.Println("Cancelled.")
				return nil
			}
		}

		var auditLogger *audit.Logger
		if !revertDryRun {
			auditLogger, _ = openAuditLogger()
			if auditLogger != nil {
				defer auditLogger.Store().Close()
			}
		}

		// Targets are already in LIFO order from PendingForPlan / LatestPendingBatch,
		// so pass directly to executeCapsulesInOrder.
		return executeCapsulesInOrder(cmd.Context(), targets, capStore, auditLogger, revertAllowUnsigned, revertDryRun)
	}

	// Listing mode: show S.A.U. capsules + historical audit entries.
	caps, _ := capStore.ListAll()
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#9D8FB0"))
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00FF99")).MarginBottom(1)
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#A8E6CF"))
	warnStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#F5A623"))

	fmt.Println(title.Render("S.A.U. REVERSIBLE INTERVENTIONS"))
	fmt.Println()

	shown := 0
	for i := len(caps) - 1; i >= 0 && shown < revertLimit; i-- {
		c := caps[i]
		state := warnStyle.Render("REVERSIBLE")
		if c.Reverted {
			state = okStyle.Render("REVERTED")
		}
		planSuffix := ""
		if c.PlanID != "" {
			planSuffix = dim.Render(fmt.Sprintf("  [plan %s]", c.PlanID))
		}
		fmt.Printf("  %s  %-10s %-10s %s%s\n",
			c.ExecutedAt.Format("2006-01-02 15:04"),
			state,
			c.Action,
			c.CRN,
			planSuffix,
		)
		fmt.Printf("    %s\n", dim.Render(fmt.Sprintf("rollback=%s · capsule=%s · snapshot_keys=%d", c.RollbackAction, c.ID, len(c.Snapshot))))
		shown++
	}

	// Fallback to legacy audit ledger entries if no capsules recorded yet.
	if shown == 0 {
		if store, aErr := audit.OpenDefault(); aErr == nil {
			defer store.Close()
			if events, lErr := store.List(0); lErr == nil {
				for i := len(events) - 1; i >= 0 && shown < revertLimit; i-- {
					e := events[i]
					if e.Action != audit.ActionPurge && e.Action != audit.ActionQuarantine {
						continue
					}
					planID, _ := e.Meta["plan_id"].(string)
					suffix := ""
					if planID != "" {
						suffix = dim.Render(fmt.Sprintf("  [plan %s]", planID))
					}
					fmt.Printf("  %s  %-10s %s%s\n",
						e.Timestamp.Format("2006-01-02 15:04"),
						e.Action,
						e.CRN,
						suffix,
					)
					fmt.Printf("    %s\n", dim.Render(fmt.Sprintf("by %s — %s", e.Actor, e.Reason)))
					shown++
				}
			}
		}
	}

	if shown == 0 {
		fmt.Println(dim.Render("  No remediations recorded yet."))
	} else {
		fmt.Println()
		fmt.Println(dim.Render("  Tip: cs revert <crn>  |  cs revert --plan <plan_id>  |  cs revert --last"))
	}
	return nil
}

// executeCapsulesRollback reverses executed capsules in reverse LIFO order
// (called by automatic mid-plan Saga rollback in remediate.go).
func executeCapsulesRollback(ctx context.Context, executed []capsule.Capsule, store *capsule.Store, auditLogger *audit.Logger, allowUnsigned, dryRun bool) error {
	lifo := make([]capsule.Capsule, len(executed))
	for i := range executed {
		lifo[len(executed)-1-i] = executed[i]
	}
	return executeCapsulesInOrder(ctx, lifo, store, auditLogger, allowUnsigned, dryRun)
}

func executeCapsulesInOrder(ctx context.Context, targets []capsule.Capsule, store *capsule.Store, auditLogger *audit.Logger, allowUnsigned, dryRun bool) error {
	var errs []error
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#A8E6CF")).Bold(true)
	for i, c := range targets {
		verb := c.RollbackAction
		if verb == "" {
			verb = capsule.DefaultRollbackVerb(c.Action, c.Snapshot)
		}
		props := make(map[string]string, len(c.Snapshot)+3)
		for k, v := range c.Snapshot {
			props[k] = v
		}
		props["original_action"] = c.Action
		props["capsule_id"] = c.ID
		if c.PlanID != "" {
			props["plan_id"] = c.PlanID
		}

		ok, msg, _, err := pluginRollbackCaller(ctx, c.CRN, verb, props, allowUnsigned, dryRun)
		if err != nil || !ok {
			if err != nil {
				msg = err.Error()
			}
			fmt.Printf("  %d/%d ✗ %s %s: %s\n", i+1, len(targets), verb, c.CRN, msg)
			errs = append(errs, fmt.Errorf("revert %s (%s): %s", c.CRN, verb, msg))
			if auditLogger != nil && !dryRun {
				_, _ = auditLogger.Log(context.Background(), audit.ActionRestore, c.CRN, audit.OutcomeFailed,
					fmt.Sprintf("rollback %s failed: %s", verb, msg),
					map[string]any{"plan_id": c.PlanID, "capsule_id": c.ID, "rollback_action": verb})
			}
			continue
		}

		if dryRun {
			fmt.Printf("  %d/%d %s %s %s (dry-run ready)\n", i+1, len(targets), okStyle.Render("✓"), verb, c.CRN)
			continue
		}

		if store != nil {
			_ = store.MarkReverted(c.ID, "reverted")
		}
		if auditLogger != nil {
			_, _ = auditLogger.Log(context.Background(), audit.ActionRestore, c.CRN, audit.OutcomeSuccess,
				fmt.Sprintf("reverted %s via %s (capsule %s)", c.Action, verb, c.ID),
				map[string]any{"plan_id": c.PlanID, "capsule_id": c.ID, "rollback_action": verb})
		}
		fmt.Printf("  %d/%d %s Reverted %s via %s\n", i+1, len(targets), okStyle.Render("✓"), c.CRN, verb)
	}
	return errors.Join(errs...)
}
