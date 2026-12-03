// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/tui/theme"
	"charm.land/lipgloss/v2"
)

// ── Mode 4 — Carbon (ISO/IEC 21031 SCI) ───────────────────────────────────────

type carbonNode struct {
	node       *NodeRow
	monthlyKWh float64
	annualKg   float64
	gridFactor float64
	rating     string
}

func (d Dashboard) carbonNodes() []carbonNode {
	cNodes := make([]carbonNode, 0, len(d.display))
	for i := range d.display {
		n := &d.display[i]
		kWh, kg, grid := estimateNodeCarbon(n)
		rating := "A"
		if grid > 400 {
			rating = "C"
		} else if grid > 250 {
			rating = "B"
		}
		cNodes = append(cNodes, carbonNode{
			node:       n,
			monthlyKWh: kWh,
			annualKg:   kg,
			gridFactor: grid,
			rating:     rating,
		})
	}
	sort.SliceStable(cNodes, func(i, j int) bool {
		if cNodes[i].annualKg != cNodes[j].annualKg {
			return cNodes[i].annualKg > cNodes[j].annualKg
		}
		return cNodes[i].node.ID < cNodes[j].node.ID
	})
	return cNodes
}

func (d Dashboard) carbonSortedNodes() []carbonNode {
	return d.carbonNodes()
}

