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

func (d Dashboard) renderMode2(h int) string {
	if h < 1 {
		return ""
	}
	if len(d.display) == 0 {
		return d.renderZeroState(h)
	}
	th := d.activeTheme()
	if d.w < 80 {
		if d.inspectorFocus {
			return d.renderResourceInspector(d.w, h)
		}
		return d.renderTreeView(d.w, h)
	}

	leftW := d.resourcesLeftWidth()
	rightW := max(30, d.w-leftW-2)
	left := d.renderTreeView(leftW, h)
	right := d.renderResourceInspector(rightW, h)
	gutter := th.Style(th.BgCanvas).Width(2).Height(h).Render("")
	return fitFrame(lipgloss.JoinHorizontal(lipgloss.Top, left, gutter, right), d.w, h)
}

func (d Dashboard) renderTreeView(w, h int) string {
	th := d.activeTheme()
	g := th.Glyphs
	focused := !d.inspectorFocus
	innerW := max(18, w-2)
	innerH := max(3, h-2)

	var lines []string
	title := "RESOURCES"
	if focused {
		title = g.Focus + " RESOURCES"
	}
	tFg := th.TextSecondary
	if focused {
		tFg = th.AccentPrimary
	}
	hdrLeft := th.Style(th.BgCanvas).Foreground(tFg).Bold(true).Render(title)
	hdrRight := th.Style(th.BgCanvas).Foreground(th.TextMuted).Render("/ filter")
	hdrGap := max(1, innerW-lipglossWidth(hdrLeft)-lipglossWidth(hdrRight))
	lines = append(lines, hdrLeft+th.Style(th.BgCanvas).Render(strings.Repeat(" ", hdrGap))+hdrRight)

	if d.searchActive || d.searchQuery != "" {
		lines = append(lines, th.Style(th.BgCanvas).Foreground(th.AccentPrimary).Width(innerW).Render("/ "+d.searchInput.View()))
	}

	footerRows := 2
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
		costStr := ""
		sym := ""
		symFg := th.TextMuted
		nameW := max(10, innerW-12)
		if node.Resource == nil {
			label = fmt.Sprintf("%s (%s)", label, theme.FormatInt(d.countDescendants(node)))
		} else {
			if label == "" || strings.HasSuffix(label, "...") {
				maxIDW := max(8, nameW-len(indent)-len(caret))
				label = nonEmptyOr(node.Resource.Name, theme.TruncateCRN(node.Resource.ID, maxIDW))
			}
			costStr = theme.FormatCurrency(node.Resource.Cost)
			v := node.Resource.Verdict
			if v == "" || v == "--" {
				v = "OPT"
			}
			badge, fg, _ := th.StatusBadge(v, false)
			if len(badge) > 0 {
				// Use just the 1-cell geometric glyph in the compact tree
				sym = strings.SplitN(badge, " ", 2)[0]
			}
			symFg = fg
		}

		row := th.RenderRow([]theme.Cell{
			{Text: indent + caret + label, Width: nameW, Style: th.Style(rowBg).Foreground(th.TextPrimary).Bold(node.Level == 0 || sel)},
			{Text: costStr, Width: 8, Align: lipgloss.Right, Style: th.Style(rowBg).Foreground(th.TextSecondary)},
			{Text: sym, Width: 2, Align: lipgloss.Right, Style: th.Style(rowBg).Foreground(symFg).Bold(true)},
		}, rowBg, innerW, sel)
		lines = append(lines, row)
	}

	for len(lines) < innerH-footerRows {
		lines = append(lines, th.Style(th.BgCanvas).Width(innerW).Render(""))
	}

	legend := fmt.Sprintf("%s OPT  %s FLAG  %s RISK  %s BLOCK", g.Optimal, g.Flag, g.Risk, g.Block)
	lines = append(lines, th.Style(th.BgCanvas).Foreground(th.TextMuted).Width(innerW).Render(fitLine(legend, innerW)))
	status := fmt.Sprintf("%d / %s  %s  Tab to focus inspector", min(d.treeCursor+1, max(1, len(d.visibleNodes))), theme.FormatInt(d.total), g.Pipe)
	if focused {
		status = fmt.Sprintf("%d / %s  %s  Tab %s Inspector", min(d.treeCursor+1, max(1, len(d.visibleNodes))), theme.FormatInt(d.total), g.Pipe, g.ArrowRight)
	}
	lines = append(lines, th.Style(th.BgCanvas).Foreground(th.TextMuted).Width(innerW).Render(fitLine(status, innerW)))

	return th.PaneStyle(focused, th.BgCanvas).Width(w).Height(h).Render(strings.Join(lines[:innerH], "\n"))
}

