// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/carbon"
	"github.com/charmbracelet/lipgloss"
)

// ── Mode 1 — Overview ─────────────────────────────────────────────────────────

func (d Dashboard) renderMode1(h int) string {
	nodes := d.visibleNodesList()

	if d.searchQuery != "" && len(d.visibleNodes) == 0 {
		return fitFrame("No matches. Esc clears filter.", d.w, h)
	}
	if len(nodes) == 0 && d.total == 0 {
		return d.renderZeroState(h)
	}
	if d.w < 90 {
		return d.renderTreeView(d.w, h)
	}

	var lines []string

	// Aggregate metrics
	totalCost := 0.0
	wasteCost := 0.0
	wasteNodes := 0
	totalCarbonKg := 0.0
	providers := make(map[string]int)

	for _, n := range nodes {
		totalCost += n.Cost
		if isNodeWaste(n) {
			wasteCost += n.Cost
			wasteNodes++
		}
		prov := n.Prov
		if prov == "" {
			prov = "UNKNOWN"
		}
		providers[prov]++

		// Estimate carbon via ISO/IEC 21031 engine
		_, annualKg := carbon.EstimateComputeCarbon(n.Region, 2, 4.0, 30.0)
		totalCarbonKg += annualKg
	}

	// Zero-state onboarding card
	if len(nodes) == 0 {
		return d.renderZeroState(h)
	}

	// 1. KPI Vitals Row — Apple Pro Quiet Hairlines
	kpiWidth := (d.w - 8) / 5
	if kpiWidth < 14 {
		kpiWidth = 14
	}

	cardStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(ColorDivider).
		Background(ColorSurface).
		Padding(0, 1).
		Width(kpiWidth)

	pctWaste := 0.0
	if totalCost > 0 {
		pctWaste = (wasteCost / totalCost) * 100
	}

	cardRes := cardStyle.Render(fmt.Sprintf("%s\n%s %s",
		StyleCaption.Render("RESOURCES"),
		StyleBoldWhite.Render(fmt.Sprintf("%d", len(nodes))),
		StyleCaption.Render("nodes")))

	cardSpend := cardStyle.Render(fmt.Sprintf("%s\n%s %s",
		StyleCaption.Render("MONTHLY SPEND"),
		StyleBoldWhite.Render(fmt.Sprintf("$%.0f", totalCost)),
		StyleSage.Render(" ▃▅▇█")))

	cardWaste := cardStyle.Render(fmt.Sprintf("%s\n%s %s",
		StyleCaption.Render("WASTE IDENTIFIED"),
		StyleTerracotta.Render(fmt.Sprintf("$%.0f", wasteCost)),
		StyleTerracotta.Render(fmt.Sprintf("(%.0f%%)", pctWaste))))

	cardCarbon := cardStyle.Render(fmt.Sprintf("%s\n%s %s",
		StyleCaption.Render("CARBON (SCI)"),
		StyleSage.Render(fmt.Sprintf("%.0f kg", totalCarbonKg)),
		StyleSlateBlue.Render("▇▆▅▃ ")))

	cardProv := cardStyle.Render(fmt.Sprintf("%s\n%s %s",
		StyleCaption.Render("PROVIDERS"),
		StyleBoldWhite.Render(fmt.Sprintf("%d active", len(providers))),
		StyleCaption.Render("100%")))

	kpiRow := lipgloss.JoinHorizontal(lipgloss.Top, cardRes, " ", cardSpend, " ", cardWaste, " ", cardCarbon, " ", cardProv)
	lines = append(lines, kpiRow, "")

	// 2. Main split: Left 55% Top Spenders & Waste Drivers | Right 45% Multi-Vector Health
	contentH := h - 6
	if contentH < 4 {
		contentH = 4
	}
	leftW := (d.w * 55) / 100
	rightW := d.w - leftW - 3

	leftPane := d.renderOverviewLeft(leftW, contentH, nodes, wasteNodes, wasteCost)
	rightPane := d.renderOverviewRight(rightW, contentH, providers, totalCarbonKg)

	split := lipgloss.JoinHorizontal(lipgloss.Top, leftPane, " │ ", rightPane)
	lines = append(lines, split)

	return fitFrame(strings.Join(lines, "\n"), d.w, h)
}

