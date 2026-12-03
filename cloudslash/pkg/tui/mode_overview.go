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

func (d Dashboard) renderMode1(h int) string {
	if h < 1 {
		return ""
	}
	if len(d.display) == 0 {
		return d.renderZeroState(h)
	}

	th := d.activeTheme()
	g := th.Glyphs

	// Aggregate telemetry
	providers := make(map[string]int)
	providerCost := make(map[string]float64)
	var totalCarbonKg, gridSum float64
	var wasteCount int
	for i := range d.display {
		n := &d.display[i]
		p := n.Prov
		if p == "" {
			p = "local"
		}
		providers[p]++
		providerCost[p] += n.Cost
		_, kg, grid := estimateNodeCarbon(n)
		totalCarbonKg += kg
		gridSum += grid
		if n.Verdict != "" && n.Verdict != "--" && n.Verdict != "OPT" && n.Verdict != "OPTIMAL" {
			wasteCount++
		}
	}
	avgGrid := 284.0
	if len(d.display) > 0 {
		avgGrid = gridSum / float64(len(d.display))
	}

	ribbon := d.renderOverviewMetricRibbon(len(providers), wasteCount, totalCarbonKg, avgGrid)
	ribbonH := lipgloss.Height(ribbon)
	sep := th.Style(th.BgCanvas).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, d.w))

	bodyH := max(4, h-ribbonH-1)
	if d.w < 80 {
		if d.inspectorFocus {
			rail := d.renderOverviewRight(d.w, bodyH, providers, providerCost, totalCarbonKg, avgGrid)
			return fitFrame(ribbon+"\n"+sep+"\n"+rail, d.w, h)
		}
		left := d.renderOverviewLeft(d.w, bodyH)
		return fitFrame(ribbon+"\n"+sep+"\n"+left, d.w, h)
	}

	leftW := d.overviewLeftWidth()
	rightW := max(24, d.w-leftW-2)
	left := d.renderOverviewLeft(leftW, bodyH)
	right := d.renderOverviewRight(rightW, bodyH, providers, providerCost, totalCarbonKg, avgGrid)
	gutter := th.Style(th.BgCanvas).Width(2).Height(bodyH).Render("")
	split := lipgloss.JoinHorizontal(lipgloss.Top, left, gutter, right)

	return fitFrame(ribbon+"\n"+sep+"\n"+split, d.w, h)
}

