// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"fmt"
	"strings"
)

// ── Mode 3 — Waste & Sprawl ───────────────────────────────────────────────────

func (d Dashboard) renderMode3(h int) string {
	nodes := d.visibleNodesList()
	wasteItems := d.wasteNodes()

	totalWaste := 0.0
	for _, n := range wasteItems {
		totalWaste += n.Cost
	}

	var lines []string
	lines = append(lines, StyleBoldWhite.Render("FINOPS WASTE & RESOURCE SPRAWL"))
	lines = append(lines, StyleCaption.Render(rule(d.w-2)))

	totalCost := 0.0
	for _, n := range nodes {
		totalCost += n.Cost
	}
	wasteRatio := 0.0
	if totalCost > 0 {
		wasteRatio = totalWaste / totalCost
	}
	wasteGauge := RenderProgressBar(wasteRatio, 16, StyleTerracotta)
	banner := fmt.Sprintf("  Identified Waste: %s (%d items)  ·  Annualized: %s  ·  Share: %s %s",
		StyleTerracotta.Render(fmt.Sprintf("$%.2f/mo", totalWaste)),
		len(wasteItems),
		StyleTerracotta.Render(fmt.Sprintf("$%.2f/yr", totalWaste*12)),
		wasteGauge,
		StyleTerracotta.Render(fmt.Sprintf("%.0f%%", wasteRatio*100)))
	lines = append(lines, banner)

	var idle, unattached, other float64
	for _, n := range wasteItems {
		if state, ok := n.Props["State"].(string); ok && state == "available" {
			unattached += n.Cost
		} else if n.Props["is_waste"] == true {
			idle += n.Cost
		} else {
			other += n.Cost
		}
	}
	categories := fmt.Sprintf("  %s %s   %s %s   %s %s",
		StyleCaption.Render("Idle / flagged:"), StyleTerracotta.Render(fmt.Sprintf("$%.2f/mo", idle)),
		StyleCaption.Render("Unattached:"), StyleTerracotta.Render(fmt.Sprintf("$%.2f/mo", unattached)),
		StyleCaption.Render("Other findings:"), StyleTerracotta.Render(fmt.Sprintf("$%.2f/mo", other)))
	lines = append(lines, categories, "")

	if d.searchActive {
		lines = append(lines, "  "+d.searchInput.View())
	} else if d.searchQuery != "" {
		lines = append(lines, StyleCaption.Render(fmt.Sprintf("  Filter: %q (Esc clears)", d.searchQuery)))
	}

	if d.searchQuery != "" {
		q := strings.ToLower(strings.TrimSpace(d.searchQuery))
		filtered := make([]*NodeRow, 0, len(wasteItems))
		for _, w := range wasteItems {
			hay := strings.ToLower(w.Name + " " + w.ID + " " + w.Region + " " + w.Rtype + " " + w.Prov + " " + wasteReasonFor(w))
			if strings.Contains(hay, q) {
				filtered = append(filtered, w)
			}
		}
		wasteItems = filtered
	}

	if len(wasteItems) == 0 {
		if d.searchQuery != "" {
			lines = append(lines, StyleSubtitle.Render("  No waste items match your filter. Press [Esc] to clear."))
		} else {
			lines = append(lines, StyleSage.Render("  Zero idle, abandoned, or unattached resource waste detected."))
			lines = append(lines, StyleCaption.Render("  All active infrastructure matches configured utilization and lifecycle profiles."))
		}
		return fitFrame(strings.Join(lines, "\n"), d.w, h)
	}

	header := StyleTableHeader.Render(fmt.Sprintf("  %s %s %s %s %s %s",
		padCol("ACTION", 10),
		padCol("RESOURCE", 30),
		padCol("REGION", 12),
		padCol("TYPE", 14),
		padCol("BURN/MO", 12),
		"REASON"))
	lines = append(lines, header, StyleCaption.Render(rule(d.w-2)))

	// Reserve 3 lines at the bottom for the selected item's detail/action footer.
	listH := max(1, h-len(lines)-4)
	cur := d.cursor
	if cur >= len(wasteItems) {
		cur = len(wasteItems) - 1
	}
	if cur < 0 {
		cur = 0
	}
	start, end := scrollWindow(cur, len(wasteItems), listH)

	for i := start; i < end; i++ {
		w := wasteItems[i]
		actionTag := StyleTerracotta.Render("DELETE")
		if w.Verdict == "RISK" {
			actionTag = StyleOchre.Render("SHRINK")
		} else if w.Verdict == "FLAG" {
			actionTag = StyleTerracotta.Render("RECLAIM")
		} else if w.Verdict == "BLOCK" {
			actionTag = StyleTerracotta.Render("BLOCK")
		}

		reason := wasteReasonFor(w)
		name := w.Name
		if name == "" {
			name = w.shortID()
		}

		prefix := "  "
		if i == cur {
			prefix = StyleSage.Render("> ")
		}

		line := fmt.Sprintf("%s%s %s %s %s %s %s",
			prefix,
			padCol(actionTag, 10),
			padCol(truncStr(name, 28), 30),
			padCol(truncStr(w.Region, 10), 12),
			padCol(truncStr(w.Rtype, 12), 14),
			padCol(fmt.Sprintf("$%.2f", w.Cost), 12),
			reason)
		if i == cur {
			line = highlightRow(line, max(1, d.w-2))
		}
		lines = append(lines, line)
	}

	// Selected finding summary strip for quick triage
	sel := wasteItems[cur]
	selName := sel.Name
	if selName == "" {
		selName = sel.ID
	}
	lines = append(lines, "", StyleCaption.Render(rule(d.w-2)))
	lines = append(lines, fmt.Sprintf("  %s %s  ·  %s %s  ·  %s %s",
		StyleCaption.Render("Selected:"),
		StyleBoldWhite.Render(truncStr(selName, 36)),
		StyleCaption.Render("Savings:"),
		StyleTerracotta.Render(fmt.Sprintf("$%.2f/mo ($%.0f/yr)", sel.Cost, sel.Cost*12)),
		StyleCaption.Render("Provider:"),
		StyleSlateBlue.Render(strings.ToUpper(sel.Prov))))

	return fitFrame(strings.Join(lines, "\n"), d.w, h)
}
