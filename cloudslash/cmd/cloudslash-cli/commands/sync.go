// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"fmt"

	envconfig "github.com/DrSkyle/cloudslash/v2/pkg/config"
	"github.com/DrSkyle/cloudslash/v2/pkg/ops"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
)

var (
	syncDryRun bool
	syncAPIURL string
)

var syncDescription = `Push the most recent local scan snapshot to CloudSlash Horizon.

Reads ~/.cloudslash/state/latest.json (written by 'cs scan') and uploads it
to the Horizon SaaS API so the dashboard reflects your current infrastructure
state.  Requires an active session — run 'cs login' first.

Examples:
  cs sync                             # Upload latest scan to Horizon
  cs sync --dry-run                   # Preview the payload without sending it
  cs sync --api-url https://api.acme.dev  # Target a self-hosted Horizon instance`

// SyncCmd pushes the local scan graph snapshot to the CloudSlash Horizon SaaS API.
var SyncCmd = &cobra.Command{
	Use:   "sync",
	Short: "Push local scan snapshot to CloudSlash Horizon",
	Long:  syncDescription,
	RunE:  runSync,
}

func init() {
	SyncCmd.Flags().BoolVar(&syncDryRun, "dry-run", false, "Print the payload that would be sent without actually sending it")
	SyncCmd.Flags().StringVar(&syncAPIURL, "api-url", envconfig.HorizonAPIURL(), "Horizon API base URL (env: CLOUDSLASH_API_URL)")
}

// Style palette shared across all output in this command.
var (
	syncTitle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00FF99"))
	syncDim     = lipgloss.NewStyle().Foreground(lipgloss.Color("#9D8FB0"))
	syncSuccess = lipgloss.NewStyle().Foreground(lipgloss.Color("#A8E6CF")).Bold(true)
)

func runSync(cmd *cobra.Command, args []string) error {
	res, err := ops.Sync(cmd.Context(), ops.SyncInput{
		DryRun: syncDryRun,
		APIURL: syncAPIURL,
	})
	if err != nil {
		return err
	}

	switch {
	case res.NotLoggedIn:
		fmt.Println(syncDim.Render("Run 'cs login' first."))
	case res.Expired:
		fmt.Println(syncDim.Render("Session expired. Run 'cs login' to re-authenticate."))
	case res.NoScanData:
		fmt.Println(syncDim.Render("No scan data found. Run 'cs scan' first."))
	case res.DryRun:
		fmt.Println(syncTitle.Render("DRY RUN — payload that would be sent:"))
		fmt.Println()
		fmt.Println(string(res.Payload))
	case res.SnapshotID != "":
		fmt.Printf("%s Synced to Horizon (snapshot: %s)\n",
			syncSuccess.Render("✓"),
			syncSuccess.Render(res.SnapshotID),
		)
		if res.ScanJobID != "" {
			fmt.Println(syncDim.Render("  Analysis queued: " + res.ScanJobID))
		}
		fmt.Println(syncDim.Render("  View at: " + res.DashboardURL))
	default:
		fmt.Printf("%s Synced to Horizon\n", syncSuccess.Render("✓"))
		if res.ScanJobID != "" {
			fmt.Println(syncDim.Render("  Analysis queued: " + res.ScanJobID))
		}
		fmt.Println(syncDim.Render("  View at: " + res.DashboardURL))
	}
	return nil
}
