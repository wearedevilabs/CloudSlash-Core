// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/acquisition"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/allocation"
	"github.com/DrSkyle/cloudslash/v2/pkg/snap"
	"github.com/spf13/cobra"
)

var (
	auditTarget       string
	auditOutput       string
	auditPeriodMonths int
)

// AuditCmd runs an M&A due-diligence cloud infrastructure scan.
// Produces a structured JSON report suitable for a deal dataroom.
var AuditCmd = &cobra.Command{
	Use:   "audit",
	Short: "M&A due-diligence cloud infrastructure audit",
	Long: `Produces a structured due-diligence report on the current cloud estate.

Designed for Mergers & Acquisitions scenarios — gives the acquiring company's
CFO, CTO, and FinOps team a rapid, structured view of the target's infrastructure:

  · Total cloud spend & annualised waste opportunity
  · Attribution coverage (how many resources have a known owner)
  · Top-20 priority remediation actions ranked by annual savings
  · Plain-English executive summary for the deal memo

Examples:
  cloudslash audit --target "Acme Corp"
  cloudslash audit --target "Acme Corp" --period-months 6 --output acme-audit.json`,
	RunE: runAudit,
}

func init() {
	AuditCmd.Flags().StringVar(&auditTarget, "target", "", "Name of the company/entity being audited (required)")
	AuditCmd.Flags().StringVar(&auditOutput, "output", "", "Write JSON report to file (default: stdout)")
	AuditCmd.Flags().IntVar(&auditPeriodMonths, "period-months", 3, "Months of billing history analysed")
	_ = AuditCmd.MarkFlagRequired("target")
}

func runAudit(cmd *cobra.Command, args []string) error {
	home, _ := os.UserHomeDir()
	csDir := filepath.Join(home, ".cloudslash")

	g, _, err := snap.Load(csDir)
	if err != nil || g == nil {
		return fmt.Errorf("no scan data — run 'cloudslash scan' first")
	}

	orgMap, _ := allocation.LoadOrgMap(filepath.Join(csDir, "org-map.yaml"))

	// Fingerprint from keypair as the "audited by" identifier.
	auditedBy := "cloudslash-local"
	if data, readErr := os.ReadFile(filepath.Join(csDir, "keys", "signing.pub")); readErr == nil && len(data) > 10 {
		auditedBy = fmt.Sprintf("cloudslash:%x", data[:8])
	}

	report := acquisition.BuildAuditReport(g, orgMap, auditTarget, auditedBy, auditPeriodMonths)

	// Always print the executive summary to stdout.
	fmt.Println()
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println(report.ExecutiveSummary())
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println()
	fmt.Printf("  Audited at:       %s\n", report.AuditedAt.Format(time.RFC3339))
	fmt.Printf("  Total resources:  %d\n", report.TotalResources)
	fmt.Printf("  Waste resources:  %d\n", report.WasteResources)
	fmt.Printf("  Unattributed:     %d (%.1f%%)\n", report.UnattributedResources, report.AttributionCoverage.UnattributedPct)
	fmt.Printf("  Immediate saves:  $%.0f/yr (low blast-radius)\n", report.ImmediateSavingsUSD*12)
	fmt.Printf("  Priority actions: %d\n", len(report.PriorityActions))
	fmt.Println()

	if auditOutput != "" {
		return writeJSON(auditOutput, report)
	}

	// Print top 5 priority actions to terminal if no output file.
	if len(report.PriorityActions) > 0 {
		fmt.Println("  Top priority actions:")
		limit := 5
		if len(report.PriorityActions) < limit {
			limit = len(report.PriorityActions)
		}
		for _, a := range report.PriorityActions[:limit] {
			fmt.Printf("    #%d  $%.0f/yr  [%s]  %s  — %s\n",
				a.Rank, a.AnnualSavingsUSD, a.Risk, a.CRN, a.Reason)
		}
		if len(report.PriorityActions) > 5 {
			fmt.Printf("    ... and %d more (use --output to get the full JSON report)\n", len(report.PriorityActions)-5)
		}
	}
	return nil
}
