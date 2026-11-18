// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/remediation"
	"github.com/DrSkyle/cloudslash/v2/pkg/telemetry"
	"github.com/spf13/cobra"
)

var (
	planFile   string
	planDryRun bool
)

// PlanCmd derives a remediation plan from the current scan's waste findings and
// prints or writes it as JSON. Plans use the same wire shape as the SaaS, so a
// local plan can be reviewed and executed exactly like a manager-authored one.
var PlanCmd = &cobra.Command{
	Use:   "plan",
	Short: "Generate a remediation plan from the latest scan",
	Long: `Scans infrastructure, flags waste, and derives a remediation plan ordered by
projected savings. The plan uses the same wire format as the SaaS, so local and
manager-authored plans flow through the same review and execution path.

Examples:
  cloudslash plan                      # Scan and print the plan as JSON
  cloudslash plan --file plan.json     # Write the plan to a file
  cloudslash remediate --file plan.json --dry-run`,
	RunE: runPlan,
}

func init() {
	PlanCmd.Flags().StringVar(&planFile, "file", "", "Write the plan JSON to a file instead of stdout")
	PlanCmd.Flags().BoolVar(&planDryRun, "dry-run", false, "Scan but mark the plan for review only (no execution)")
}

func runPlan(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()

	cfg := config
	cfg.Headless = true
	cfg.JsonLogs = true

	e, err := engine.New(ctx, engine.WithConfig(cfg))
	if err != nil {
		return fmt.Errorf("engine initialization failed: %w", err)
	}

	_, g, _, runErr := e.Run(ctx)
	if runErr != nil && runErr != engine.ErrPartialResult {
		if isCredentialError(runErr) {
			fmt.Fprintln(os.Stderr, "No target infrastructure credentials found. Run 'cloudslash init' or configure provider tokens.")
			return nil
		}
		return fmt.Errorf("scan failed: %w", runErr)
	}

	plan := remediation.BuildPlan(g, currentUser())
	telemetry.CountPlan()

	out, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal plan: %w", err)
	}

	if planFile != "" {
		if err := os.WriteFile(planFile, out, 0o644); err != nil {
			return fmt.Errorf("failed to write plan: %w", err)
		}
		fmt.Printf("Plan written to %s (%d actions)\n", planFile, len(plan.Actions))
		return nil
	}

	fmt.Print(string(out))
	return nil
}
