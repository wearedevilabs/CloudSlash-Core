// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// ── Mode 1 — Overview ─────────────────────────────────────────────────────────

func (d Dashboard) renderMode1(h int) string {
	nodes := d.visibleNodesList()

	if d.searchQuery != "" && len(d.visibleNodes) == 0 {
		var lines []string
		if d.searchActive {
			lines = append(lines, "  "+d.searchInput.View(), "")
		}
		lines = append(lines, "  No matches. Esc clears filter.")
		return fitFrame(strings.Join(lines, "\n"), d.w, h)
	}
	if len(nodes) == 0 && d.total == 0 {
		return d.renderZeroState(h)
	}
	if d.w < 90 {
		return d.renderTreeView(d.w, h)
	}

	var lines []string

	// Aggregate metrics from real snapshot data
	totalCost := 0.0
	wasteCost := 0.0
	wasteCount := 0
	totalCarbonKg := 0.0
	totalGrid := 0.0
	providers := make(map[string]int)
	providerCost := make(map[string]float64)

	for _, n := range nodes {
		totalCost += n.Cost
		if isNodeWaste(n) {
			wasteCost += n.Cost
			wasteCount++
		}
		prov := strings.ToUpper(n.Prov)
		if prov == "" {
			prov = "UNKNOWN"
		}
		providers[prov]++
		providerCost[prov] += n.Cost

		_, annualKg, grid := estimateNodeCarbon(n)
		totalCarbonKg += annualKg
		totalGrid += grid
	}

	if len(nodes) == 0 {
		return d.renderZeroState(h)
	}

	// 1. KPI Vitals Row — exact border-aware width so 5 cards never wrap or clip
	// Each card adds 2 cols for left/right border (5*2=10), 4 spaces between cards, 2 cols outer margin.
	kpiWidth := (d.w - 16) / 5
	if kpiWidth < 13 {
		kpiWidth = 13
	}

	cardStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(ColorDivider).
		Background(ColorSurface).
		Padding(0, 1).
		Width(kpiWidth)

	wasteCardStyle := cardStyle
	if wasteCost > 0 {
		wasteCardStyle = cardStyle.BorderForeground(ColorTerracotta)
	}

	pctWaste := 0.0
	if totalCost > 0 {
		pctWaste = (wasteCost / totalCost) * 100
	}
	avgGrid := 0.0
	if len(nodes) > 0 {
		avgGrid = totalGrid / float64(len(nodes))
	}

	cardRes := cardStyle.Render(fmt.Sprintf("%s\n%s %s",
		StyleCaption.Render("RESOURCES"),
		StyleBoldWhite.Render(fmt.Sprintf("%d", len(nodes))),
		StyleCaption.Render("visible")))

	cardSpend := cardStyle.Render(fmt.Sprintf("%s\n%s %s",
		StyleCaption.Render("MONTHLY SPEND"),
		StyleBoldWhite.Render(fmt.Sprintf("$%.0f", totalCost)),
		StyleCaption.Render("/mo")))

	cardWaste := wasteCardStyle.Render(fmt.Sprintf("%s\n%s %s",
		StyleCaption.Render("WASTE IDENTIFIED"),
		StyleTerracotta.Render(fmt.Sprintf("$%.0f", wasteCost)),
		StyleOchre.Render(fmt.Sprintf("(%.0f%%)", pctWaste))))

	cardCarbon := cardStyle.Render(fmt.Sprintf("%s\n%s %s",
		StyleCaption.Render("CARBON (SCI)"),
		StyleSage.Render(fmt.Sprintf("%.0f kg", totalCarbonKg)),
		StyleCaption.Render("/yr")))

	cardProv := cardStyle.Render(fmt.Sprintf("%s\n%s %s",
		StyleCaption.Render("FINDINGS"),
		StyleBoldWhite.Render(fmt.Sprintf("%d", wasteCount)),
		StyleCaption.Render(fmt.Sprintf("· %d src", len(providers)))))

	kpiRow := " " + lipgloss.JoinHorizontal(lipgloss.Top, cardRes, " ", cardSpend, " ", cardWaste, " ", cardCarbon, " ", cardProv)
	lines = append(lines, kpiRow, "")

	// 2. Main split: Left 58% Interactive Resource Tree | Right 42% Snapshot Intelligence
	contentH := h - 6
	if contentH < 4 {
		contentH = 4
	}
	leftW := (d.w * 58) / 100
	rightW := max(20, d.w-leftW-3)

	leftPane := d.renderOverviewLeft(leftW, contentH)
	rightPane := d.renderOverviewRight(rightW, contentH, providers, providerCost, totalCarbonKg, avgGrid)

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
		Width(min(76, max(20, d.w-4)))

	content := []string{
		StyleTitle.Render("CloudSlash Horizon · Sovereign Infrastructure Intelligence"),
		StyleCaption.Render(rule(min(70, max(10, d.w-12)))),
		"",
		StyleSubtitle.Render("No infrastructure nodes found in current workspace snapshot."),
		"",
		StyleSage.Render("Quick Start:"),
		"  [D]           Load synthetic demo environment right here",
		"  [r]           Rescan configured plugins and local sources",
		"  cs init       Interactive plugin & source setup",
		"",
		StyleSubtitle.Render("All sources, analyzers, and actions are supplied by installed plugins."),
		"",
		StyleCaption.Render("Press [7] to manage plugins · Press [?] for keyboard shortcuts"),
	}
	if d.scanErr != "" {
		content = append(content, "", StyleOchre.Render("Last scan note: "+truncStr(d.scanErr, 64)))
	}

	rendered := box.Render(strings.Join(content, "\n"))
	return fitFrame(lipgloss.Place(d.w, h, lipgloss.Center, lipgloss.Center, rendered), d.w, h)
}

