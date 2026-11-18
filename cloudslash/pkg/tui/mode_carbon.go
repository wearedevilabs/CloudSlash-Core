// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/carbon"
)

// ── Mode 4 — Carbon (SCI) ─────────────────────────────────────────────────────

func (d Dashboard) renderMode4(h int) string {
	nodes := d.visibleNodesList()
	var lines []string

	lines = append(lines, StyleBoldWhite.Render("GREEN COMPUTING · ISO/IEC 21031:2024 SOFTWARE CARBON INTENSITY"))
	lines = append(lines, StyleCaption.Render(rule(d.w-2)))

	totalCarbonKg := 0.0
	totalKWh := 0.0

	type carbonNode struct {
		node       *NodeRow
		monthlyKWh float64
		annualKg   float64
		gridFactor float64
		rating     string
	}

	var cNodes []carbonNode
	for _, n := range nodes {
		grid := carbon.GridCarbonIntensity(n.Region)
		kWh, kg := carbon.EstimateComputeCarbon(n.Region, 2, 4.0, 30.0)
		totalCarbonKg += kg
		totalKWh += kWh

		rating := "A"
		if grid > 400 {
			rating = "C"
		} else if grid > 250 {
			rating = "B"
		} else if grid < 100 {
			rating = "A+"
		}

		cNodes = append(cNodes, carbonNode{
			node:       n,
			monthlyKWh: kWh,
			annualKg:   kg,
			gridFactor: grid,
			rating:     rating,
		})
	}

	// Sort by emissions descending
	sort.Slice(cNodes, func(i, j int) bool {
		return cNodes[i].annualKg > cNodes[j].annualKg
	})

	banner := fmt.Sprintf("  Total Carbon: %s  ·  Monthly Energy: %s  ·  ISO/IEC 21031 Standard: %s",
		StyleSage.Render(fmt.Sprintf("%.1f kgCO2e/yr", totalCarbonKg)),
		StyleBoldWhite.Render(fmt.Sprintf("%.1f kWh/mo", totalKWh)),
		StyleCaption.Render("SCI = (E × I) + M / R"))
	lines = append(lines, banner, "")

	if len(cNodes) == 0 {
		lines = append(lines, StyleSubtitle.Render("  No infrastructure nodes to evaluate carbon intensity."))
		return fitFrame(strings.Join(lines, "\n"), d.w, h)
	}

	header := StyleTableHeader.Render(fmt.Sprintf("  %s %s %s %s %s %s",
		padCol("TIER", 8),
		padCol("RESOURCE", 30),
		padCol("REGION", 14),
		padCol("GRID INTENSITY", 22),
		padCol("MONTHLY POWER", 16),
		"ANNUAL EMISSIONS"))
	lines = append(lines, header, StyleCaption.Render(rule(d.w-2)))

	listH := h - len(lines) - 2
	if listH < 1 {
		listH = 1
	}

	for i := 0; i < len(cNodes) && i < listH; i++ {
		cn := cNodes[i]
		tierStyle := StyleSage
		if cn.rating == "C" {
			tierStyle = StyleTerracotta
		} else if cn.rating == "B" {
			tierStyle = StyleOchre
		}

		name := cn.node.Name
		if name == "" {
			name = cn.node.shortID()
		}

		gridBar := RenderProgressBar(cn.gridFactor/500.0, 6, tierStyle)
		gridStr := fmt.Sprintf("%.0f gCO2 %s", cn.gridFactor, gridBar)

		line := fmt.Sprintf("  %s %s %s %s %s %s",
			padCol(tierStyle.Render("["+cn.rating+"]"), 8),
			padCol(truncStr(name, 28), 30),
			padCol(truncStr(cn.node.Region, 12), 14),
			padCol(gridStr, 22),
			padCol(fmt.Sprintf("%.1f kWh", cn.monthlyKWh), 16),
			fmt.Sprintf("%.1f kgCO2e/yr", cn.annualKg))
		if i == d.cursor {
			line = StyleCursorRow.Width(max(1, d.w-2)).Render("> " + strings.TrimSpace(line))
		}
		lines = append(lines, line)
	}

	return fitFrame(strings.Join(lines, "\n"), d.w, h)
}
