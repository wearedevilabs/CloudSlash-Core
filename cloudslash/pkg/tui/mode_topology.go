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
	lines = append(lines, StyleBoldWhite.Render("NETWORK TOPOLOGY & CROSS-ZONE EGRESS"))
	lines = append(lines, StyleCaption.Render(rule(d.w-2)))

	if len(d.conns) == 0 {
		lines = append(lines, "")
		lines = append(lines, StyleSubtitle.Render("  No cross-cloud or cross-zone network links detected in current state graph."))
		lines = append(lines, StyleCaption.Render("  Inter-zone egress tracking activates when resources span multiple VPCs or regions."))
		return fitFrame(strings.Join(lines, "\n"), d.w, h)
	}

	header := StyleTableHeader.Render(fmt.Sprintf("  %s %s %s %s %s",
		padCol("CIDR BLOCK", 22),
		padCol("PROVIDERS", 20),
		padCol("NODES", 8),
		padCol("EGRESS/MO", 14),
		"STATUS"))
	lines = append(lines, header, StyleCaption.Render(rule(d.w-2)))

	totalEgress := 0.0
	for i, c := range d.conns {
		totalEgress += c.CostMo
		status := StyleSage.Render("HEALTHY")
		if strings.Contains(c.Status, "VIOLATION") {
			status = StyleTerracotta.Render("PII VIOLATION")
		}

		line := fmt.Sprintf("  %s %s %s %s %s",
			padCol(c.CIDR, 22),
			padCol(truncStr(c.Provs, 18), 20),
			padCol(fmt.Sprintf("%d", c.Count), 8),
			padCol(fmt.Sprintf("$%.2f", c.CostMo), 14),
			status)
		if i == d.selConn {
			line = StyleCursorRow.Width(max(1, d.w-2)).Render("> " + strings.TrimSpace(line))
		}
		lines = append(lines, line)
	}

	lines = append(lines, "")
	lines = append(lines, StyleBoldWhite.Render("  LINK SUMMARY"))
	lines = append(lines, StyleCaption.Render(rule(d.w-2)))
	lines = append(lines, fmt.Sprintf("  Total Cross-Zone Links: %d  ·  Cumulative Egress Burn: %s",
		len(d.conns),
		StyleTerracotta.Render(fmt.Sprintf("$%.2f/mo", totalEgress))))
	lines = append(lines, StyleCaption.Render("  Select a link and press Enter for the measured connection details."))

	return fitFrame(strings.Join(lines, "\n"), d.w, h)
}
