// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// ── Mode 2 — Resources (Master-Detail Deck) ───────────────────────────────────

func (d Dashboard) renderMode2(h int) string {
	if d.selected == nil && len(d.visibleNodes) > 0 {
		d.selected = d.GetSelectedResource()
	}
	if d.w < 90 {
		return d.renderResourceInspector(d.w, h)
	}

	if d.searchQuery != "" && len(d.visibleNodes) == 0 {
		var lines []string
		if d.searchActive {
			lines = append(lines, "  "+d.searchInput.View(), "")
		}
		lines = append(lines, "  No matches. Esc clears filter.")
		return fitFrame(strings.Join(lines, "\n"), d.w, h)
	}

	nodes := d.visibleNodesList()
	if len(nodes) == 0 && len(d.visibleNodes) == 0 {
		return d.renderZeroState(h)
	}

	// 2-column master-detail layout
	leftW := (d.w * 46) / 100
	if leftW < 36 {
		leftW = 36
	}
	rightW := max(20, d.w-leftW-3)

	leftPane := d.renderTreeView(leftW, h)
	rightPane := d.renderResourceInspector(rightW, h)

	sep := " │ "
	if d.inspectorFocus {
		sep = StyleSage.Render(" ┃ ")
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, leftPane, sep, rightPane)
}

