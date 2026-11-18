// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/allocation"
	"github.com/DrSkyle/cloudslash/v2/pkg/snap"
	"github.com/spf13/cobra"
)

var (
	chargebackPeriod string
	chargebackOutput string
)

// ChargebackCmd generates a Finance-ready XLSX chargeback report from the last scan.
// Finance teams can open it directly in Excel/Sheets — no cloud access required.
var ChargebackCmd = &cobra.Command{
	Use:   "chargeback",
	Short: "Generate a Finance-ready XLSX chargeback report",
	Long: `Builds a three-sheet Excel workbook from your last scan:

  Executive Summary  — one row per team: total spend, waste, waste%, attribution coverage
  Resource Detail    — one row per resource with owner, cost, waste flag
  Unattributed       — resources with no owner for Finance follow-up

Requires an org-map.yaml at ~/.cloudslash/org-map.yaml for team attribution.
Without it, all resources land in the Unattributed sheet.

Examples:
  cloudslash chargeback                            # writes chargeback-YYYY-MM.xlsx
  cloudslash chargeback --period 2026-05           # specific billing period
  cloudslash chargeback --output ~/reports/q2.xlsx # custom output path`,
	RunE: runChargeback,
}

func init() {
	ChargebackCmd.Flags().StringVar(&chargebackPeriod, "period", "", "Billing period (YYYY-MM). Defaults to current month.")
	ChargebackCmd.Flags().StringVar(&chargebackOutput, "output", "", "Output file path. Defaults to chargeback-YYYY-MM.xlsx in current dir.")
}

func runChargeback(cmd *cobra.Command, args []string) error {
	period := chargebackPeriod
	if period == "" {
		period = time.Now().Format("2006-01")
	}

	outPath := chargebackOutput
	if outPath == "" {
		outPath = fmt.Sprintf("chargeback-%s.xlsx", period)
	}

	// Load the last scan snapshot to get the graph data.
	home, _ := os.UserHomeDir()
	csDir := filepath.Join(home, ".cloudslash")
	g, _, err := snap.Load(csDir)
	if err != nil || g == nil {
		return fmt.Errorf("no scan data found — run 'cloudslash scan' first")
	}

	// Load org-map for team attribution (optional — graceful if absent).
	orgMapPath := filepath.Join(csDir, "org-map.yaml")
	orgMap, _ := allocation.LoadOrgMap(orgMapPath) // nil org-map = all unattributed, that's fine

	report := allocation.BuildChargebackReport(g, orgMap, period)

	xlsxBytes, err := report.ToXLSX()
	if err != nil {
		return fmt.Errorf("failed to build XLSX: %w", err)
	}
	if err := os.WriteFile(outPath, xlsxBytes, 0o644); err != nil {
		return fmt.Errorf("failed to write %s: %w", outPath, err)
	}

	fmt.Printf("✓ Chargeback report written to %s\n", outPath)
	fmt.Printf("  Period:       %s\n", period)
	fmt.Printf("  Total spend:  $%.0f/mo\n", report.TotalSpend)
	fmt.Printf("  Waste:        $%.0f/mo\n", report.TotalWaste)
	fmt.Printf("  Org units:    %d\n", len(report.OrgUnits))
	if len(report.Unattributed.Resources) > 0 {
		fmt.Printf("  Unattributed: %d resources (add org-map.yaml to reduce this)\n",
			len(report.Unattributed.Resources))
	}
	return nil

}
