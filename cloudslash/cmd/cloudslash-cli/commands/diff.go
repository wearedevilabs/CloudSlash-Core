// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/snap"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
)

var (
	diffFrom string
	diffTo   string
	diffList bool
)

var DiffCmd = &cobra.Command{
	Use:   "diff",
	Short: "Compare infrastructure snapshots over time",
	Long:  `Shows what changed between two scan snapshots — new waste, resolved waste, and cost delta.`,
	RunE:  runDiff,
}

func init() {
	DiffCmd.Flags().StringVar(&diffFrom, "from", "", "Starting snapshot date (YYYY-MM-DD) or path")
	DiffCmd.Flags().StringVar(&diffTo, "to", "", "Ending snapshot date (YYYY-MM-DD) or path (default: latest)")
	DiffCmd.Flags().BoolVar(&diffList, "list", false, "List available snapshots")
}

func runDiff(cmd *cobra.Command, args []string) error {
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00FF99"))
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#9D8FB0"))
	added := lipgloss.NewStyle().Foreground(lipgloss.Color("#FF6B9D")).Bold(true)
	resolved := lipgloss.NewStyle().Foreground(lipgloss.Color("#A8E6CF")).Bold(true)
	val := lipgloss.NewStyle().Foreground(lipgloss.Color("#F5A623")).Bold(true)

	home, _ := os.UserHomeDir()
	snapshotDir := filepath.Join(home, ".cloudslash", "snapshots")

	if diffList {
		return listSnapshots(snapshotDir, dim, val)
	}

	snapshots := snap.ListSnapshots(snapshotDir)
	if len(snapshots) < 2 && diffFrom == "" {
		fmt.Println(dim.Render("Not enough snapshots for comparison."))
		fmt.Println(dim.Render("Run scans over multiple days to build snapshot history."))
		return nil
	}

	// Figure out which snapshot to use as the baseline.
	var fromPath, toPath string
	if diffFrom != "" {
		// Handle direct file paths or loose date string searches.
		if _, err := os.Stat(diffFrom); err == nil {
			fromPath = diffFrom
		} else {
			fromPath = findSnapshotByDate(snapshots, diffFrom)
		}
	} else if len(snapshots) >= 2 {
		fromPath = snapshots[len(snapshots)-2]
	}

	// Figure out the comparison target.
	if diffTo != "" {
		if _, err := os.Stat(diffTo); err == nil {
			toPath = diffTo
		} else {
			toPath = findSnapshotByDate(snapshots, diffTo)
		}
	} else if len(snapshots) >= 1 {
		toPath = snapshots[len(snapshots)-1]
	}

	if fromPath == "" || toPath == "" {
		return fmt.Errorf("could not resolve snapshot paths (from=%q, to=%q)", diffFrom, diffTo)
	}

	resolveSnapPath := func(p string) string {
		if filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(snapshotDir, p)
	}

	// Load both graphs into memory so we can diff them.
	fromGraph, fromMeta, err := snap.LoadFromPath(resolveSnapPath(fromPath))
	if err != nil {
		return fmt.Errorf("failed to load 'from' snapshot: %w", err)
	}
	toGraph, toMeta, err := snap.LoadFromPath(resolveSnapPath(toPath))
	if err != nil {
		return fmt.Errorf("failed to load 'to' snapshot: %w", err)
	}

	// Map active waste by CRN for fast lookups.
	fromWaste := make(map[string]float64)
	for n := range fromGraph.GetNodes() {
		if n.IsWaste && !n.Ignored {
			fromWaste[n.IDStr()] = n.Cost
		}
	}

	toWaste := make(map[string]float64)
	for n := range toGraph.GetNodes() {
		if n.IsWaste && !n.Ignored {
			toWaste[n.IDStr()] = n.Cost
		}
	}

	// Identify what was fixed or newly degraded.
	type wasteEntry struct {
		crn  string
		cost float64
	}
	var newWaste, resolvedWaste []wasteEntry
	var newCost, resolvedCost float64

	for crn, cost := range toWaste {
		if _, existed := fromWaste[crn]; !existed {
			newWaste = append(newWaste, wasteEntry{crn, cost})
			newCost += cost
		}
	}
	for crn, cost := range fromWaste {
		if _, stillExists := toWaste[crn]; !stillExists {
			resolvedWaste = append(resolvedWaste, wasteEntry{crn, cost})
			resolvedCost += cost
		}
	}

	// Sort by financial impact.
	sort.Slice(newWaste, func(i, j int) bool { return newWaste[i].cost > newWaste[j].cost })
	sort.Slice(resolvedWaste, func(i, j int) bool { return resolvedWaste[i].cost > resolvedWaste[j].cost })

	// Render the diff summary.
	fmt.Println(title.Render("INFRASTRUCTURE DELTA"))
	if fromMeta != nil && toMeta != nil {
		fmt.Printf("  %s → %s\n\n",
			dim.Render(fromMeta.SavedAt.Format("2006-01-02 15:04")),
			dim.Render(toMeta.SavedAt.Format("2006-01-02 15:04")))
	}

	fmt.Printf("  %-22s %s\n", "New waste", added.Render(fmt.Sprintf("+%d nodes ($%.0f/mo)", len(newWaste), newCost)))
	fmt.Printf("  %-22s %s\n", "Resolved waste", resolved.Render(fmt.Sprintf("-%d nodes ($%.0f/mo saved)", len(resolvedWaste), resolvedCost)))
	netNodes := len(newWaste) - len(resolvedWaste)
	netCost := newCost - resolvedCost
	netSign := "+"
	if netCost < 0 {
		netSign = ""
	}
	fmt.Printf("  %-22s %s\n", "Net change", val.Render(fmt.Sprintf("%+d nodes (%s$%.0f/mo)", netNodes, netSign, netCost)))

	if len(newWaste) > 0 {
		fmt.Println()
		fmt.Println(added.Render("  NEW WASTE"))
		limit := 10
		if len(newWaste) < limit {
			limit = len(newWaste)
		}
		for _, w := range newWaste[:limit] {
			fmt.Printf("    %-40s %s\n", truncDiffStr(w.crn, 38), dim.Render(fmt.Sprintf("$%.0f/mo", w.cost)))
		}
		if len(newWaste) > 10 {
			fmt.Printf("    %s\n", dim.Render(fmt.Sprintf("... and %d more", len(newWaste)-10)))
		}
	}

	if len(resolvedWaste) > 0 {
		fmt.Println()
		fmt.Println(resolved.Render("  RESOLVED"))
		limit := 10
		if len(resolvedWaste) < limit {
			limit = len(resolvedWaste)
		}
		for _, w := range resolvedWaste[:limit] {
			fmt.Printf("    %-40s %s\n", truncDiffStr(w.crn, 38), dim.Render(fmt.Sprintf("$%.0f/mo", w.cost)))
		}
		if len(resolvedWaste) > 10 {
			fmt.Printf("    %s\n", dim.Render(fmt.Sprintf("... and %d more", len(resolvedWaste)-10)))
		}
	}

	return nil
}