func (d Dashboard) renderZeroState(h int) string {
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(ColorDivider).
		Background(ColorSurface).
		Padding(1, 3).
		Width(min(76, d.w-4))

	content := []string{
		StyleTitle.Render("CloudSlash Horizon · Sovereign Infrastructure Intelligence"),
		StyleCaption.Render(rule(min(70, d.w-12))),
		"",
		StyleSubtitle.Render("No infrastructure nodes found in current workspace snapshot."),
		"",
		StyleSage.Render("Quick Start:"),
		"  cs init       Interactive infrastructure discovery (Docker, K8s, Cloud, etc)",
		"  cs scan       Analyze local Terraform, Kubernetes, or container configurations",
		"  cs watch      Start live continuous background state observer",
		"",
		StyleSubtitle.Render("Universal Coverage: Terraform · OpenTofu · AWS · GCP · Azure · K8s · Linode"),
		"",
		StyleCaption.Render("Press [7] to inspect installed plugins · Press [?] for keyboard shortcuts"),
	}

	rendered := box.Render(strings.Join(content, "\n"))
	return lipgloss.Place(d.w, h, lipgloss.Center, lipgloss.Center, rendered)
}

func (d Dashboard) renderOverviewLeft(w, h int, nodes []*NodeRow, wasteNodes int, wasteCost float64) string {
	var lines []string
	lines = append(lines, StyleBoldWhite.Render("INFRASTRUCTURE SPEND & ALLOCATION"))
	lines = append(lines, StyleCaption.Render(rule(w-2)))

	// Sort nodes by cost descending
	sorted := make([]*NodeRow, len(nodes))
	copy(sorted, nodes)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Cost > sorted[j].Cost
	})

	maxRows := h - 4
	if maxRows < 1 {
		maxRows = 1
	}

	header := StyleTableHeader.Render(fmt.Sprintf("%s %s %s %s",
		padCol("RESOURCE", 28),
		padCol("TYPE", 12),
		padCol("COST/MO", 12),
		"STATUS"))
	lines = append(lines, header)

	for i := 0; i < len(sorted) && i < maxRows; i++ {
		n := sorted[i]
		name := n.Name
		if name == "" {
			name = n.shortID()
		}
		status := StyleSage.Render("optimal")
		if isNodeWaste(n) {
			status = StyleTerracotta.Render("waste")
		} else if n.Verdict == "RISK" || n.Verdict == "FLAG" {
			status = StyleOchre.Render("review")
		}

		line := fmt.Sprintf("%s %s %s %s",
			padCol(truncStr(name, 26), 28),
			padCol(truncStr(n.Rtype, 10), 12),
			padCol(fmt.Sprintf("$%.2f", n.Cost), 12),
			status)
		lines = append(lines, line)
	}

	return fitFrame(strings.Join(lines, "\n"), w, h)
}

func (d Dashboard) renderOverviewRight(w, h int, providers map[string]int, totalCarbonKg float64) string {
	var lines []string
	lines = append(lines, StyleBoldWhite.Render("MULTI-VECTOR HEURISTIC ENGINE"))
	lines = append(lines, StyleCaption.Render(rule(w-2)))
	lines = append(lines, "")

	// Only render vectors backed by the current snapshot. Unsupported values
	// must remain explicit rather than looking like measured telemetry.
	lines = append(lines, StyleSage.Render("· FinOps & Workload Tetris"))
	lines = append(lines, StyleCaption.Render("  Spot risk and packing efficiency require provider metrics."))
	lines = append(lines, "")

	lines = append(lines, StyleSage.Render("· GreenOps (ISO/IEC 21031:2024)"))
	lines = append(lines, fmt.Sprintf("  Carbon Velocity : %s", StyleBoldWhite.Render(fmt.Sprintf("%.1f kgCO2e/yr", totalCarbonKg))))
	lines = append(lines, StyleCaption.Render("  Grid intensity: unavailable in this snapshot"))
	lines = append(lines, "")

	lines = append(lines, StyleSage.Render("· Network & Sovereignty"))
	lines = append(lines, StyleCaption.Render("  Egress analysis requires topology edges and provider pricing."))
	lines = append(lines, "")

	lines = append(lines, StyleCaption.Render("Discovered provider allocation:"))
	total := 0
	for _, count := range providers {
		total += count
	}
	if total == 0 {
		lines = append(lines, "  "+StyleCaption.Render("No provider resources in this snapshot."))
	} else {
		for provider, count := range providers {
			lines = append(lines, fmt.Sprintf("  %-12s %d resources (%.0f%%)", provider, count, float64(count)/float64(total)*100))
		}
	}

	return fitFrame(strings.Join(lines, "\n"), w, h)
}