// renderOverviewLeft renders the interactive, scrollable resource tree synced with d.treeCursor.
func (d Dashboard) renderOverviewLeft(w, h int) string {
	var lines []string
	sortTag := StyleCaption.Render(fmt.Sprintf("sort:%s", d.SortMode))
	title := StyleBoldWhite.Render("INFRASTRUCTURE TREE") + "  " + sortTag
	lines = append(lines, title)
	lines = append(lines, StyleCaption.Render(rule(w-2)))

	if d.searchActive {
		lines = append(lines, "  "+d.searchInput.View())
	} else if d.searchQuery != "" {
		lines = append(lines, StyleCaption.Render(fmt.Sprintf("  Filter: %q (Esc clears)", d.searchQuery)))
	}

	nameW := max(16, w-26)
	header := StyleTableHeader.Render(fmt.Sprintf("  %s %s %s",
		padCol("RESOURCE / GROUP", nameW),
		padCol("COST/MO", 10),
		"STATUS"))
	lines = append(lines, header)

	listH := max(1, h-len(lines))
	start, end := scrollWindow(d.treeCursor, len(d.visibleNodes), listH)

	for i := start; i < end; i++ {
		node := d.visibleNodes[i]
		isCursor := i == d.treeCursor
		cursor := "  "
		if isCursor {
			cursor = StyleSage.Render("> ")
		}

		var row string
		if node.Resource != nil {
			n := node.Resource
			name := n.Name
			if name == "" {
				name = n.shortID()
			}
			indent := "    "
			label := truncStr(indent+name, nameW)
			costStr := formatCost(n.Cost, 10)
			status := n.verdictStr()
			row = fmt.Sprintf("%s%s %s %s", cursor, padCol(label, nameW), costStr, status)
		} else {
			count := d.countDescendants(node)
			ind := "[+] "
			if node.Expanded || d.searchQuery != "" {
				ind = "[-] "
			}
			prefix := ind
			if node.Level == 1 {
				prefix = "  " + ind
			}
			style := StyleOchre
			if node.Level == 1 {
				style = StyleSage
			}
			label := fmt.Sprintf("%s%s (%d)", prefix, node.Label, count)
			row = cursor + style.Render(truncStr(label, max(10, w-4)))
		}

		if isCursor {
			row = StyleCursorRow.Width(max(1, w-1)).Render(row)
		}
		lines = append(lines, row)
	}

	return fitFrame(strings.Join(lines, "\n"), w, h)
}

func (d Dashboard) renderOverviewRight(w, h int, providers map[string]int, providerCost map[string]float64, totalCarbonKg, avgGrid float64) string {
	var lines []string
	lines = append(lines, StyleBoldWhite.Render("SNAPSHOT INTELLIGENCE"))
	lines = append(lines, StyleCaption.Render(rule(w-2)))

	// Provider breakdown (deterministic order by count desc, then name)
	type provRow struct {
		name  string
		count int
		cost  float64
	}
	var pRows []provRow
	totalCount := 0
	for p, c := range providers {
		pRows = append(pRows, provRow{name: p, count: c, cost: providerCost[p]})
		totalCount += c
	}
	sort.Slice(pRows, func(i, j int) bool {
		if pRows[i].cost != pRows[j].cost {
			return pRows[i].cost > pRows[j].cost
		}
		if pRows[i].count != pRows[j].count {
			return pRows[i].count > pRows[j].count
		}
		return pRows[i].name < pRows[j].name
	})

	lines = append(lines, StyleSage.Render("· Provider Allocation"))
	if totalCount == 0 {
		lines = append(lines, "  "+StyleCaption.Render("No provider resources in snapshot."))
	} else {
		barW := min(12, max(6, w-34))
		for i, p := range pRows {
			if i >= 4 {
				lines = append(lines, StyleCaption.Render(fmt.Sprintf("  +%d more providers", len(pRows)-4)))
				break
			}
			ratio := float64(p.count) / float64(totalCount)
			bar := RenderProgressBar(ratio, barW, StyleSage)
			lines = append(lines, fmt.Sprintf("  %-8s %s %3d · $%.0f/mo",
				truncStr(p.name, 8), bar, p.count, p.cost))
		}
	}

	// Top Waste Drivers
	lines = append(lines, "", StyleTerracotta.Render("· Top Waste Drivers"))
	waste := d.wasteNodes()
	if len(waste) == 0 {
		lines = append(lines, "  "+StyleSage.Render("Zero waste findings in current snapshot."))
	} else {
		for i := 0; i < len(waste) && i < 4; i++ {
			n := waste[i]
			name := n.Name
			if name == "" {
				name = n.shortID()
			}
			lines = append(lines, fmt.Sprintf("  %s %s",
				padCol(truncStr(name, max(12, w-16)), max(12, w-16)),
				StyleTerracotta.Render(fmt.Sprintf("$%.0f/mo", n.Cost))))
		}
	}

	// GreenOps & Topology summary
	lines = append(lines, "", StyleSage.Render("· GreenOps & Topology"))
	lines = append(lines, fmt.Sprintf("  SCI Emissions : %s (avg %.0f gCO2/kWh)",
		StyleBoldWhite.Render(fmt.Sprintf("%.1f kg/yr", totalCarbonKg)), avgGrid))
	planActions := 0
	if d.localPlan != nil {
		planActions = len(d.localPlan.Actions)
	}
	lines = append(lines, fmt.Sprintf("  Links / Plan  : %d links · %d staged actions",
		len(d.conns), planActions))
	lines = append(lines, fmt.Sprintf("  Audit Ledger  : %d local events", len(d.sauLog)))

	return fitFrame(strings.Join(lines, "\n"), w, h)
}