func listSnapshots(dir string, dim, val lipgloss.Style) error {
	snapshots := snap.ListSnapshots(dir)
	if len(snapshots) == 0 {
		fmt.Println(dim.Render("No snapshots found."))
		return nil
	}

	fmt.Println(val.Render("AVAILABLE SNAPSHOTS"))
	fmt.Println()
	for _, s := range snapshots {
		_, meta, err := snap.LoadFromPath(filepath.Join(dir, s))
		if err != nil {
			fmt.Printf("  %s  %s\n", filepath.Base(s), dim.Render("(corrupt)"))
			continue
		}
		age := time.Since(meta.SavedAt)
		fmt.Printf("  %-30s  %s  %s\n",
			filepath.Base(s),
			dim.Render(meta.SavedAt.Format("2006-01-02 15:04")),
			dim.Render(fmt.Sprintf("%d nodes, %d waste, $%.0f/mo — %s ago",
				meta.NodeCount, meta.WasteCount, meta.TotalSavings, formatDuration(age))))
	}
	return nil
}

func findSnapshotByDate(snapshots []string, dateStr string) string {
	for _, s := range snapshots {
		if strings.Contains(filepath.Base(s), dateStr) {
			return s
		}
	}
	return ""
}

func truncDiffStr(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	if maxLen < 4 {
		return s[:maxLen]
	}
	return s[:maxLen-3] + "..."
}
