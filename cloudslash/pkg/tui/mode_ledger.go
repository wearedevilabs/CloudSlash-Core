// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"fmt"
	"strings"
)

// ── Mode 6 — Plans & Remediation Ledger ────────────────────────────────────────

func (d Dashboard) renderMode6(h int) string {
	var lines []string
	lines = append(lines, StyleBoldWhite.Render("STAGED REMEDIATION PLANS & REVERSIBLE SAFETY LEDGER"))
	lines = append(lines, StyleCaption.Render(rule(d.w-2)))

	banner := fmt.Sprintf("  %s  ·  %s",
		StyleSage.Render(fmt.Sprintf("%d findings", len(d.blocked))),
		StyleTerracotta.Render(fmt.Sprintf("$%.2f/mo addressable cost", d.savings)))
	lines = append(lines, banner, "")

	lines = append(lines, StyleBoldWhite.Render("  STAGED PLANS READY FOR REVIEW & APPLICATION"))
	lines = append(lines, StyleCaption.Render(rule(d.w-2)))

	planHeader := StyleTableHeader.Render(fmt.Sprintf("  %s %s %s %s %s",
		padCol("PLAN ID", 28),
		padCol("TARGET WORKLOAD", 28),
		padCol("EST. SAVINGS", 16),
		padCol("SAFETY HOLD", 14),
		"STATUS"))
	lines = append(lines, planHeader)

	if len(d.plan) == 0 {
		lines = append(lines, StyleSubtitle.Render("  No generated plan is loaded. Select a resource and press p to prepare one."))
	} else {
		lines = append(lines, StyleCaption.Render("  Generated plan loaded from the current scan:"))
		lines = append(lines, fitLine(d.plan, max(1, d.w-4)))
	}

	lines = append(lines, StyleBoldWhite.Render("  VERIFIED AUDIT LOG"))
	lines = append(lines, StyleCaption.Render(rule(d.w-2)))

	logHeader := StyleTableHeader.Render(fmt.Sprintf("  %s %s %s %s",
		padCol("TIME", 12),
		padCol("ACTION", 10),
		padCol("TARGET RESOURCE", 36),
		"VERIFICATION STATUS"))
	lines = append(lines, logHeader)

	if len(d.sauLog) == 0 {
		lines = append(lines, StyleSubtitle.Render("  No local S.A.U. mutations recorded for this session."))
	} else {
		for _, entry := range d.sauLog {
			lines = append(lines, fmt.Sprintf("  %s %s %s %s",
				padCol(entry.TS, 12),
				padCol(StyleSage.Render(entry.Action), 10),
				padCol(entry.Node, 36),
				StyleCaption.Render(entry.Rule)))
		}
	}

	lines = append(lines, "")
	lines = append(lines, StyleCaption.Render(rule(d.w-2)))
	lines = append(lines, StyleCaption.Render("  [Enter] inspect an existing audit entry  ·  [h] history"))

	return fitFrame(strings.Join(lines, "\n"), d.w, h)
}
