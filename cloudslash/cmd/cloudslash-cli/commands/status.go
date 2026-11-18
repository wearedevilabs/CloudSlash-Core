// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/approval"
	"github.com/DrSkyle/cloudslash/v2/pkg/snap"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
)

var StatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Quick infrastructure status summary",
	Long:  `Shows waste count, projected savings, and the pending approval queue at a glance, read from the local snapshot and approval stores.`,
	RunE:  runStatus,
}

func runStatus(cmd *cobra.Command, args []string) error {
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#9D8FB0"))
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00FF99")).MarginBottom(1)
	val := lipgloss.NewStyle().Foreground(lipgloss.Color("#F5A623")).Bold(true)

	fmt.Println(title.Render("CLOUDSLASH STATUS"))
	fmt.Println()

	// Recover previous state from the local snapshot store.
	home, _ := os.UserHomeDir()
	cacheDir := filepath.Join(home, ".cloudslash")
	_, meta, _ := snap.Load(cacheDir)

	if meta != nil {
		fmt.Printf("  %-22s %s\n", "Total nodes", val.Render(fmt.Sprintf("%d", meta.NodeCount)))
		fmt.Printf("  %-22s %s\n", "Waste nodes", val.Render(fmt.Sprintf("%d", meta.WasteCount)))
		fmt.Printf("  %-22s %s\n", "Projected savings", val.Render(fmt.Sprintf("$%.0f/mo", meta.TotalSavings)))

		// Pending approvals — engineers need to know they have decisions to make.
		approvalStore, storeErr := approval.NewStore(filepath.Join(home, ".cloudslash", "approvals"))
		if storeErr == nil {
			defer approvalStore.Close()
			if requests, listErr := approvalStore.List(); listErr == nil {
				pendingCount := 0
				for _, r := range requests {
					if r.Status == approval.StatusPending {
						pendingCount++
					}
				}
				pendingStr := val.Render(fmt.Sprintf("%d", pendingCount))
				if pendingCount > 0 {
					pendingStr += lipgloss.NewStyle().Foreground(lipgloss.Color("#FFD166")).Render("  → cloudslash approval list")
				}
				fmt.Printf("  %-22s %s\n", "Pending approvals", pendingStr)
			}
		}

		fmt.Println()
		fmt.Printf("  %-22s %s\n", "Last scan", dim.Render(formatDuration(time.Since(meta.SavedAt))+" ago"))
	} else {
		fmt.Printf("  %-22s %s\n", "Snapshot", dim.Render("none"))
		fmt.Println(dim.Render("  No scan data available. Run 'cloudslash scan' first."))
		return nil
	}

	return nil
}
