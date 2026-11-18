// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"fmt"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/audit"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
)

var (
	historyLimit int
	historyType  string
)

// HistoryCmd shows the local tamper-evident audit ledger: remediations,
// approvals, and rejections recorded on this machine.
var HistoryCmd = &cobra.Command{
	Use:   "history",
	Short: "Show the local audit ledger (remediations, approvals)",
	Long: `Prints recent events from the immutable audit ledger stored under
~/.cloudslash/audit. Every remediation, approval, and rejection is recorded
here regardless of whether it was triggered from the CLI or a SaaS plan.`,
	RunE: runHistory,
}

func init() {
	HistoryCmd.Flags().IntVar(&historyLimit, "limit", 25, "Maximum number of events to show")
	HistoryCmd.Flags().StringVar(&historyType, "type", "", "Filter by action: purge, quarantine, approve, reject")
}

func runHistory(cmd *cobra.Command, args []string) error {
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
	ok := lipgloss.NewStyle().Foreground(lipgloss.Color("#A8E6CF"))
	bad := lipgloss.NewStyle().Foreground(lipgloss.Color("#FF6B9D"))
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00FF99")).MarginBottom(1)

	outcome := func(s string) string {
		if s == "success" {
			return ok.Render(s)
		}
		return bad.Render(s)
	}

	fmt.Println(title.Render("AUDIT LEDGER"))
	fmt.Println()

	shown := 0
	// Newest first.
	for i := len(events) - 1; i >= 0 && shown < historyLimit; i-- {
		e := events[i]
		if historyType != "" && string(e.Action) != historyType {
			continue
		}
		fmt.Printf("  %s  %-9s %-10s %s\n",
			e.Timestamp.Format("2006-01-02 15:04"),
			e.Action,
			outcome(string(e.Outcome)),
			e.CRN,
		)
		if e.Reason != "" {
			fmt.Printf("    %s\n", dim.Render(e.Reason))
		}
		shown++
	}

	if shown == 0 {
		fmt.Println(dim.Render("  No audit events recorded yet."))
	}
	return nil
}
