// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"fmt"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/audit"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
)

var revertLimit int

// RevertCmd lists recent destructive actions from the audit ledger so an
// operator can see exactly what was changed and by whom. Cloud-side reversal
// is executed through the provider plugin (e.g. restart a stopped instance or
// restore from the safety snapshot recorded at deletion time).
var RevertCmd = &cobra.Command{
	Use:   "revert",
	Short: "Review recent remediations eligible for reversal",
	Long: `Lists recent destructive actions (purge/quarantine) from the immutable
audit ledger. Each entry names the resource, the actor, and the plan that
triggered it — the input an operator needs to reverse a change via the
provider plugin or IaC.`,
	RunE: runRevert,
}

func init() {
	RevertCmd.Flags().IntVar(&revertLimit, "limit", 20, "Maximum number of entries to show")
}

func runRevert(cmd *cobra.Command, args []string) error {
	store, err := audit.OpenDefault()
	if err != nil {
		return fmt.Errorf("cannot open audit store: %w", err)
	}
	defer store.Close()

	events, err := store.List(0)
	if err != nil {
		return fmt.Errorf("cannot read audit ledger: %w", err)
	}

	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#9D8FB0"))
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00FF99")).MarginBottom(1)

	fmt.Println(title.Render("RECENT INTERVENTIONS"))
	fmt.Println()

	shown := 0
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

	if shown == 0 {
		fmt.Println(dim.Render("  No destructive actions recorded."))
	}
	return nil
}
