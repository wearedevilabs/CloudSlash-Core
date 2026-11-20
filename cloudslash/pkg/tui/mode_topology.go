// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"fmt"
	"strings"
)

// ── Mode 5 — Network & Topology ───────────────────────────────────────────────

func (d Dashboard) renderMode5(h int) string {
	var lines []string
	lines = append(lines, StyleBoldWhite.Render("TOPOLOGY & INTER-SCOPE LINKS"))
	lines = append(lines, StyleCaption.Render(rule(d.w-2)))

	if len(d.conns) == 0 {
		lines = append(lines, "")
		lines = append(lines, StyleSubtitle.Render("  No topology edges or network segments reported by active plugins."))
		lines = append(lines, StyleCaption.Render("  Links appear automatically when source plugins emit relationships or network scopes."))
		return fitFrame(strings.Join(lines, "\n"), d.w, h)
	}

	header := StyleTableHeader.Render(fmt.Sprintf("  %s %s %s %s %s",
		padCol("SEGMENT / EDGE", 26),
		padCol("SOURCES", 20),
		padCol("COUNT", 8),
		padCol("COST/MO", 14),
		"STATUS"))
	lines = append(lines, header, StyleCaption.Render(rule(d.w-2)))

	totalEgress := 0.0
	for _, c := range d.conns {
		totalEgress += c.CostMo
	}

	// Reserve 5 lines at the bottom for the summary block.
	listH := max(1, h-len(lines)-5)
	start, end := scrollWindow(d.selConn, len(d.conns), listH)

	for i := start; i < end; i++ {
		c := d.conns[i]
		status := StyleSage.Render("HEALTHY")
		if strings.Contains(c.Status, "VIOLATION") {
			status = StyleTerracotta.Render(c.Status)
		} else if c.Status == "CROSS-ZONE" {
			status = StyleOchre.Render("CROSS-SCOPE")
		}

		prefix := "  "
		if i == d.selConn {
			prefix = StyleSage.Render("> ")
		}

		line := fmt.Sprintf("%s%s %s %s %s %s",
			prefix,
			padCol(truncStr(c.CIDR, 24), 26),
			padCol(truncStr(c.Provs, 18), 20),
			padCol(fmt.Sprintf("%d", c.Count), 8),
			padCol(fmt.Sprintf("$%.2f", c.CostMo), 14),
			status)
		if i == d.selConn {
			line = StyleCursorRow.Width(max(1, d.w-2)).Render(line)
		}
		lines = append(lines, line)
	}

	lines = append(lines, "")
	lines = append(lines, StyleBoldWhite.Render("  TOPOLOGY SUMMARY"))
	lines = append(lines, StyleCaption.Render(rule(d.w-2)))
	lines = append(lines, fmt.Sprintf("  Measured Links: %d  ·  Graph Edges: %d  ·  Associated Spend: %s",
		len(d.conns),
		len(d.edges),
		StyleTerracotta.Render(fmt.Sprintf("$%.2f/mo", totalEgress))))
	lines = append(lines, StyleCaption.Render("  [Enter] Link details  ·  [e] Transfer calculator  ·  [j/k] Navigate"))

	return fitFrame(strings.Join(lines, "\n"), d.w, h)
}
