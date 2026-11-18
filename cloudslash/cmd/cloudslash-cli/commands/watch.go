// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
)

var (
	watchInterval      string
	watchAlertOnChange bool
)

// WatchCmd implements continuous scanning mode. It runs the engine in-process
// on a fixed interval and diffs each cycle against the previous one.
var WatchCmd = &cobra.Command{
	Use:   "watch",
	Short: "Continuous scanning mode — re-scan on interval and stream diffs",
	Long: `Watch mode runs the engine in-process and triggers periodic infrastructure
scans. After each scan, it compares the results against the previous cycle and
prints a summary of changes: new waste, resolved waste, and cost deltas.

Examples:
  cloudslash watch                     # Re-scan every 5 minutes
  cloudslash watch --interval 2m       # Re-scan every 2 minutes
  cloudslash watch --alert-on-change   # Print alerts only when state changes`,
	RunE: runWatch,
}

func init() {
	WatchCmd.Flags().StringVar(&watchInterval, "interval", "5m", "Re-scan interval (e.g., 30s, 2m, 5m)")
	WatchCmd.Flags().BoolVar(&watchAlertOnChange, "alert-on-change", false, "Only print output when state changes")
}

type watchSummary struct {
	Nodes   int
	Waste   int
	Savings float64
}

func runWatch(cmd *cobra.Command, _ []string) error {
	interval, err := time.ParseDuration(watchInterval)
	if err != nil {
		return fmt.Errorf("invalid interval: %w", err)
	}

	titleStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#F4F4F5"))
	dimStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#71717A"))
	sageStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#4E876A"))
	terraStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#B35446")).Bold(true)
	ochreStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#C29B38"))

	fmt.Fprintf(os.Stderr, "%s %s\n", titleStyle.Render("CLOUDSLASH HORIZON WATCH OBSERVER"), dimStyle.Render("by DrSkyle & devilabs"))
	fmt.Fprintf(os.Stderr, "  %s %s · %s\n\n", sageStyle.Render("[RUNNING]"), dimStyle.Render(fmt.Sprintf("Interval: %s", interval)), dimStyle.Render("Press Ctrl+C to stop"))

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	var prev *watchSummary
	cycle := 0

	scan := func() {
		cycle++
		current, scanErr := doWatchScan(cmd.Context())
		if scanErr != nil {
			fmt.Fprintf(os.Stderr, "  %s Scan cycle %d failed: %v\n", terraStyle.Render("[ERROR]"), cycle, scanErr)
			return
		}

		changed := prev == nil || current.Nodes != prev.Nodes || current.Waste != prev.Waste
		if watchAlertOnChange && !changed {
			fmt.Fprintf(os.Stderr, "  %s Cycle %d — no changes detected\n", dimStyle.Render("[IDLE]"), cycle)
			prev = current
			return
		}

		ts := time.Now().Format("15:04:05")
		tag := sageStyle.Render("[SYNC]")
		if current.Waste > 0 {
			tag = ochreStyle.Render("[WASTE]")
		}

		summary := fmt.Sprintf("%s [%s] Cycle %d: %d resources · %d waste · $%.0f/mo recoverable",
			tag, ts, cycle, current.Nodes, current.Waste, current.Savings)

		if prev != nil {
			nodeDelta := current.Nodes - prev.Nodes
			wasteDelta := current.Waste - prev.Waste
			savingsDelta := current.Savings - prev.Savings

			if nodeDelta != 0 || wasteDelta != 0 {
				deltaStr := fmt.Sprintf(" (Δ nodes:%+d waste:%+d savings:$%+.0f)", nodeDelta, wasteDelta, savingsDelta)
				if wasteDelta > 0 {
					summary += terraStyle.Render(deltaStr)
				} else {
					summary += sageStyle.Render(deltaStr)
				}
			}
		}
		fmt.Println(summary)

		prev = current
	}

	scan() // First scan immediately

	for {
		select {
		case <-ticker.C:
			scan()
		case <-sig:
			fmt.Fprintf(os.Stderr, "\n%s Watch stopped after %d cycles\n", sageStyle.Render("[STOPPED]"), cycle)
			if prev != nil {
				fmt.Fprintf(os.Stderr, "  Final state: %d resources · %d waste · $%.0f/mo recoverable\n",
					prev.Nodes, prev.Waste, prev.Savings)
			}
			return nil
		}
	}
}

func doWatchScan(ctx context.Context) (*watchSummary, error) {
	cfg := config
	cfg.Headless = true
	cfg.JsonLogs = true

	e, err := engine.New(ctx, engine.WithConfig(cfg))
	if err != nil {
		return nil, err
	}

	_, g, _, runErr := e.Run(ctx)
	if runErr != nil && runErr != engine.ErrPartialResult {
		return nil, runErr
	}

	s := &watchSummary{}
	g.Mu.RLock()
	for n := range g.GetNodes() {
		s.Nodes++
		if n.IsWaste {
			s.Waste++
			s.Savings += n.Cost
		}
	}
	g.Mu.RUnlock()
	return s, nil
}
