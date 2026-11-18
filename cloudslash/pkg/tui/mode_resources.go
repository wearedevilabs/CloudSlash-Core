// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"fmt"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/carbon"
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

	nodes := d.visibleNodesList()
	if len(nodes) == 0 {
		return d.renderZeroState(h)
	}

	// 2-column master-detail layout
	leftW := (d.w * 44) / 100
	if leftW < 36 {
		leftW = 36
	}
	rightW := max(1, d.w-leftW-3)

	leftPane := d.renderResourcesList(leftW, h, nodes)
	rightPane := d.renderResourceInspector(rightW, h)

	return lipgloss.JoinHorizontal(lipgloss.Top, leftPane, " │ ", rightPane)
}

func (d Dashboard) renderTreeView(w, h int) string {
	header := StyleBoldWhite.Render(pad("RESOURCES", min(35, w-20))) + StyleTableHeader.Render(pad("COST", 9)) + StyleTableHeader.Render(pad("VERDICT", 8))
	sep := StyleCaption.Render(rule(w))

	lines := []string{header, sep}

	listH := h - 4
	if listH < 1 {
		listH = 1
	}

	if d.searchActive {
		lines = append(lines, d.searchInput.View())
	} else if d.searchQuery != "" {
		lines = append(lines, StyleCaption.Render(fmt.Sprintf("  Filter: %s (Esc to clear)", d.searchQuery)))
	}

	startIdx := d.scrollOffset
	endIdx := startIdx + listH
	if startIdx < 0 {
		startIdx = 0
	}
	if endIdx > len(d.visibleNodes) {
		endIdx = len(d.visibleNodes)
	}

	for i := startIdx; i < endIdx && i < len(d.visibleNodes); i++ {
		node := d.visibleNodes[i]
		cursor := "  "
		isCursor := (i == d.treeCursor)
		if isCursor {
			cursor = StyleSage.Render("> ")
		}

		var treeInd string
		if node.Level == 0 {
			if node.Expanded || d.searchQuery != "" {
				treeInd = StyleOchre.Render("[-] ")
			} else {
				treeInd = StyleOchre.Render("[+] ")
			}
		} else if node.Level == 1 {
			if node.Expanded || d.searchQuery != "" {
				treeInd = StyleSage.Render("  [-] ")
			} else {
				treeInd = StyleSage.Render("  [+] ")
			}
		} else {
			treeInd = "      "
		}

		indent := strings.Repeat("  ", max(0, node.Level))
		if node.Resource != nil {
			n := node.Resource
			label := n.Name
			if label == "" {
				label = n.ID
			}
			idCol := pad(fitLine(label, max(10, w-25)), max(12, w-23))
			costCol := formatCost(n.Cost, 9)
			verdict := n.verdictStr()

			line := cursor + indent + treeInd + idCol + costCol + " " + verdict
			if isCursor {
				line = StyleCursorRow.Width(w).Render(line)
			}
			lines = append(lines, line)
		} else {
			count := d.countDescendants(node)
			labelCol := pad(node.Label+" ("+fmt.Sprintf("%d", count)+")", max(10, w-20))
			line := cursor + indent + treeInd + labelCol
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

func (d Dashboard) renderResourcesList(w, h int, nodes []*NodeRow) string {
	var lines []string

	header := StyleTableHeader.Render(fmt.Sprintf("  %s %s %s %s",
		padCol("RESOURCE", 22),
		padCol("PROV", 6),
		padCol("COST/MO", 10),
		"STATUS"))
	lines = append(lines, header, StyleCaption.Render(rule(w-2)))

	listH := h - len(lines) - 2
	if listH < 1 {
		listH = 1
	}

	start := d.treeCursor - listH/2
	if start > len(nodes)-listH {
		start = len(nodes) - listH
	}
	if start < 0 {
		start = 0
	}

	for i := start; i < len(nodes) && i < start+listH; i++ {
		n := nodes[i]
		isCursor := (i == d.treeCursor)

		cursorTag := "  "
		if isCursor {
			cursorTag = StyleSage.Render("> ")
		}

		name := n.Name
		if name == "" {
			name = n.shortID()
		}

		status := StyleSage.Render("optimal")
		costStyle := StyleBoldWhite
		if isNodeWaste(n) {
			status = StyleTerracotta.Render("waste")
			costStyle = StyleTerracotta
		} else if n.Verdict == "RISK" || n.Verdict == "FLAG" {
			status = StyleOchre.Render("review")
			costStyle = StyleOchre
		}

		prov := n.Prov
		if prov == "" {
			prov = "UNKNOWN"
		}

		row := fmt.Sprintf("%s%s %s %s %s",
			cursorTag,
			padCol(truncStr(name, 21), 22),
			padCol(truncStr(prov, 5), 6),
			padCol(costStyle.Render(fmt.Sprintf("$%.2f", n.Cost)), 10),
			status)

		if isCursor {
			row = StyleCursorRow.Width(w - 2).Render(row)
		}
		lines = append(lines, row)
	}

	return fitFrame(strings.Join(lines, "\n"), w, h)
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
		return fitFrame("\n  "+StyleSubtitle.Render("No resource selected."), w, h)
	}

	var lines []string
	lines = append(lines, StyleBoldWhite.Render("RESOURCE INSPECTOR"))
	lines = append(lines, StyleCaption.Render(rule(w-2)))

	lines = append(lines, "")
	lines = append(lines, fmt.Sprintf("  %s %s", StyleCaption.Render("CRN:"), StyleBoldWhite.Render(n.ID)))
	lines = append(lines, fmt.Sprintf("  %s %s", StyleCaption.Render("Name:"), n.Name))
	lines = append(lines, fmt.Sprintf("  %s %s", StyleCaption.Render("Type:"), n.Rtype))
	lines = append(lines, fmt.Sprintf("  %s %s · %s", StyleCaption.Render("Location:"), n.Prov, n.Region))

	lines = append(lines, "")
	lines = append(lines, StyleSage.Render("· MULTI-VECTOR TELEMETRY"))
	lines = append(lines, StyleCaption.Render(rule(w-2)))

	// Financials
	wasteLabel := StyleSage.Render("Optimal")
	if isNodeWaste(n) {
		wasteLabel = StyleTerracotta.Render(fmt.Sprintf("Identified Waste ($%.2f/mo addressable)", n.Cost))
	}
	lines = append(lines, fmt.Sprintf("  %-18s $%.2f/mo ($%.2f/yr)", StyleCaption.Render("Spend Rate:"), n.Cost, n.Cost*12))
	lines = append(lines, fmt.Sprintf("  %-18s %s", StyleCaption.Render("FinOps Status:"), wasteLabel))

	// Carbon (ISO/IEC 21031)
	gridIntensity := carbon.GridCarbonIntensity(n.Region)
	_, annualKg := carbon.EstimateComputeCarbon(n.Region, 2, 4.0, 30.0)
	lines = append(lines, fmt.Sprintf("  %-18s %.1f kgCO2e/yr (Grid: %.0f gCO2eq/kWh)", StyleCaption.Render("Carbon (SCI):"), annualKg, gridIntensity))

	// S.A.U. Classification
	dc, _ := n.Props["data_classification"].(string)
	if dc == "" {
		dc = "Standard"
	}
	lines = append(lines, fmt.Sprintf("  %-18s %s (Verdict: %s)", StyleCaption.Render("S.A.U. Policy:"), dc, n.verdictStr()))

	// Properties
	lines = append(lines, "")
	lines = append(lines, StyleCaption.Render("PROPERTIES & ATTRIBUTES"))
	lines = append(lines, StyleCaption.Render(rule(w-2)))

	propCount := 0
	for k, v := range n.Props {
		if propCount > 6 {
			lines = append(lines, StyleCaption.Render(fmt.Sprintf("  ... and %d more attributes", len(n.Props)-propCount)))
			break
		}
		valStr := fmt.Sprintf("%v", v)
		lines = append(lines, fmt.Sprintf("  %-18s %s", StyleCaption.Render(k+":"), truncStr(valStr, w-24)))
		propCount++
	}

	lines = append(lines, "")
	lines = append(lines, StyleCaption.Render("ACTIONS: [x] Export CSV  ·  [p] Plan Remediation  ·  [j/k] Navigate Deck"))

	return fitFrame(strings.Join(lines, "\n"), w, h)
}
