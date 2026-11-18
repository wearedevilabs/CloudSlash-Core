// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"context"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/cobra"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine"
	"github.com/DrSkyle/cloudslash/v2/pkg/tui"
)

var TuiCmd = &cobra.Command{
	Use:   "tui",
	Short: "Interactive infrastructure dashboard",
	Long:  `Runs the engine in-process and opens the interactive multi-pane dashboard. No daemon or local server is required.`,
	Run: func(cmd *cobra.Command, args []string) {
		runTUI(cmd)
	},
}

func runTUI(cmd *cobra.Command) {
	ctx := context.Background()

	cfg := config
	cfg.Headless = false
	cfg.JsonLogs = false

	e, err := engine.New(ctx, engine.WithConfig(cfg))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Engine init failed: %v\n", err)
		os.Exit(1)
	}

	fmt.Fprintln(os.Stderr, "Scanning infrastructure...")
	_, g, _, runErr := e.Run(ctx)
	if runErr != nil && runErr != engine.ErrPartialResult {
		// Fall back to an empty graph so the TUI still opens.
		fmt.Fprintf(os.Stderr, "Scan failed: %v (opening empty view)\n", runErr)
		g = nil
	}

	m := tui.NewDashboardFromGraph(g)
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "TUI error: %v\n", err)
		os.Exit(1)
	}
}
