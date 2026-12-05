// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"context"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"path/filepath"

	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/DrSkyle/cloudslash/v2/pkg/ops"
	"github.com/DrSkyle/cloudslash/v2/pkg/snap"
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
	tuiASCII         bool
	tuiPlugins       []string
)

func init() {
	TuiCmd.Flags().BoolVar(&tuiDemo, "demo", false, "Explore the dashboard with a clearly-labelled synthetic demo environment (no provider credentials needed)")
	TuiCmd.Flags().BoolVar(&tuiAllowUnsigned, "allow-unsigned", false, "Allow execution of unsigned local plugins (for plugin development)")
	TuiCmd.Flags().BoolVar(&tuiASCII, "ascii", false, "Use 1-cell ASCII fallback glyphs instead of Unicode geometric marks")
	TuiCmd.Flags().StringSliceVarP(&tuiPlugins, "plugin", "p", nil, "Only run specific plugin(s), e.g. -p aws (default: all active plugins)")
}

func runTUI(cmd *cobra.Command) {
	baseCfg := config
	baseCfg.Headless = false
	baseCfg.JsonLogs = false
	baseCfg.AllowUnsignedPlugins = tuiAllowUnsigned
	baseCfg.EnabledPlugins = tuiPlugins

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
			// Persist both local snapshot (~/.cloudslash/latest.snap for `cs policy test`,
			// `cs diff`, `cs drift`, `cs status`, `cs audit`, `cs chargeback`) and
			// canonical Horizon snapshot (~/.cloudslash/state/latest.json).
			if home, err := os.UserHomeDir(); err == nil {
				_ = snap.Save(g, filepath.Join(home, ".cloudslash"))
			}
			_ = ops.SaveSnapshot(g)
		}
		return g, nil
	}

	// Isolate Go logger, slog, os.Stdout, and os.Stderr so engine/mock/plugin
	// output never leaks onto the Bubble Tea alt-screen.
	var logSink *os.File
	if home, err := os.UserHomeDir(); err == nil {
		logDir := filepath.Join(home, ".cloudslash", "logs")
		if mkErr := os.MkdirAll(logDir, 0o750); mkErr == nil {
			if lf, openErr := os.OpenFile(filepath.Join(logDir, "tui.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); openErr == nil {
				logSink = lf
			}
		}
	}
	if logSink == nil {
		if dn, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0); err == nil {
			logSink = dn
		}
	}

	origStdout, origStderr := os.Stdout, os.Stderr
	if logSink != nil {
		defer logSink.Close()
		log.SetOutput(logSink)
		slog.SetDefault(slog.New(slog.NewTextHandler(logSink, nil)))
		os.Stdout = logSink
		os.Stderr = logSink
		defer func() {
			os.Stdout = origStdout
			os.Stderr = origStderr
		}()
	} else {
		log.SetOutput(io.Discard)
		slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	}

	m := tui.NewDashboardWithScanner(tuiDemo, scanFn)
	if tuiASCII {
		m.SetASCII(true)
	}
	var opts []tea.ProgramOption
	if in, out, err := tea.OpenTTY(); err == nil {
		defer in.Close()
		defer out.Close()
		opts = append(opts, tea.WithInput(in), tea.WithOutput(out))
	}
	p := tea.NewProgram(m, opts...)
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(origStderr, "TUI error: %v\n", err)
		os.Exit(1)
	}
}