func (d Dashboard) renderOverviewMetricRibbon(sourceCount, wasteCount int, totalCarbonKg, avgGrid float64) string {
	th := d.activeTheme()
	g := th.Glyphs

	wastePct := 0.0
	if d.totalSpend > 0 {
		wastePct = (d.savings / d.totalSpend) * 100
	}
	sciTier := "Tier A"
	if avgGrid > 400 {
		sciTier = "Tier C"
	} else if avgGrid > 250 {
		sciTier = "Tier B"
	}

	cols := []struct {
		label string
		hero  string
		unit  string
		sub   string
		subFg any
	}{
		{
			label: "RESOURCES",
			hero:  theme.FormatInt(d.total),
			unit:  " nodes",
			sub:   fmt.Sprintf("%d sources %s BadgerDB", sourceCount, g.Optimal),
		},
		{
			label: "MONTHLY SPEND",
			hero:  theme.FormatCurrency(d.totalSpend),
			unit:  " /mo",
			sub:   fmt.Sprintf("%s /yr run-rate", theme.FormatCurrency(d.totalSpend*12)),
		},
		{
			label: "IDENTIFIED WASTE",
			hero:  theme.FormatCurrency(d.savings),
			unit:  fmt.Sprintf(" /mo (%.1f%%)", wastePct),
			sub:   fmt.Sprintf("%s %d findings · [3 Waste %s]", g.Flag, wasteCount, g.ArrowRight),
		},
		{
			label: "ANNUAL CARBON (SCI)",
			hero:  fmt.Sprintf("%.1f", totalCarbonKg/1000.0),
			unit:  " tCO2e /yr",
			sub:   fmt.Sprintf("%.0f gCO2/kWh avg · %s", avgGrid, sciTier),
		},
	}

	renderCol := func(idx int, w int) string {
		c := cols[idx]
		l1 := th.Style(th.BgSurface).Foreground(th.TextMuted).Width(w).Render(c.label)
		heroPart := th.Style(th.BgSurface).Foreground(th.TextPrimary).Bold(true).Render(c.hero)
		if idx == 2 && d.savings > 0 {
			heroPart = th.Style(th.BgSurface).Foreground(th.StatusFlag).Bold(true).Render(c.hero)
		}
		unitPart := th.Style(th.BgSurface).Foreground(th.TextMuted).Render(c.unit)
		l2 := th.Style(th.BgSurface).Width(w).Render(fitLine(heroPart+unitPart, w))
		subFg := th.TextSecondary
		if idx == 2 && wasteCount > 0 {
			subFg = th.StatusFlag
		}
		l3 := th.Style(th.BgSurface).Foreground(subFg).Width(w).Render(fitLine(c.sub, w))
		return l1 + "\n" + l2 + "\n" + l3
	}

	if d.w < 100 {
		halfW := max(16, (d.w-3)/2)
		pipe := th.Style(th.BgSurface).Foreground(th.BorderSubtle).Render(" " + g.Pipe + " ")
		topPair := lipgloss.JoinHorizontal(lipgloss.Top, renderCol(0, halfW), pipe+"\n"+pipe+"\n"+pipe, renderCol(1, d.w-halfW-3))
		botPair := lipgloss.JoinHorizontal(lipgloss.Top, renderCol(2, halfW), pipe+"\n"+pipe+"\n"+pipe, renderCol(3, d.w-halfW-3))
		return topPair + "\n" + botPair
	}

	colW := max(18, (d.w-9)/4)
	pipeCol := th.Style(th.BgSurface).Foreground(th.BorderSubtle).Render(" "+g.Pipe+" ") + "\n" +
		th.Style(th.BgSurface).Foreground(th.BorderSubtle).Render(" "+g.Pipe+" ") + "\n" +
		th.Style(th.BgSurface).Foreground(th.BorderSubtle).Render(" "+g.Pipe+" ")
	lastW := max(18, d.w-3*colW-9)
	return lipgloss.JoinHorizontal(lipgloss.Top,
		renderCol(0, colW), pipeCol,
		renderCol(1, colW), pipeCol,
		renderCol(2, colW), pipeCol,
		renderCol(3, lastW),
	)
}

func (d Dashboard) renderZeroState(h int) string {
	th := d.activeTheme()
	g := th.Glyphs

	switch {
	case d.scanning:
		headline := th.Style(th.BgCanvas).Foreground(th.StatusInfo).Bold(true).Render(d.spinner.View() + " Scanning cloud infrastructure...")
		guidance := th.Style(th.BgCanvas).Foreground(th.TextSecondary).Render("Discovering configured cloud, cluster, and plugin nodes into BadgerDB.")
		card := lipgloss.JoinVertical(lipgloss.Center, headline, guidance)
		return lipgloss.Place(d.w, h, lipgloss.Center, lipgloss.Center, card,
			lipgloss.WithWhitespaceStyle(th.Style(th.BgCanvas)))

	case isNoPluginsErr(d.scanErr):
		return d.renderNoPluginsCard(h)

	case d.scanErr != "":
		headline := th.Style(th.BgCanvas).Foreground(th.StatusBlock).Bold(true).Render(g.Block + " Scan failed: " + theme.Sanitize(d.scanErr))
		guidance := th.Style(th.BgCanvas).Foreground(th.TextSecondary).Render("Press [r] to retry, [D] for Demo Sandbox, or [7] to inspect plugins.")
		card := lipgloss.JoinVertical(lipgloss.Center, headline, guidance)
		return lipgloss.Place(d.w, h, lipgloss.Center, lipgloss.Center, card,
			lipgloss.WithWhitespaceStyle(th.Style(th.BgCanvas)))

	default:
		headline := th.Style(th.BgCanvas).Foreground(th.TextSecondary).Bold(true).Render(g.Offline + " No infrastructure snapshot loaded")
		guidance := th.Style(th.BgCanvas).Foreground(th.TextMuted).Render("Press [7] to install plugins, [D] for Demo Sandbox, or [r] to run a read-only scan.")
		card := lipgloss.JoinVertical(lipgloss.Center, headline, guidance)
		return lipgloss.Place(d.w, h, lipgloss.Center, lipgloss.Center, card,
			lipgloss.WithWhitespaceStyle(th.Style(th.BgCanvas)))
	}
}

