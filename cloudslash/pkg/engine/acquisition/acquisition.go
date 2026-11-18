// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package acquisition produces an M&A due-diligence report over a cloud
// estate: total spend, waste opportunity, attribution coverage, and a ranked
// list of priority remediation actions for the deal dataroom.
package acquisition

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/allocation"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// PriorityAction is a single ranked remediation recommendation.
type PriorityAction struct {
	Rank              int     `json:"rank"`
	CRN               string  `json:"crn"`
	Reason            string  `json:"reason"`
	Risk              string  `json:"risk"`
	MonthlySavingsUSD float64 `json:"monthly_savings_usd"`
	AnnualSavingsUSD  float64 `json:"annual_savings_usd"`
}

// Coverage summarises how much of the estate has a known owner.
type Coverage struct {
	AttributedPct   float64 `json:"attributed_pct"`
	UnattributedPct float64 `json:"unattributed_pct"`
}

// AuditReport is the structured due-diligence output.
type AuditReport struct {
	Target                string           `json:"target"`
	AuditedBy             string           `json:"audited_by"`
	AuditedAt             time.Time        `json:"audited_at"`
	PeriodMonths          int              `json:"period_months"`
	TotalResources        int              `json:"total_resources"`
	WasteResources        int              `json:"waste_resources"`
	UnattributedResources int              `json:"unattributed_resources"`
	TotalMonthlySpendUSD  float64          `json:"total_monthly_spend_usd"`
	ImmediateSavingsUSD   float64          `json:"immediate_savings_usd"`
	AttributionCoverage   Coverage         `json:"attribution_coverage"`
	PriorityActions       []PriorityAction `json:"priority_actions"`
}

// BuildAuditReport scans the graph and builds an acquisition due-diligence
// report. orgMap is optional; without it every resource is unattributed.
func BuildAuditReport(g *graph.Graph, orgMap allocation.OrgMap, target, auditedBy string, periodMonths int) *AuditReport {
	report := &AuditReport{
		Target:       target,
		AuditedBy:    auditedBy,
		AuditedAt:    time.Now().UTC(),
		PeriodMonths: periodMonths,
	}

	cb := allocation.BuildChargebackReport(g, orgMap, "")

	var waste []graph.Node
	for n := range g.GetNodes() {
		report.TotalResources++
		report.TotalMonthlySpendUSD += n.Cost
		if n.IsWaste && !n.Ignored {
			report.WasteResources++
			report.ImmediateSavingsUSD += n.Cost
			waste = append(waste, *n)
		}
	}

	report.UnattributedResources = len(cb.Unattributed.Resources)
	if report.TotalResources > 0 {
		report.AttributionCoverage.UnattributedPct = float64(report.UnattributedResources) / float64(report.TotalResources) * 100
		report.AttributionCoverage.AttributedPct = 100 - report.AttributionCoverage.UnattributedPct
	}

	sort.SliceStable(waste, func(i, j int) bool { return waste[i].Cost > waste[j].Cost })
	const topN = 20
	if len(waste) > topN {
		waste = waste[:topN]
	}
	for i, n := range waste {
		report.PriorityActions = append(report.PriorityActions, PriorityAction{
			Rank:              i + 1,
			CRN:               n.IDStr(),
			Reason:            n.WasteReason,
			Risk:              riskForType(n.TypeStr()),
			MonthlySavingsUSD: n.Cost,
			AnnualSavingsUSD:  n.Cost * 12,
		})
	}
	return report
}

// ExecutiveSummary returns a plain-English paragraph for the deal memo.
func (r *AuditReport) ExecutiveSummary() string {
	return fmt.Sprintf(
		"Acquisition audit of %s. The estate contains %d cloud resources costing $%.0f/month, "+
			"of which %d (%.0f%%) are unattributed and %d are waste. Immediate decommissioning "+
			"opportunity is $%.0f/year across %d priority actions.",
		r.Target, r.TotalResources, r.TotalMonthlySpendUSD,
		r.UnattributedResources, r.AttributionCoverage.UnattributedPct, r.WasteResources,
		r.ImmediateSavingsUSD*12, len(r.PriorityActions),
	)
}

// riskForType assigns a conservative risk label based on the resource kind.
func riskForType(resourceType string) string {
	t := strings.ToLower(resourceType)
	switch {
	case strings.Contains(t, "database"), strings.Contains(t, "db"), strings.Contains(t, "rds"):
		return "high"
	case strings.Contains(t, "instance"), strings.Contains(t, "vm"), strings.Contains(t, "cluster"):
		return "medium"
	default:
		return "low"
	}
}