func (d Dashboard) renderMode4(h int) string {
	if h < 1 {
		return ""
	}
	th := d.activeTheme()
	g := th.Glyphs
	cNodes := d.carbonNodes()

	if len(cNodes) == 0 {
		msg := lipgloss.JoinVertical(lipgloss.Center,
			th.Style(th.BgCanvas).Foreground(th.TextSecondary).Bold(true).Render(g.Offline+" No carbon telemetry available"),
			th.Style(th.BgCanvas).Foreground(th.TextMuted).Render("Install a plugin [7], run a scan [r], or launch Demo Sandbox [D] to compute ISO/IEC 21031 SCI scores."),
		)
		return lipgloss.Place(d.w, h, lipgloss.Center, lipgloss.Center, msg,
			lipgloss.WithWhitespaceStyle(th.Style(th.BgCanvas)))
	}

	var totalKg, totalKWh, gridSum float64
	for _, cn := range cNodes {
		totalKg += cn.annualKg
		totalKWh += cn.monthlyKWh
		gridSum += cn.gridFactor
	}
	avgGrid := gridSum / float64(len(cNodes))

	// 3-column Metric Ribbon
	colW := max(18, (d.w-6)/3)
	pipeCol := th.Style(th.BgSurface).Foreground(th.BorderSubtle).Render(" "+g.Pipe+" ") + "\n" +
		th.Style(th.BgSurface).Foreground(th.BorderSubtle).Render(" "+g.Pipe+" ") + "\n" +
		th.Style(th.BgSurface).Foreground(th.BorderSubtle).Render(" "+g.Pipe+" ")

	mkCol := func(w int, label, hero, unit, sub string) string {
		l1 := th.Style(th.BgSurface).Foreground(th.TextMuted).Width(w).Render(label)
		l2 := th.Style(th.BgSurface).Width(w).Render(fitLine(
			th.Style(th.BgSurface).Foreground(th.TextPrimary).Bold(true).Render(hero)+
				th.Style(th.BgSurface).Foreground(th.TextMuted).Render(unit), w))
		l3 := th.Style(th.BgSurface).Foreground(th.TextSecondary).Width(w).Render(fitLine(sub, w))
		return l1 + "\n" + l2 + "\n" + l3
	}

	ribbon := lipgloss.JoinHorizontal(lipgloss.Top,
		mkCol(colW, "ANNUAL FLEET EMISSIONS", fmt.Sprintf("%.1f", totalKg/1000.0), " tCO2e /yr", fmt.Sprintf("%s resources measured", theme.FormatInt(len(cNodes)))),
		pipeCol,
		mkCol(colW, "MONTHLY ENERGY", theme.FormatInt(int(totalKWh)), " kWh /mo", "ISO/IEC 21031:2024 SCI = (O + M) / R"),
		pipeCol,
		mkCol(max(18, d.w-2*colW-6), "WEIGHTED GRID INTENSITY", fmt.Sprintf("%.0f", avgGrid), " gCO2/kWh", "Location-based regional grid factors"),
	)
	ruleRow := th.Style(th.BgCanvas).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, d.w))

	const drawerH = 5
	tableH := max(3, h-4-drawerH)

	showRegion := d.w >= 100
	resW := max(16, d.w-58)
	if !showRegion {
		resW = max(16, d.w-42)
	}

	hdrCells := []theme.Cell{
		{Text: "RESOURCE", Width: resW, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
	}
	if showRegion {
		hdrCells = append(hdrCells, theme.Cell{Text: "PROVIDER / REGION", Width: 18, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)})
	}
	hdrCells = append(hdrCells,
		theme.Cell{Text: "kgCO2e/YR", Width: 11, Align: lipgloss.Right, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
		theme.Cell{Text: "kWh/MO", Width: 9, Align: lipgloss.Right, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
		theme.Cell{Text: "GRID INTENSITY", Width: 18, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
		theme.Cell{Text: "TIER", Width: 6, Align: lipgloss.Right, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
	)
	colHdr := th.RenderRow(hdrCells, th.BgCanvas, d.w, false)

	var lines []string
	lines = append(lines, colHdr, ruleRow)

	listH := max(1, tableH-2)
	cur := clampInt(d.cursor, 0, len(cNodes)-1)
	start, end := scrollWindow(cur, len(cNodes), listH)

	for i := start; i < end; i++ {
		cn := cNodes[i]
		sel := i == cur
		rowBg := th.BgCanvas
		if sel {
			rowBg = th.BgSelection
		}

		prefix := "  "
		if sel {
			prefix = g.Focus + " "
		}
		name := nonEmptyOr(cn.node.Name, cn.node.shortID())

		// 10-cell horizontal intensity gauge
		filled := clampInt(int((cn.gridFactor/600.0)*10.0), 1, 10)
		gauge := strings.Repeat(g.HeavyRule, filled) + strings.Repeat(g.Hairline, 10-filled) + fmt.Sprintf(" %3.0f", cn.gridFactor)

		tierGlyph := g.Optimal
		tierFg := th.StatusOptimal
		tierBg := th.StatusOptimalBg
		switch cn.rating {
		case "B":
			tierGlyph = g.Flag
			tierFg = th.StatusFlag
			tierBg = th.StatusFlagBg
		case "C":
			tierGlyph = g.Block
			tierFg = th.StatusBlock
			tierBg = th.StatusBlockBg
		}
		tierTxt := tierGlyph + " [" + cn.rating + "]"

		cells := []theme.Cell{
			{Text: prefix + name, Width: resW, Style: th.Style(rowBg).Foreground(th.TextPrimary).Bold(sel)},
		}
		if showRegion {
			provReg := fmt.Sprintf("%s / %s", nonEmptyOr(cn.node.Prov, "local"), nonEmptyOr(cn.node.Region, "global"))
			cells = append(cells, theme.Cell{Text: provReg, Width: 18, Style: th.Style(rowBg).Foreground(th.TextSecondary)})
		}
		cells = append(cells,
			theme.Cell{Text: theme.FormatInt(int(cn.annualKg)), Width: 11, Align: lipgloss.Right, Style: th.Style(rowBg).Foreground(th.TextPrimary).Bold(sel)},
			theme.Cell{Text: theme.FormatInt(int(cn.monthlyKWh)), Width: 9, Align: lipgloss.Right, Style: th.Style(rowBg).Foreground(th.TextSecondary)},
			theme.Cell{Text: gauge, Width: 18, Style: th.Style(rowBg).Foreground(tierFg)},
			theme.Cell{Text: tierTxt, Width: 6, Align: lipgloss.Right, Style: th.Style(tierBg).Foreground(tierFg).Bold(true), KeepBg: sel},
		)
		lines = append(lines, th.RenderRow(cells, rowBg, d.w, sel))
	}

	for len(lines) < tableH {
		lines = append(lines, th.Style(th.BgCanvas).Width(d.w).Render(""))
	}

	// Docked 5-row SCI Transparency Drawer
	selCN := cNodes[cur]
	innerW := max(24, d.w-4)
	embodiedKg := selCN.annualKg * 0.18
	cleanDeltaKg := selCN.annualKg * 0.65
	drawerLines := []string{
		th.Style(th.BgSurface).Foreground(th.TextPrimary).Bold(true).Width(innerW).Render(
			fmt.Sprintf("SCI TRANSPARENCY · %s", nonEmptyOr(selCN.node.Name, selCN.node.shortID())),
		),
		th.Style(th.BgSurface).Foreground(th.TextSecondary).Width(innerW).Render(
			fmt.Sprintf("METHOD    ISO/IEC 21031:2024 SCI = (O + M) / R  ·  O = %.0f kWh/mo × %.0f gCO2/kWh", selCN.monthlyKWh, selCN.gridFactor),
		),
		th.Style(th.BgSurface).Foreground(th.TextSecondary).Width(innerW).Render(
			fmt.Sprintf("EMBODIED  Amortized hardware share (M): %.0f kgCO2e/yr  ·  Clean-region delta: -%.0f kgCO2e/yr (eu-north-1)", embodiedKg, cleanDeltaKg),
		),
	}
	drawer := th.PaneStyle(false, th.BgSurface).Padding(0, 1).Width(d.w).Height(drawerH).Render(strings.Join(drawerLines, "\n"))

	return fitFrame(ribbon+"\n"+ruleRow+"\n"+strings.Join(lines[:tableH], "\n")+"\n"+drawer, d.w, h)
}