func (d Dashboard) renderNoPluginsCard(h int) string {
	th := d.activeTheme()
	g := th.Glyphs

	keyStyle := th.Style(th.BgSurface).Foreground(th.AccentPrimary).Bold(true)
	descStyle := th.Style(th.BgSurface).Foreground(th.TextPrimary)
	mutedStyle := th.Style(th.BgSurface).Foreground(th.TextMuted)
	subStyle := th.Style(th.BgSurface).Foreground(th.TextSecondary)

	var lines []string
	if d.pluginLoaded && len(d.pluginRows) > 0 {
		lines = append(lines,
			th.Style(th.BgSurface).Foreground(th.StatusInfo).Bold(true).Render(g.Offline+" ALL INSTALLED PLUGINS ARE PAUSED"),
			subStyle.Render(fmt.Sprintf("You have %d plugin(s) in ~/.cloudslash/plugins, all currently inactive.", len(d.pluginRows))),
			"",
			keyStyle.Render("[7]")+"  "+descStyle.Render("Open Plugins — press Space or Enter to activate a plugin"),
			keyStyle.Render("[D]")+"  "+descStyle.Render("Explore the 10,730-node synthetic Demo Sandbox (offline)"),
			keyStyle.Render("[r]")+"  "+descStyle.Render("Rescan infrastructure once a plugin is active"),
		)
	} else {
		lines = append(lines,
			th.Style(th.BgSurface).Foreground(th.AccentPrimary).Bold(true).Render(g.Focus+" CLOUDSLASH HORIZON")+mutedStyle.Render("  ·  SDK-FREE CORE"),
			subStyle.Render("No provider plugins installed yet. Install a plugin to scan real clouds, or try the sandbox:"),
			"",
			keyStyle.Render("[7]")+"  "+descStyle.Render("Browse & install plugins from Live Registry (AWS, GCP, Azure, GitHub, K8s...)"),
			keyStyle.Render("[D]")+"  "+descStyle.Render("Launch the 10,730-node Demo Sandbox (offline, zero credentials needed)"),
			keyStyle.Render("[r]")+"  "+descStyle.Render("Run a read-only scan after installing a plugin"),
			"",
			mutedStyle.Render("CLI quickstart:  cs plugin install aws  ·  cs plugin create <name>  ·  cs tui --demo"),
		)
	}

	if h < 12 || d.w < 54 {
		compact := lipgloss.JoinVertical(lipgloss.Center,
			th.Style(th.BgCanvas).Foreground(th.AccentPrimary).Bold(true).Render(g.Focus+" No active provider plugins"),
			th.Style(th.BgCanvas).Foreground(th.TextSecondary).Render("Press [7] to install plugins, [D] for Demo Sandbox, or [r] to rescan."),
		)
		return lipgloss.Place(d.w, h, lipgloss.Center, lipgloss.Center, compact,
			lipgloss.WithWhitespaceStyle(th.Style(th.BgCanvas)))
	}

	cardW := min(84, max(50, d.w-6))
	innerW := cardW - 6
	for i := range lines {
		if lines[i] != "" {
			lines[i] = fitLine(lines[i], innerW)
		}
	}
	card := th.Style(th.BgSurface).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(th.BorderSubtle).
		BorderBackground(th.BgCanvas).
		Padding(1, 2).
		Width(cardW).
		Render(strings.Join(lines, "\n"))

	return lipgloss.Place(d.w, h, lipgloss.Center, lipgloss.Center, card,
		lipgloss.WithWhitespaceStyle(th.Style(th.BgCanvas)))
}

