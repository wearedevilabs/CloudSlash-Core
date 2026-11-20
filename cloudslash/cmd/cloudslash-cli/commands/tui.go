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
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/DrSkyle/cloudslash/v2/pkg/ops"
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

var (
	tuiDemo          bool
	tuiAllowUnsigned bool
)

func init() {
	TuiCmd.Flags().BoolVar(&tuiDemo, "demo", false, "Explore the dashboard with a clearly-labelled synthetic demo environment (no provider credentials needed)")
	TuiCmd.Flags().BoolVar(&tuiAllowUnsigned, "allow-unsigned", false, "Allow execution of unsigned local plugins (for plugin development)")
}

func runTUI(cmd *cobra.Command) {
	baseCfg := config
	baseCfg.Headless = false
	baseCfg.JsonLogs = false
	baseCfg.AllowUnsignedPlugins = tuiAllowUnsigned

	scanFn := func(ctx context.Context, demo bool) (*graph.Graph, error) {
		cfg := baseCfg
		cfg.MockMode = demo

		e, err := engine.New(ctx, engine.WithConfig(cfg))
		if err != nil {
			return nil, fmt.Errorf("engine init failed: %w", err)
		}
		_, g, _, runErr := e.Run(ctx)
		if runErr != nil && runErr != engine.ErrPartialResult {
			return g, runErr
		}
		if !demo && g != nil {
			// Persist canonical snapshot (~/.cloudslash/state/latest.json) so
			// in-TUI Horizon sync ([S]) and `cs sync` always see this scan.
			_ = ops.SaveSnapshot(g)
		}
		return g, nil
	}

	m := tui.NewDashboardWithScanner(tuiDemo, scanFn)
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "TUI error: %v\n", err)
		os.Exit(1)
	}
}