func (d Dashboard) renderTreeView(w, h int) string {
	nameW := max(12, w-22)
	title := "RESOURCES"
	if !d.inspectorFocus && d.mode == ModeResources {
		title = "● RESOURCES"
	}
	header := StyleBoldWhite.Render(padCol(title, nameW)) + " " +
		StyleTableHeader.Render(padCol("COST", 10)) + " " +
		StyleTableHeader.Render("VERDICT")
	sep := StyleCaption.Render(rule(w))

	lines := []string{header, sep}

	if d.searchActive {
		lines = append(lines, d.searchInput.View())
	} else if d.searchQuery != "" {
		lines = append(lines, StyleCaption.Render(fmt.Sprintf("  Filter: %q (Esc clears)", d.searchQuery)))
	}

	listH := max(1, h-len(lines))
	startIdx, endIdx := scrollWindow(d.treeCursor, len(d.visibleNodes), listH)

	for i := startIdx; i < endIdx && i < len(d.visibleNodes); i++ {
		node := d.visibleNodes[i]
		cursor := "  "
		isCursor := (i == d.treeCursor)
		if isCursor {
			cursor = StyleSage.Render("> ")
		}

		if node.Resource != nil {
			n := node.Resource
			label := n.Name
			if label == "" {
				label = n.shortID()
			}
			indent := "    "
			idCol := padCol(truncStr(indent+label, max(8, nameW-2)), max(8, nameW-2))
			costCol := formatCost(n.Cost, 10)
			verdict := n.verdictStr()

			line := cursor + idCol + " " + costCol + " " + verdict
			if isCursor {
				line = StyleCursorRow.Width(w).Render(line)
			}
			lines = append(lines, line)
		} else {
			count := d.countDescendants(node)
			var treeInd string
			if node.Level == 0 {
				if node.Expanded || d.searchQuery != "" {
					treeInd = StyleOchre.Render("[-] ")
				} else {
					treeInd = StyleOchre.Render("[+] ")
				}
			} else {
				if node.Expanded || d.searchQuery != "" {
					treeInd = StyleSage.Render("  [-] ")
				} else {
					treeInd = StyleSage.Render("  [+] ")
				}
			}
			labelCol := truncStr(fmt.Sprintf("%s (%d)", node.Label, count), max(10, w-10))
			line := cursor + treeInd + labelCol
			if isCursor {
				line = StyleCursorRow.Width(w).Render(line)
			}
			lines = append(lines, line)
		}
	}

	if len(d.visibleNodes) == 0 {
		if d.searchQuery != "" {
			lines = append(lines, "No matches. Esc clears filter.")
		} else {
			lines = append(lines, "No resources in this snapshot.")
		}
	}

	return fitFrame(strings.Join(lines, "\n"), w, h)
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
	n := d.selected
	if n == nil {
		nodes := d.visibleNodesList()
		if len(nodes) > 0 {
			n = nodes[0]
		}
	}

	if n == nil {
		return fitFrame("\n  "+StyleSubtitle.Render("No resource selected. Use j/k to pick a resource."), w, h)
	}

	title := "RESOURCE INSPECTOR"
	if d.inspectorFocus {
		title = "● RESOURCE INSPECTOR (focused · j/k scroll)"
	}

	var body []string
	body = append(body, fmt.Sprintf("  %s %s", StyleCaption.Render("CRN:     "), StyleBoldWhite.Render(truncStr(n.ID, max(16, w-14)))))
	body = append(body, fmt.Sprintf("  %s %s", StyleCaption.Render("Name:    "), truncStr(n.Name, max(16, w-14))))
	body = append(body, fmt.Sprintf("  %s %s", StyleCaption.Render("Type:    "), n.Rtype))
	prov := n.Prov
	if prov == "" {
		prov = "unknown"
	}
	reg := n.Region
	if reg == "" {
		reg = "global"
	}
	body = append(body, fmt.Sprintf("  %s %s · %s", StyleCaption.Render("Location:"), prov, reg))

	body = append(body, "")
	body = append(body, StyleSage.Render("· MULTI-VECTOR TELEMETRY"))
	body = append(body, StyleCaption.Render(rule(w-2)))

	// Financials
	wasteLabel := StyleSage.Render("Optimal")
	if isNodeWaste(n) {
		wasteLabel = StyleTerracotta.Render(fmt.Sprintf("Waste ($%.2f/mo · %s)", n.Cost, wasteReasonFor(n)))
	}
	body = append(body, fmt.Sprintf("  %-18s $%.2f/mo ($%.2f/yr)", StyleCaption.Render("Spend Rate:"), n.Cost, n.Cost*12))
	body = append(body, fmt.Sprintf("  %-18s %s", StyleCaption.Render("FinOps Status:"), wasteLabel))

	// Carbon (ISO/IEC 21031)
	monthlyKWh, annualKg, gridIntensity := estimateNodeCarbon(n)
	body = append(body, fmt.Sprintf("  %-18s %.1f kgCO2e/yr (%.1f kWh/mo · %.0f g/kWh)",
		StyleCaption.Render("Carbon (SCI):"), annualKg, monthlyKWh, gridIntensity))

	// S.A.U. Classification
	dc, _ := n.Props["data_classification"].(string)
	if dc == "" {
		dc = "Standard"
	}
	body = append(body, fmt.Sprintf("  %-18s %s · %s", StyleCaption.Render("S.A.U. Policy:"), dc, n.verdictStr()))

	// Graph relationships touching this resource
	var relLines []string
	for _, e := range d.edges {
		if e.SourceID == n.ID {
			relLines = append(relLines, fmt.Sprintf("  → [%s] %s", e.Relationship, truncStr(e.TargetID, max(16, w-20))))
		} else if e.TargetID == n.ID {
			relLines = append(relLines, fmt.Sprintf("  ← [%s] %s", e.Relationship, truncStr(e.SourceID, max(16, w-20))))
		}
		if len(relLines) >= 6 {
			break
		}
	}
	if len(relLines) > 0 {
		body = append(body, "", StyleSlateBlue.Render("· GRAPH RELATIONSHIPS"))
		body = append(body, StyleCaption.Render(rule(w-2)))
		body = append(body, relLines...)
	}

	// Plugin detail content & actions (if a plugin renderer provided them)
	if d.detailContent != "" {
		body = append(body, "", StyleViolet.Render("· PLUGIN DETAIL"))
		body = append(body, StyleCaption.Render(rule(w-2)))
		body = append(body, strings.Split(d.detailContent, "\n")...)
	}
	if len(d.detailActions) > 0 {
		body = append(body, "", StyleOchre.Render("· PLUGIN ACTIONS"))
		for i, act := range d.detailActions {
			if i >= 9 {
				break
			}
			body = append(body, fmt.Sprintf("  [%d] %s", i+1, act.Label))
		}
	}

	// Deterministic sorted properties
	if len(n.Props) > 0 {
		keys := make([]string, 0, len(n.Props))
		for k := range n.Props {
			keys = append(keys, k)
		}
		sort.Strings(keys)

		body = append(body, "", StyleCaption.Render("PROPERTIES & ATTRIBUTES"))
		body = append(body, StyleCaption.Render(rule(w-2)))
		for _, k := range keys {
			valStr := fmt.Sprintf("%v", n.Props[k])
			body = append(body, fmt.Sprintf("  %-18s %s", StyleCaption.Render(truncStr(k, 16)+":"), truncStr(valStr, max(10, w-24))))
		}
	}

	// Apply vertical scroll window to inspector body
	headerLines := []string{
		StyleBoldWhite.Render(title),
		StyleCaption.Render(rule(w - 2)),
	}
	footer := StyleCaption.Render("  [a] Action Draft · [p] Build Plan · [x] CSV · [Tab] Focus")

	bodyH := max(1, h-len(headerLines)-1)
	maxScroll := max(0, len(body)-bodyH)
	offset := min(max(0, d.detailScroll), maxScroll)
	visibleBody := body[offset:]
	if len(visibleBody) > bodyH {
		visibleBody = visibleBody[:bodyH]
	}

	var out []string
	out = append(out, headerLines...)
	out = append(out, visibleBody...)
	for len(out) < h-1 {
		out = append(out, "")
	}
	out = append(out, footer)

	return fitFrame(strings.Join(out, "\n"), w, h)
}