func (d Dashboard) renderOverviewLeft(w, h int) string {
	th := d.activeTheme()
	g := th.Glyphs
	focused := !d.inspectorFocus
	innerW := max(20, w-2)
	innerH := max(3, h-2)

	title := "INFRASTRUCTURE TREE"
	if focused {
		title = g.Focus + " INFRASTRUCTURE TREE  [FOCUSED]"
	}
	hint := "Tab " + g.ArrowRight + " Summary"

	var lines []string
	// Pane header line inside border
	tStyle := th.Style(th.BgCanvas).Foreground(th.TextSecondary).Bold(true)
	if focused {
		tStyle = th.Style(th.BgCanvas).Foreground(th.AccentPrimary).Bold(true)
	}
	hdrLeft := tStyle.Render(title)
	hdrRight := th.Style(th.BgCanvas).Foreground(th.TextMuted).Render(hint)
	hdrGap := max(1, innerW-lipglossWidth(hdrLeft)-lipglossWidth(hdrRight))
	lines = append(lines, hdrLeft+th.Style(th.BgCanvas).Render(strings.Repeat(" ", hdrGap))+hdrRight)

	if d.searchActive || d.searchQuery != "" {
		lines = append(lines, th.Style(th.BgCanvas).Foreground(th.AccentPrimary).Width(innerW).Render("/ "+d.searchInput.View()))
	}

	// Column headers
	nameW := max(16, innerW-32)
	colHdr := th.RenderRow([]theme.Cell{
		{Text: "NODE / HIERARCHY", Width: nameW, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
		{Text: "NODES", Width: 7, Align: lipgloss.Right, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
		{Text: "SPEND/MO", Width: 11, Align: lipgloss.Right, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
		{Text: "VERDICT", Width: 10, Align: lipgloss.Right, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
	}, th.BgCanvas, innerW, false)
	lines = append(lines, colHdr)
	lines = append(lines, th.Style(th.BgCanvas).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, innerW)))

	footerRows := 1
	listH := max(1, innerH-len(lines)-footerRows)
	start, end := scrollWindow(d.treeCursor, len(d.visibleNodes), listH)

	for i := start; i < end; i++ {
		node := d.visibleNodes[i]
		sel := i == d.treeCursor
		rowBg := th.BgCanvas
		if sel {
			if focused {
				rowBg = th.BgSelection
			} else {
				rowBg = th.BgSelectionUnfocused
			}
		}

		indent := strings.Repeat("  ", node.Level)
		caret := "  "
		if node.Resource == nil {
			if node.Expanded {
				caret = g.FoldOpen + " "
			} else {
				caret = g.FoldClosed + " "
			}
		} else if sel {
			caret = g.Focus + " "
		}

		label := theme.Sanitize(strings.TrimSpace(node.Label))
		if node.Resource != nil && (label == "" || strings.HasSuffix(label, "...")) {
			maxIDW := max(8, nameW-len(indent)-len(caret))
			label = nonEmptyOr(node.Resource.Name, theme.TruncateCRN(node.Resource.ID, maxIDW))
		}
		countStr := ""
		costStr := ""
		verdictTxt := ""
		verdictFg := th.TextMuted
		verdictBg := rowBg

		if node.Resource == nil {
			countStr = theme.FormatInt(d.countDescendants(node))
			costStr = theme.FormatCurrency(d.sumSubtreeCost(node)) + "/mo"
			verdictTxt, verdictFg, _ = th.StatusBadge(d.subtreeWorstVerdict(node), false)
		} else {
			countStr = "1"
			costStr = theme.FormatCurrency(node.Resource.Cost) + "/mo"
			v := node.Resource.Verdict
			if v == "" || v == "--" {
				v = "OPT"
			}
			verdictTxt, verdictFg, verdictBg = th.StatusBadge(v, sel)
		}

		labelFg := th.TextPrimary
		if node.Resource != nil && !sel {
			labelFg = th.TextSecondary
		}

		row := th.RenderRow([]theme.Cell{
			{Text: indent + caret + label, Width: nameW, Style: th.Style(rowBg).Foreground(labelFg).Bold(node.Level == 0 || sel)},
			{Text: countStr, Width: 7, Align: lipgloss.Right, Style: th.Style(rowBg).Foreground(th.TextSecondary)},
			{Text: costStr, Width: 11, Align: lipgloss.Right, Style: th.Style(rowBg).Foreground(th.TextPrimary).Bold(sel)},
			{Text: verdictTxt, Width: 10, Align: lipgloss.Right, Style: th.Style(verdictBg).Foreground(verdictFg).Bold(true), KeepBg: node.Resource != nil && sel},
		}, rowBg, innerW, sel)
		lines = append(lines, row)
	}

	for len(lines) < innerH-footerRows {
		lines = append(lines, th.Style(th.BgCanvas).Width(innerW).Render(""))
	}

	filterTag := "none"
	if d.searchQuery != "" {
		filterTag = d.searchQuery
	}
	footer := fmt.Sprintf("Showing %d-%d of %s  %s  Filter: %s  %s  Sort: %s",
		min(start+1, len(d.visibleNodes)), end, theme.FormatInt(len(d.visibleNodes)),
		g.Pipe, filterTag, g.Pipe, d.SortMode)
	lines = append(lines, th.Style(th.BgCanvas).Foreground(th.TextMuted).Width(innerW).Render(fitLine(footer, innerW)))

	return th.PaneStyle(focused, th.BgCanvas).Width(w).Height(h).Render(strings.Join(lines[:innerH], "\n"))
}

func (d Dashboard) renderOverviewRight(w, h int, providers map[string]int, providerCost map[string]float64, totalCarbonKg, avgGrid float64) string {
	th := d.activeTheme()
	g := th.Glyphs
	innerW := max(18, w-4)

	// 1. Provider Allocation
	type provItem struct {
		name  string
		count int
		cost  float64
	}
	var pList []provItem
	var provSum float64
	for k, c := range providers {
		pList = append(pList, provItem{name: k, count: c, cost: providerCost[k]})
		provSum += providerCost[k]
	}
	sort.Slice(pList, func(i, j int) bool {
		if pList[i].cost != pList[j].cost {
			return pList[i].cost > pList[j].cost
		}
		return pList[i].name < pList[j].name
	})

	var provLines []string
	provLines = append(provLines, th.Style(th.BgSurface).Foreground(th.TextMuted).Bold(true).Width(innerW).Render(
		fmt.Sprintf("PROVIDER ALLOCATION  (%d active)", len(pList)),
	))
	barMax := max(6, innerW-25)
	for i := 0; i < min(4, len(pList)); i++ {
		p := pList[i]
		pct := 0.0
		if provSum > 0 {
			pct = (p.cost / provSum) * 100
		}
		filled := min(barMax, max(1, int((pct/100.0)*float64(barMax))))
		bar := th.Style(th.BgSurface).Foreground(th.AccentPrimary).Render(strings.Repeat(g.HeavyRule, filled)) +
			th.Style(th.BgSurface).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, barMax-filled))
		row := fmt.Sprintf("%-8s %s %3.0f%% %7s",
			fitLine(p.name, 8), bar, pct, theme.FormatCompactCurrency(p.cost))
		provLines = append(provLines, th.Style(th.BgSurface).Foreground(th.TextPrimary).Width(innerW).Render(fitLine(row, innerW)))
	}
	provCard := th.PaneStyle(false, th.BgSurface).Padding(0, 1).Width(w).Render(strings.Join(provLines, "\n"))

	// 2. Top Waste Drivers
	waste := d.wasteNodes()
	var wasteLines []string
	wasteLines = append(wasteLines, th.Style(th.BgSurface).Foreground(th.TextMuted).Bold(true).Width(innerW).Render(
		fmt.Sprintf("TOP WASTE DRIVERS  [3 Waste %s]", g.ArrowRight),
	))
	if len(waste) == 0 {
		wasteLines = append(wasteLines, th.Style(th.BgSurface).Foreground(th.StatusOptimal).Width(innerW).Render(g.Optimal+" Zero active waste findings"))
	} else {
		for i := 0; i < min(4, len(waste)); i++ {
			n := waste[i]
			name := n.Name
			if name == "" {
				name = n.shortID()
			}
			line1 := th.RenderRow([]theme.Cell{
				{Text: fmt.Sprintf("%d. %s", i+1, theme.Sanitize(name)), Width: max(10, innerW-12), Style: th.Style(th.BgSurface).Foreground(th.TextPrimary).Bold(true)},
				{Text: theme.FormatCurrency(n.Cost) + "/mo", Width: 11, Align: lipgloss.Right, Style: th.Style(th.BgSurface).Foreground(th.StatusFlag).Bold(true)},
			}, th.BgSurface, innerW, false)
			reason := n.Verdict
			if n.Engine != "" {
				reason += " · " + n.Engine
			}
			line2 := th.Style(th.BgSurface).Foreground(th.TextMuted).Width(innerW).Render("   " + fitLine(theme.Sanitize(reason), max(8, innerW-3)))
			wasteLines = append(wasteLines, line1, line2)
		}
	}
	wasteCard := th.PaneStyle(false, th.BgSurface).Padding(0, 1).Width(w).Render(strings.Join(wasteLines, "\n"))

	// 3. Remediation & Audit
	stagedCount := 0
	stagedSavings := d.localPlanSavings()
	if d.localPlan != nil {
		stagedCount = len(d.localPlan.Actions)
	}
	pendingHorizon := 0
	for _, hp := range d.horizonPlans {
		if hp.ExecutionState == "pending_execution" || hp.Status == "pending_execution" {
			pendingHorizon++
		}
	}
	var remLines []string
	remLines = append(remLines, th.Style(th.BgSurface).Foreground(th.TextMuted).Bold(true).Width(innerW).Render(
		fmt.Sprintf("REMEDIATION & AUDIT  [6 Plans %s]", g.ArrowRight),
	))
	remLines = append(remLines,
		th.RenderRow([]theme.Cell{
			{Text: "Staged local plan", Width: 20, Style: th.Style(th.BgSurface).Foreground(th.TextSecondary)},
			{Text: fmt.Sprintf("%d (-%s/mo)", stagedCount, theme.FormatCurrency(stagedSavings)), Width: max(8, innerW-21), Align: lipgloss.Right, Style: th.Style(th.BgSurface).Foreground(th.TextPrimary).Bold(true)},
		}, th.BgSurface, innerW, false),
		th.RenderRow([]theme.Cell{
			{Text: "Horizon handoffs", Width: 20, Style: th.Style(th.BgSurface).Foreground(th.TextSecondary)},
			{Text: fmt.Sprintf("%d pending", pendingHorizon), Width: max(8, innerW-21), Align: lipgloss.Right, Style: th.Style(th.BgSurface).Foreground(th.StatusFlag)},
		}, th.BgSurface, innerW, false),
		th.RenderRow([]theme.Cell{
			{Text: "Audit ledger", Width: 20, Style: th.Style(th.BgSurface).Foreground(th.TextSecondary)},
			{Text: fmt.Sprintf("%d SHA-256 %s", len(d.sauLog), g.Verified), Width: max(8, innerW-21), Align: lipgloss.Right, Style: th.Style(th.BgSurface).Foreground(th.StatusOptimal)},
		}, th.BgSurface, innerW, false),
		th.RenderRow([]theme.Cell{
			{Text: "S.A.U. blocked", Width: 20, Style: th.Style(th.BgSurface).Foreground(th.TextSecondary)},
			{Text: fmt.Sprintf("%d deps guarded", d.blocks), Width: max(8, innerW-21), Align: lipgloss.Right, Style: th.Style(th.BgSurface).Foreground(th.StatusBlock)},
		}, th.BgSurface, innerW, false),
	)
	remCard := th.PaneStyle(false, th.BgSurface).Padding(0, 1).Width(w).Render(strings.Join(remLines, "\n"))

	gap := th.Style(th.BgCanvas).Width(w).Render("")
	combined := provCard + "\n" + gap + "\n" + wasteCard + "\n" + gap + "\n" + remCard
	return fitFrame(combined, w, h)
}

func (d Dashboard) sumSubtreeCost(node *TreeNode) float64 {
	if node == nil {
		return 0
	}
	if node.Resource != nil {
		return node.Resource.Cost
	}
	var sum float64
	for _, c := range node.Children {
		sum += d.sumSubtreeCost(c)
	}
	return sum
}

func (d Dashboard) subtreeWorstVerdict(node *TreeNode) string {
	if node == nil {
		return "OPT"
	}
	if node.Resource != nil {
		if node.Resource.Verdict == "" || node.Resource.Verdict == "--" {
			return "OPT"
		}
		return node.Resource.Verdict
	}
	rank := func(v string) int {
		switch v {
		case "BLOCK":
			return 4
		case "DELETE":
			return 3
		case "RISK":
			return 2
		case "FLAG":
			return 1
		default:
			return 0
		}
	}
	best := "OPT"
	for _, c := range node.Children {
		cv := d.subtreeWorstVerdict(c)
		if rank(cv) > rank(best) {
			best = cv
		}
	}
	return best
}
