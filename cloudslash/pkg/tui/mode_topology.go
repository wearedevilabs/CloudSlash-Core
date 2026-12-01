// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/tui/theme"
	"charm.land/lipgloss/v2"
)

func (d Dashboard) renderMode5(h int) string {
	if h < 1 {
		return ""
	}
	th := d.activeTheme()
	g := th.Glyphs

	if len(d.conns) == 0 {
		msg := lipgloss.JoinVertical(lipgloss.Center,
			th.Style(th.BgCanvas).Foreground(th.TextSecondary).Bold(true).Render(g.Offline+" No network segments or cross-scope links discovered"),
			th.Style(th.BgCanvas).Foreground(th.TextMuted).Render("Run a scan [r] or press [e] to open the Egress & Transfer Calculator."),
		)
		return lipgloss.Place(d.w, h, lipgloss.Center, lipgloss.Center, msg,
			lipgloss.WithWhitespaceStyle(th.Style(th.BgCanvas)))
	}

	if d.subView == "connDetail" && d.w >= 80 {
		leftW := max(36, (d.w*50)/100)
		rightW := max(28, d.w-leftW-2)
		left := d.renderTopologyTable(leftW, h, false)
		right := d.renderTopologyDrillDown(rightW, h)
		gutter := th.Style(th.BgCanvas).Width(2).Height(h).Render("")
		return fitFrame(lipgloss.JoinHorizontal(lipgloss.Top, left, gutter, right), d.w, h)
	}

	return d.renderTopologyTable(d.w, h, true)
}