func (d Dashboard) countDescendants(node *TreeNode) int {
	if node == nil {
		return 0
	}
	if node.Resource != nil {
		return 1
	}
	count := 0
	for _, child := range node.Children {
		count += d.countDescendants(child)
	}
	return count
}

func (d Dashboard) renderResourceInspector(w, h int) string {
	th := d.activeTheme()
	g := th.Glyphs
	focused := d.inspectorFocus
	innerW := max(24, w-4)
	innerH := max(4, h-2)

	title := "INSPECTOR"
	if focused {
		title = g.Focus + " INSPECTOR  [FOCUSED]"
	}
	tFg := th.TextSecondary
	if focused {
		tFg = th.AccentPrimary
	}
	hdrLeft := th.Style(th.BgCanvas).Foreground(tFg).Bold(true).Render(title)
	hdrRight := th.Style(th.BgCanvas).Foreground(th.TextMuted).Render("Tab " + g.ArrowRight + " Tree")
	hdrGap := max(1, innerW-lipglossWidth(hdrLeft)-lipglossWidth(hdrRight))
	hdrLine := hdrLeft + th.Style(th.BgCanvas).Render(strings.Repeat(" ", hdrGap)) + hdrRight

	if d.selected == nil {
		empty := lipgloss.JoinVertical(lipgloss.Center,
			th.Style(th.BgCanvas).Foreground(th.TextSecondary).Bold(true).Render(g.Offline+" No resource selected"),
			th.Style(th.BgCanvas).Foreground(th.TextMuted).Render("Select a leaf resource in the tree to inspect CRN, S.A.U. safety, and actions."),
		)
		body := hdrLine + "\n" + lipgloss.Place(innerW, max(1, innerH-1), lipgloss.Center, lipgloss.Center, empty,
			lipgloss.WithWhitespaceStyle(th.Style(th.BgCanvas)))
		return th.PaneStyle(focused, th.BgCanvas).Padding(0, 1).Width(w).Height(h).Render(body)
	}

	n := d.selected
	name := theme.Sanitize(n.Name)
	if name == "" {
		name = n.shortID()
	}
	verdict := n.Verdict
	if verdict == "" || verdict == "--" {
		verdict = "OPT"
	}
	badgeTxt, badgeFg, badgeBg := th.StatusBadge(verdict, true)
	badgePill := th.Style(badgeBg).Foreground(badgeFg).Bold(true).Render("[" + badgeTxt + "]")

	var bodyLines []string
	// Stratum 1: Identity + unbroken CRN
	idGap := max(1, innerW-lipglossWidth(name)-lipglossWidth(badgePill))
	bodyLines = append(bodyLines,
		th.Style(th.BgCanvas).Foreground(th.TextPrimary).Bold(true).Render(fitLine(name, max(10, innerW-lipglossWidth(badgePill)-1)))+
			th.Style(th.BgCanvas).Render(strings.Repeat(" ", idGap))+badgePill,
		th.Style(th.BgCanvas).Foreground(th.TextSecondary).Width(innerW).Render(theme.Sanitize(n.ID)),
		th.Style(th.BgCanvas).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, innerW)),
	)

	// Stratum 2: 4-col FinOps / Waste / Carbon / Blast Radius
	_, kg, grid := estimateNodeCarbon(n)
	wasteVal := 0.0
	if verdict != "OPT" && verdict != "OPTIMAL" {
		wasteVal = n.Cost
	}
	inEdges, outEdges := d.countNodeEdges(n.ID)
	colW := max(12, innerW/4)
	bodyLines = append(bodyLines,
		th.RenderRow([]theme.Cell{
			{Text: "SPEND RATE", Width: colW, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
			{Text: "IDENTIFIED WASTE", Width: colW, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
			{Text: "CARBON (SCI)", Width: colW, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
			{Text: "BLAST RADIUS", Width: max(8, innerW-3*colW-3), Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
		}, th.BgCanvas, innerW, false),
		th.RenderRow([]theme.Cell{
			{Text: theme.FormatCurrency(n.Cost) + " /mo", Width: colW, Style: th.Style(th.BgCanvas).Foreground(th.TextPrimary).Bold(true)},
			{Text: theme.FormatCurrency(wasteVal) + " /mo", Width: colW, Style: th.Style(th.BgCanvas).Foreground(th.StatusFlag).Bold(true)},
			{Text: fmt.Sprintf("%.0f kgCO2e/yr", kg), Width: colW, Style: th.Style(th.BgCanvas).Foreground(th.TextPrimary)},
			{Text: fmt.Sprintf("%d in / %d out", inEdges, outEdges), Width: max(8, innerW-3*colW-3), Style: th.Style(th.BgCanvas).Foreground(th.TextPrimary)},
		}, th.BgCanvas, innerW, false),
		th.Style(th.BgCanvas).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, innerW)),
	)

	// Stratum 3: S.A.U. Policy, Findings & Graph Safety
	bodyLines = append(bodyLines,
		th.Style(th.BgCanvas).Foreground(th.TextMuted).Bold(true).Width(innerW).Render("S.A.U. POLICY & GRAPH SAFETY"),
		th.Style(th.BgCanvas).Foreground(th.TextSecondary).Width(innerW).Render(fmt.Sprintf("  Verdict   %s  (engine: %s)", badgeTxt, nonEmptyOr(n.Engine, "s.a.u."))),
		th.Style(th.BgCanvas).Foreground(th.TextSecondary).Width(innerW).Render(fmt.Sprintf("  Graph     %d inbound · %d outbound edges in BadgerDB", inEdges, outEdges)),
		th.Style(th.BgCanvas).Foreground(th.StatusOptimal).Width(innerW).Render(fmt.Sprintf("  Safety    %s Safe Autonomous Unwind verified (grid: %.0f gCO2/kWh)", g.Verified, grid)),
	)
	if reason := nodeFindingReason(n); reason != "" {
		actStr, _ := n.Props["suggested_action"].(string)
		riskVal := int(toFloat(n.Props["risk_score"]))
		header := "FINDING"
		if riskVal > 0 {
			header = fmt.Sprintf("FINDING (risk %d)", riskVal)
		}
		if actStr != "" {
			header += fmt.Sprintf(" · suggested: %s", strings.ToUpper(actStr))
		}
		bodyLines = append(bodyLines,
			"",
			th.Style(th.BgCanvas).Foreground(th.StatusFlag).Bold(true).Width(innerW).Render(header),
			th.Style(th.BgCanvas).Foreground(th.TextPrimary).Width(innerW).Render("  "+fitLine(theme.Sanitize(reason), max(12, innerW-2))),
		)
	}
	if neighbors := d.nodeNeighbors(n.ID, 6); len(neighbors) > 0 {
		bodyLines = append(bodyLines,
			"",
			th.Style(th.BgCanvas).Foreground(th.TextMuted).Bold(true).Width(innerW).Render("GRAPH NEIGHBORS"),
		)
		for _, nb := range neighbors {
			bodyLines = append(bodyLines, th.Style(th.BgCanvas).Foreground(th.TextSecondary).Width(innerW).Render("  "+fitLine(nb, max(12, innerW-2))))
		}
	}
	bodyLines = append(bodyLines, "")

	// Stratum 4: Balanced 2-column Attributes
	bodyLines = append(bodyLines, th.Style(th.BgCanvas).Foreground(th.TextMuted).Bold(true).Width(innerW).Render("ATTRIBUTES"))
	attrs := [][2]string{
		{"provider", nonEmptyOr(n.Prov, "local")},
		{"region", nonEmptyOr(n.Region, "global")},
		{"service", nonEmptyOr(n.Service, n.Rtype)},
		{"type", nonEmptyOr(n.Rtype, "resource")},
	}
	skipAttr := map[string]bool{
		"id": true, "name": true, "provider_type": true, "region": true, "service": true,
		"resource_type": true, "cost": true, "findings": true, "Reason": true, "waste_reason": true,
	}
	var propKeys []string
	for k := range n.Props {
		if skipAttr[k] {
			continue
		}
		propKeys = append(propKeys, k)
	}
	sort.Strings(propKeys)
	for _, k := range propKeys {
		if len(attrs) >= 24 {
			break
		}
		attrs = append(attrs, [2]string{k, theme.Sanitize(fmt.Sprintf("%v", n.Props[k]))})
	}
	halfW := max(14, (innerW-2)/2)
	for i := 0; i < len(attrs); i += 2 {
		leftAttr := fmt.Sprintf("  %-13s %-s", fitLine(attrs[i][0], 13), fitLine(attrs[i][1], max(6, halfW-16)))
		rightAttr := ""
		if i+1 < len(attrs) {
			rightAttr = fmt.Sprintf("%-13s %-s", fitLine(attrs[i+1][0], 13), fitLine(attrs[i+1][1], max(6, halfW-14)))
		}
		bodyLines = append(bodyLines, th.RenderRow([]theme.Cell{
			{Text: leftAttr, Width: halfW, Style: th.Style(th.BgCanvas).Foreground(th.TextSecondary)},
			{Text: rightAttr, Width: max(10, innerW-halfW-1), Style: th.Style(th.BgCanvas).Foreground(th.TextSecondary)},
		}, th.BgCanvas, innerW, false))
	}

	// Docked Footer: Inspector Actions
	var actionLines []string
	actionLines = append(actionLines, th.Style(th.BgCanvas).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, innerW)))
	if d.detailLoading {
		actionLines = append(actionLines,
			th.Style(th.BgCanvas).Foreground(th.TextMuted).Bold(true).Width(innerW).Render("INSPECTOR ACTIONS"),
			th.Style(th.BgCanvas).Foreground(th.StatusInfo).Width(innerW).Render("  "+d.spinner.View()+" Loading plugin actions..."),
		)
	} else if len(d.detailActions) == 0 {
		actionLines = append(actionLines,
			th.Style(th.BgCanvas).Foreground(th.TextMuted).Bold(true).Width(innerW).Render("INSPECTOR ACTIONS  ([Tab] focus inspector)"),
			th.Style(th.BgCanvas).Foreground(th.TextSecondary).Width(innerW).Render("  [a] STAGE     Stage remediation action to local plan"),
			th.Style(th.BgCanvas).Foreground(th.TextSecondary).Width(innerW).Render("  [t] TOPOLOGY  Inspect neighbors in Topology (Tab 5)"),
		)
	} else {
		actionLines = append(actionLines, th.Style(th.BgCanvas).Foreground(th.TextMuted).Bold(true).Width(innerW).Render("REMEDIATION ACTIONS  (press 1-4)"))
		for i, act := range d.detailActions {
			if i >= 4 {
				break
			}
			line := fmt.Sprintf("  [%d] %-8s %s", i+1, strings.ToUpper(act.ID), theme.Sanitize(act.Label))
			actionLines = append(actionLines, th.Style(th.BgCanvas).Foreground(th.TextPrimary).Width(innerW).Render(fitLine(line, innerW)))
		}
	}

	// Apply detailScroll to bodyLines while keeping header + actions docked
	availBodyH := max(1, innerH-1-len(actionLines))
	offset := min(d.detailScroll, max(0, len(bodyLines)-availBodyH))
	visibleBody := bodyLines[offset:]
	if len(visibleBody) > availBodyH {
		visibleBody = visibleBody[:availBodyH]
	}
	for len(visibleBody) < availBodyH {
		visibleBody = append(visibleBody, th.Style(th.BgCanvas).Width(innerW).Render(""))
	}

	all := append([]string{hdrLine}, visibleBody...)
	all = append(all, actionLines...)
	return th.PaneStyle(focused, th.BgCanvas).Padding(0, 1).Width(w).Height(h).Render(strings.Join(all[:innerH], "\n"))
}

func (d Dashboard) countNodeEdges(id string) (inEdges, outEdges int) {
	for _, e := range d.edges {
		if e.TargetID == id {
			inEdges++
		}
		if e.SourceID == id {
			outEdges++
		}
	}
	return inEdges, outEdges
}

func (d Dashboard) nodeNeighbors(id string, limit int) []string {
	var out []string
	for _, e := range d.edges {
		if len(out) >= limit {
			break
		}
		rel := e.Relationship
		if rel == "" {
			rel = "LINKED"
		}
		if e.SourceID == id {
			out = append(out, fmt.Sprintf("-> [%s] %s", rel, theme.TruncateCRN(e.TargetID, 48)))
		} else if e.TargetID == id {
			out = append(out, fmt.Sprintf("<- [%s] %s", rel, theme.TruncateCRN(e.SourceID, 48)))
		}
	}
	return out
}

func nodeFindingReason(n *NodeRow) string {
	if n == nil || n.Props == nil {
		return ""
	}
	for _, key := range []string{"reason", "waste_reason", "Reason", "policy_message", "risk_reason"} {
		if s, ok := n.Props[key].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func nonEmptyOr(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return theme.Sanitize(s)
}
