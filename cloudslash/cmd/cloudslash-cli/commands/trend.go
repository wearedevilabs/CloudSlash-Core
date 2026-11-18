// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/trend"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
)

var trendDays int

var TrendCmd = &cobra.Command{
	Use:   "trend",
	Short: "Show infrastructure cost trends over time",
	Long:  `Displays waste cost movement using data collected from each scan. Use --days to adjust the time window.`,
	RunE:  runTrend,
}

func init() {
	TrendCmd.Flags().IntVar(&trendDays, "days", 30, "Number of days to display")
}

func runTrend(cmd *cobra.Command, args []string) error {
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00FF99"))
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#9D8FB0"))
	val := lipgloss.NewStyle().Foreground(lipgloss.Color("#F5A623")).Bold(true)
	green := lipgloss.NewStyle().Foreground(lipgloss.Color("#A8E6CF"))
	red := lipgloss.NewStyle().Foreground(lipgloss.Color("#FF6B9D"))

	home, _ := os.UserHomeDir()
	dataDir := filepath.Join(home, ".cloudslash")

	entries, err := trend.Load(dataDir, trendDays)
	if err != nil {
		return fmt.Errorf("failed to load trend data: %w", err)
	}

	if len(entries) == 0 {
		fmt.Println(dim.Render("No trend data available yet."))
		fmt.Println(dim.Render("Cost trends are recorded after each scan."))
		return nil
	}

	fmt.Println(title.Render("COST TREND"))
	fmt.Printf("  %s\n\n", dim.Render(fmt.Sprintf("Last %d days (%d data points)", trendDays, len(entries))))

	// Summary stats.
	first := entries[0]
	last := entries[len(entries)-1]
	costDelta := last.Savings - first.Savings
	wasteDelta := last.WasteCount - first.WasteCount

	fmt.Printf("  %-22s %s\n", "Current waste", val.Render(fmt.Sprintf("%d nodes", last.WasteCount)))
	fmt.Printf("  %-22s %s\n", "Current savings", val.Render(fmt.Sprintf("$%.0f/mo", last.Savings)))

	if costDelta > 0 {
		fmt.Printf("  %-22s %s\n", "Savings trend", green.Render(fmt.Sprintf("+$%.0f/mo ↑", costDelta)))
	} else if costDelta < 0 {
		fmt.Printf("  %-22s %s\n", "Savings trend", red.Render(fmt.Sprintf("-$%.0f/mo ↓", math.Abs(costDelta))))
	} else {
		fmt.Printf("  %-22s %s\n", "Savings trend", dim.Render("unchanged"))
	}

	if wasteDelta < 0 {
		fmt.Printf("  %-22s %s\n", "Waste trend", green.Render(fmt.Sprintf("%d nodes ↓", wasteDelta)))
	} else if wasteDelta > 0 {
		fmt.Printf("  %-22s %s\n", "Waste trend", red.Render(fmt.Sprintf("+%d nodes ↑", wasteDelta)))
	}

	// ASCII sparkline — waste count over time.
	fmt.Println()
	fmt.Println(dim.Render("  Waste over time:"))
	renderSparkline(entries, dim)

	return nil
}

// renderSparkline draws a simple ASCII bar chart in the terminal.
func renderSparkline(entries []trend.Entry, dim lipgloss.Style) {
	blocks := []string{"▁", "▂", "▃", "▄", "▅", "▆", "▇", "█"}
	width := 50
	if len(entries) < width {
		width = len(entries)
	}

	// Sample entries to fit width.
	step := len(entries) / width
	if step < 1 {
		step = 1
	}

	var sampled []float64
	for i := 0; i < len(entries); i += step {
		sampled = append(sampled, float64(entries[i].WasteCount))
	}

	// Find min/max for normalization.
	minVal, maxVal := sampled[0], sampled[0]
	for _, v := range sampled {
		if v < minVal {
			minVal = v
		}
		if v > maxVal {
			maxVal = v
		}
	}

	sparkRange := maxVal - minVal
	if sparkRange == 0 {
		sparkRange = 1
	}

	var spark strings.Builder
	for _, v := range sampled {
		idx := int((v - minVal) / sparkRange * float64(len(blocks)-1))
		if idx >= len(blocks) {
			idx = len(blocks) - 1
		}
		if idx < 0 {
			idx = 0
		}
		spark.WriteString(blocks[idx])
	}

	bar := lipgloss.NewStyle().Foreground(lipgloss.Color("#6D28D9"))
	fmt.Printf("  %s\n", bar.Render(spark.String()))
	fmt.Printf("  %s%s%s\n",
		dim.Render(entries[0].Timestamp.Format("Jan 02")),
		dim.Render(strings.Repeat(" ", max(0, len(sampled)-14))),
		dim.Render(entries[len(entries)-1].Timestamp.Format("Jan 02")))
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