func (d Dashboard) renderTopologyTable(w, h int, fullWidth bool) string {
	th := d.activeTheme()
	g := th.Glyphs

	segW := max(16, w-48)
	if !fullWidth {
		segW = max(12, w-31)
	}

	hdrCells := []theme.Cell{
		{Text: "SEGMENT / LINK", Width: segW, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
	}
	if fullWidth {
		hdrCells = append(hdrCells,
			theme.Cell{Text: "PROVIDERS", Width: 14, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
			theme.Cell{Text: "NODES", Width: 7, Align: lipgloss.Right, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
		)
	}
	hdrCells = append(hdrCells,
		theme.Cell{Text: "EGRESS/MO", Width: 10, Align: lipgloss.Right, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
		theme.Cell{Text: "HEALTH", Width: 15, Align: lipgloss.Right, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
	)

	var lines []string
	lines = append(lines,
		th.RenderRow(hdrCells, th.BgCanvas, w, false),
		th.Style(th.BgCanvas).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, w)),
	)

	listH := max(1, h-2)
	cur := clampInt(d.selConn, 0, len(d.conns)-1)
	start, end := scrollWindow(cur, len(d.conns), listH)

	for i := start; i < end; i++ {
		c := d.conns[i]
		sel := i == cur
		rowBg := th.BgCanvas
		if sel {
			if d.subView == "connDetail" {
				rowBg = th.BgSelectionUnfocused
			} else {
				rowBg = th.BgSelection
			}
		}

		prefix := "  "
		if sel {
			prefix = g.Focus + " "
		}

		healthKey := "HEALTHY"
		if strings.Contains(strings.ToUpper(c.Status), "VIOL") || strings.Contains(strings.ToUpper(c.Status), "ERR") {
			healthKey = "VIOLATION"
		} else if c.CostMo > 0 || strings.Contains(strings.ToUpper(c.Status), "CROSS") || strings.Contains(strings.ToUpper(c.Status), "WARN") {
			healthKey = "CROSS-SCOPE"
		}
		badgeTxt, badgeFg, badgeBg := th.StatusBadge(healthKey, sel)

		segLabel := nonEmptyOr(c.CIDR, "segment")
		provLabel := nonEmptyOr(c.Provs, "net")
		nodesCount := theme.FormatInt(max(1, c.Count))

		cells := []theme.Cell{
			{Text: prefix + segLabel, Width: segW, Style: th.Style(rowBg).Foreground(th.TextPrimary).Bold(sel)},
		}
		if fullWidth {
			cells = append(cells,
				theme.Cell{Text: provLabel, Width: 14, Style: th.Style(rowBg).Foreground(th.TextSecondary)},
				theme.Cell{Text: nodesCount, Width: 7, Align: lipgloss.Right, Style: th.Style(rowBg).Foreground(th.TextSecondary)},
			)
		}
		cells = append(cells,
			theme.Cell{Text: theme.FormatCurrency(c.CostMo) + "/mo", Width: 10, Align: lipgloss.Right, Style: th.Style(rowBg).Foreground(th.TextPrimary).Bold(sel)},
			theme.Cell{Text: badgeTxt, Width: 15, Align: lipgloss.Right, Style: th.Style(badgeBg).Foreground(badgeFg).Bold(true), KeepBg: sel},
		)
		lines = append(lines, th.RenderRow(cells, rowBg, w, sel))
	}

	return fitFrame(strings.Join(lines, "\n"), w, h)
}

func (d Dashboard) renderTopologyDrillDown(w, h int) string {
	th := d.activeTheme()
	g := th.Glyphs
	innerW := max(20, w-4)
	innerH := max(3, h-2)

	if len(d.conns) == 0 {
		return ""
	}
	cur := clampInt(d.selConn, 0, len(d.conns)-1)
	c := d.conns[cur]

	var lines []string
	lines = append(lines,
		th.Style(th.BgCanvas).Foreground(th.AccentPrimary).Bold(true).Width(innerW).Render(g.Focus+" LINK DRILL-DOWN  [FOCUSED]"),
		th.Style(th.BgCanvas).Foreground(th.TextPrimary).Bold(true).Width(innerW).Render(nonEmptyOr(c.CIDR, "segment")),
		th.Style(th.BgCanvas).Foreground(th.TextSecondary).Width(innerW).Render(fmt.Sprintf("Providers: %s  ·  Egress: %s/mo", nonEmptyOr(c.Provs, "cross-az"), theme.FormatCurrency(c.CostMo))),
		th.Style(th.BgCanvas).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, innerW)),
		th.Style(th.BgCanvas).Foreground(th.TextMuted).Bold(true).Width(innerW).Render("BADGERDB EDGES"),
	)

	edgeCount := 0
	for _, e := range d.edges {
		if len(lines) >= innerH-2 {
			break
		}
		if strings.Contains(e.SourceID, c.CIDR) || strings.Contains(e.TargetID, c.CIDR) || edgeCount < 6 {
			edgeCount++
			lines = append(lines, th.Style(th.BgCanvas).Foreground(th.TextSecondary).Width(innerW).Render(
				fmt.Sprintf("  %s %s %s", theme.TruncateCRN(e.SourceID, max(10, innerW/2-3)), g.ArrowRight, theme.TruncateCRN(e.TargetID, max(10, innerW/2-3))),
			))
		}
	}
	if edgeCount == 0 {
		lines = append(lines, th.Style(th.BgCanvas).Foreground(th.TextMuted).Width(innerW).Render("  No explicit BadgerDB edges recorded for this segment."))
	}
	for len(lines) < innerH-1 {
		lines = append(lines, th.Style(th.BgCanvas).Width(innerW).Render(""))
	}
	lines = append(lines, th.Style(th.BgCanvas).Foreground(th.TextMuted).Width(innerW).Render("Esc Close Drill-Down  ·  e Egress Calculator"))
	return th.PaneStyle(true, th.BgCanvas).Padding(0, 1).Width(w).Height(h).Render(strings.Join(lines[:innerH], "\n"))
}

func (d Dashboard) renderEgressCalculatorModal() string {
	th := d.activeTheme()
	g := th.Glyphs
	boxW := min(64, max(40, d.w-8))
	innerW := max(26, boxW-4)

	gbVal := 1000.0
	if v, err := strconv.ParseFloat(strings.TrimSpace(d.egressGBInput.Value()), 64); err == nil && v >= 0 {
		gbVal = v
	}
	src := strings.TrimSpace(d.egressSrcInput.Value())
	dst := strings.TrimSpace(d.egressDstInput.Value())
	rate := 0.09 // cross-internet default
	if src != "" && dst != "" && strings.EqualFold(src, dst) {
		rate = 0.01 // intra-region cross-AZ
	} else if strings.Contains(strings.ToLower(src), "us-") && strings.Contains(strings.ToLower(dst), "us-") {
		rate = 0.02 // inter-region same continent
	}
	monthly := gbVal * rate
	annual := monthly * 12

	fieldLine := func(idx int, label, view string) string {
		prefix := "  "
		fg := th.TextSecondary
		if d.egressFocusField == idx {
			prefix = g.Focus + " "
			fg = th.AccentPrimary
		}
		return th.Style(th.BgElevated).Foreground(fg).Width(innerW).Render(fmt.Sprintf("%s%-14s %s", prefix, label, view))
	}

	lines := []string{
		th.Style(th.BgElevated).Foreground(th.AccentPrimary).Bold(true).Width(innerW).Render("EGRESS & TRANSFER CALCULATOR"),
		th.Style(th.BgElevated).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, innerW)),
		fieldLine(0, "Source Region:", d.egressSrcInput.View()),
		fieldLine(1, "Dest Region:", d.egressDstInput.View()),
		fieldLine(2, "Monthly GB:", d.egressGBInput.View()),
		th.Style(th.BgElevated).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, innerW)),
		th.Style(th.BgElevated).Foreground(th.TextPrimary).Bold(true).Width(innerW).Render(
			fmt.Sprintf("  Estimated Egress: %s/mo  (%s/yr at $%.2f/GB)", theme.FormatCurrency(monthly), theme.FormatCurrency(annual), rate),
		),
		th.Style(th.BgElevated).Foreground(th.TextMuted).Width(innerW).Render("  Tab Next Field  ·  Esc Close"),
	}
	return th.ModalStyle(false).Padding(0, 1).Width(boxW).Render(strings.Join(lines, "\n"))
}
