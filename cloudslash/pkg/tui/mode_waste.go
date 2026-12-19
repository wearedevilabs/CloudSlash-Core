// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/remediation"
	"github.com/DrSkyle/cloudslash/v2/pkg/tui/theme"
	"charm.land/lipgloss/v2"
)

func (d Dashboard) wasteActionLabel(n *NodeRow) string {
	switch strings.ToUpper(n.Verdict) {
	case "DELETE":
		return "DELETE"
	case "FLAG":
		return "RECLAIM"
	case "RISK":
		return "SHRINK"
	case "BLOCK":
		return "BLOCK"
	default:
		return "RECLAIM"
	}
}

func (d Dashboard) filteredWasteNodes() []*NodeRow {
	all := d.wasteNodes()
	var out []*NodeRow
	q := strings.ToLower(strings.TrimSpace(d.searchQuery))
	for _, n := range all {
		act := d.wasteActionLabel(n)
		if d.wasteActionFilter != "" && act != d.wasteActionFilter {
			continue
		}
		if q != "" {
			hay := strings.ToLower(n.Name + " " + n.ID + " " + n.Prov + " " + n.Service + " " + n.Rtype + " " + n.Region + " " + act + " " + nodeFindingReason(n))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, n)
	}
	switch d.wasteGroupMode {
	case 1: // By Provider
		sort.SliceStable(out, func(i, j int) bool {
			if out[i].Prov != out[j].Prov {
				return out[i].Prov < out[j].Prov
			}
			return out[i].Cost > out[j].Cost
		})
	case 2: // By Action
		sort.SliceStable(out, func(i, j int) bool {
			ai, aj := d.wasteActionLabel(out[i]), d.wasteActionLabel(out[j])
			if ai != aj {
				return ai < aj
			}
			return out[i].Cost > out[j].Cost
		})
	}
	return out
}

func (d Dashboard) wasteGroupLabel() string {
	switch d.wasteGroupMode {
	case 1:
		return "Provider"
	case 2:
		return "Action"
	default:
		return "Flat"
	}
}

func (d Dashboard) isResourceStaged(id string) bool {
	if d.localPlan == nil {
		return false
	}
	for _, a := range d.localPlan.Actions {
		if a.CRN == id {
			return true
		}
	}
	return false
}

// nodeRowToCandidate projects a TUI row into Core's provider-agnostic
// remediation.Candidate so all safety checks and action-verb resolution happen
// exclusively inside Core (`pkg/engine/remediation`).
func nodeRowToCandidate(n *NodeRow, forceWaste bool) remediation.Candidate {
	resType := n.Rtype
	if n.Service != "" && n.Rtype != "" && !strings.Contains(n.Rtype, "/") {
		resType = n.Service + "/" + n.Rtype
	}
	isWaste := forceWaste
	if n.Props != nil {
		if w, ok := n.Props["is_waste"].(bool); ok {
			isWaste = w
		}
	}
	return remediation.Candidate{
		CRN:          n.ID,
		ResourceType: resType,
		Cost:         n.Cost,
		IsWaste:      isWaste,
		Reason:       wasteReasonFor(n),
		Props:        n.Props,
	}
}

// toggleStageWasteNode adds or removes a single waste node in the local S.A.U.
// remediation plan when the user presses Space in Tab 3 (Waste), delegating
// safety and action resolution to Core's remediation engine.
func (d *Dashboard) toggleStageWasteNode(n *NodeRow) bool {
	if n == nil {
		return false
	}
	if d.localPlan == nil {
		d.localPlan = &remediation.Plan{
			PlanID:    "local-" + time.Now().UTC().Format("20060102-150405"),
			CreatedAt: time.Now().UTC().Format(time.RFC3339),
			CreatedBy: "local-tui",
		}
	}
	for i, a := range d.localPlan.Actions {
		if a.CRN == n.ID {
			d.localPlan.Actions = append(d.localPlan.Actions[:i], d.localPlan.Actions[i+1:]...)
			if len(d.localPlan.Actions) == 0 {
				d.localPlan = nil
				d.plan = ""
			} else if raw, err := json.MarshalIndent(d.localPlan, "", "  "); err == nil {
				d.plan = string(raw)
			}
			return false
		}
	}

	act, ok := remediation.ActionForCandidate(nodeRowToCandidate(n, true))
	if !ok {
		if len(d.localPlan.Actions) == 0 {
			d.localPlan = nil
		}
		return false
	}
	d.localPlan.Actions = append(d.localPlan.Actions, act)
	if raw, err := json.MarshalIndent(d.localPlan, "", "  "); err == nil {
		d.plan = string(raw)
	}
	return true
}

func (d Dashboard) renderMode3(h int) string {
	if h < 1 {
		return ""
	}
	if len(d.display) == 0 {
		return d.renderZeroState(h)
	}
	th := d.activeTheme()
	g := th.Glyphs

	allWaste := d.wasteNodes()
	if len(allWaste) == 0 {
		msg := lipgloss.JoinVertical(lipgloss.Center,
			th.Style(th.BgCanvas).Foreground(th.StatusOptimal).Bold(true).Render(g.Optimal+" Zero waste detected"),
			th.Style(th.BgCanvas).Foreground(th.TextSecondary).Render(
				fmt.Sprintf("All %s resources pass active S.A.U. policy rules. Press [1] for Overview.", theme.FormatInt(d.total)),
			),
		)
		return lipgloss.Place(d.w, h, lipgloss.Center, lipgloss.Center, msg,
			lipgloss.WithWhitespaceStyle(th.Style(th.BgCanvas)))
	}

	// Count action facets
	var cDel, cShrink, cReclaim, cBlock int
	for _, n := range allWaste {
		switch d.wasteActionLabel(n) {
		case "DELETE":
			cDel++
		case "SHRINK":
			cShrink++
		case "RECLAIM":
			cReclaim++
		case "BLOCK":
			cBlock++
		}
	}

	stagedN := 0
	stagedSav := d.localPlanSavings()
	if d.localPlan != nil {
		stagedN = len(d.localPlan.Actions)
	}

	// Row 0: Filter + Facets + Staged summary
	filterPart := th.Style(th.BgCanvas).Foreground(th.TextMuted).Render("[/] Filter: ")
	if d.searchActive {
		filterPart = th.Style(th.BgCanvas).Foreground(th.AccentPrimary).Bold(true).Render("[/] " + d.searchInput.View())
	} else if d.searchQuery != "" {
		filterPart = th.Style(th.BgCanvas).Foreground(th.AccentPrimary).Render("[/] " + d.searchQuery)
	}

	facet := func(label, key string) string {
		if d.wasteActionFilter == key {
			return th.Style(th.AccentMuted).Foreground(th.AccentPrimary).Bold(true).Render("[" + label + "]")
		}
		return th.Style(th.BgCanvas).Foreground(th.TextSecondary).Render(label)
	}
	facets := strings.Join([]string{
		facet(fmt.Sprintf("All %d", len(allWaste)), ""),
		facet(fmt.Sprintf("DELETE %d", cDel), "DELETE"),
		facet(fmt.Sprintf("SHRINK %d", cShrink), "SHRINK"),
		facet(fmt.Sprintf("RECLAIM %d", cReclaim), "RECLAIM"),
		facet(fmt.Sprintf("BLOCK %d", cBlock), "BLOCK"),
	}, "  ")

	stagedStr := th.Style(th.BgCanvas).Foreground(th.StatusOptimal).Bold(true).Render(
		fmt.Sprintf("Staged: %d (-%s/mo)", stagedN, theme.FormatCurrency(stagedSav)),
	)
	leftTop := filterPart + "  " + th.Style(th.BgCanvas).Foreground(th.BorderSubtle).Render(g.Pipe) + "  " + facets
	topGap := max(1, d.w-lipglossWidth(leftTop)-lipglossWidth(stagedStr))
	topRow := fitLine(leftTop+th.Style(th.BgCanvas).Render(strings.Repeat(" ", topGap))+stagedStr, d.w)
	ruleRow := th.Style(th.BgCanvas).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, d.w))

	waste := d.filteredWasteNodes()
	const drawerH = 6
	tableH := max(3, h-2-drawerH)

	// Responsive columns (Priority 1: STG, ACTION, RESOURCE, BURN/MO; Priority 2 >= 105: REGION; Priority 3 >= 92: PROVIDER)
	showRegion := d.w >= 105
	showProv := d.w >= 92
	fixedW := 4 + 9 + 11 // STG(4) + ACTION(9) + BURN(11) + spaces
	if showProv {
		fixedW += 9
	}
	if showRegion {
		fixedW += 13
	}
	flexW := max(20, d.w-fixedW-8)
	resW := max(16, (flexW*52)/100)
	reasonW := max(10, flexW-resW)

	hdrCells := []theme.Cell{
		{Text: "STG", Width: 4, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
		{Text: "ACTION", Width: 8, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
		{Text: "RESOURCE", Width: resW, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
	}
	if showProv {
		hdrCells = append(hdrCells, theme.Cell{Text: "PROVIDER", Width: 8, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)})
	}
	if showRegion {
		hdrCells = append(hdrCells, theme.Cell{Text: "REGION", Width: 12, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)})
	}
	hdrCells = append(hdrCells,
		theme.Cell{Text: "BURN/MO", Width: 10, Align: lipgloss.Right, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
		theme.Cell{Text: "REASON", Width: reasonW, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
	)
	colHdr := th.RenderRow(hdrCells, th.BgCanvas, d.w, false)

	var tableLines []string
	tableLines = append(tableLines, colHdr, ruleRow)

	listH := max(1, tableH-2)
	if len(waste) == 0 {
		empty := th.Style(th.BgCanvas).Foreground(th.TextSecondary).Width(d.w).Render(
			fmt.Sprintf("  %s No findings match filter. Clear with [Esc] or broaden [/].", g.Offline),
		)
		tableLines = append(tableLines, empty)
	} else {
		cur := clampInt(d.cursor, 0, len(waste)-1)
		start, end := scrollWindow(cur, len(waste), listH)
		for i := start; i < end; i++ {
			n := waste[i]
			sel := i == cur
			rowBg := th.BgCanvas
			if sel {
				rowBg = th.BgSelection
			}

			chk := "[ ]"
			if d.isResourceStaged(n.ID) {
				chk = "[" + g.Check + "]"
			}
			if sel {
				chk = g.Focus + chk
			} else {
				chk = " " + chk
			}

			act := d.wasteActionLabel(n)
			_, actFg, actBg := th.StatusBadge(act, true)
			if act == "BLOCK" {
				actFg = th.StatusBlock
				actBg = th.StatusBlockBg
			}

			resLabel := theme.Sanitize(n.Name)
			if resLabel == "" {
				resLabel = theme.TruncateCRN(n.ID, resW)
			} else if n.shortID() != "" && n.shortID() != resLabel {
				resLabel = fmt.Sprintf("%s (%s)", resLabel, n.shortID())
			}
			// On narrow terminals the PROVIDER column is hidden; keep the owner
			// visible as a prefix when more than one plugin has results.
			if !showProv && len(d.pluginNames()) > 1 {
				resLabel = pluginOwnerLabel(n) + " " + resLabel
			}

			reason := nonEmptyOr(n.Engine, "s.a.u.")
			if r := nodeFindingReason(n); r != "" {
				reason = theme.Sanitize(r)
			} else if act == "BLOCK" {
				reason = "BLOCKED: active graph dependency"
			}

			fgPrimary := th.TextPrimary
			fgSecondary := th.TextSecondary
			if act == "BLOCK" && !sel {
				fgPrimary = th.TextMuted
				fgSecondary = th.TextMuted
			}

			cells := []theme.Cell{
				{Text: chk, Width: 4, Style: th.Style(rowBg).Foreground(th.AccentPrimary).Bold(sel)},
				{Text: act, Width: 8, Style: th.Style(actBg).Foreground(actFg).Bold(true), KeepBg: true},
				{Text: resLabel, Width: resW, Style: th.Style(rowBg).Foreground(fgPrimary).Bold(sel)},
			}
			if showProv {
				cells = append(cells, theme.Cell{Text: nonEmptyOr(n.Prov, "local"), Width: 8, Style: th.Style(rowBg).Foreground(fgSecondary)})
			}
			if showRegion {
				cells = append(cells, theme.Cell{Text: nonEmptyOr(n.Region, "global"), Width: 12, Style: th.Style(rowBg).Foreground(fgSecondary)})
			}
			cells = append(cells,
				theme.Cell{Text: theme.FormatCurrency(n.Cost) + "/mo", Width: 10, Align: lipgloss.Right, Style: th.Style(rowBg).Foreground(fgPrimary).Bold(sel)},
				theme.Cell{Text: reason, Width: reasonW, Style: th.Style(rowBg).Foreground(fgSecondary)},
			)
			tableLines = append(tableLines, th.RenderRow(cells, rowBg, d.w, sel))
		}
	}

	for len(tableLines) < tableH {
		tableLines = append(tableLines, th.Style(th.BgCanvas).Width(d.w).Render(""))
	}

	// Docked 6-row Contextual Preview Drawer on bg.surface
	drawer := d.renderWastePreviewDrawer(waste, d.w, drawerH)
	return fitFrame(topRow+"\n"+ruleRow+"\n"+strings.Join(tableLines[:tableH], "\n")+"\n"+drawer, d.w, h)
}

func (d Dashboard) renderWastePreviewDrawer(waste []*NodeRow, w, h int) string {
	th := d.activeTheme()
	g := th.Glyphs
	innerW := max(24, w-4)

	if len(waste) == 0 {
		return th.PaneStyle(false, th.BgSurface).Padding(0, 1).Width(w).Height(h).Render("")
	}
	cur := clampInt(d.cursor, 0, len(waste)-1)
	n := waste[cur]
	act := d.wasteActionLabel(n)
	_, kg, _ := estimateNodeCarbon(n)
	inEdges, outEdges := d.countNodeEdges(n.ID)
	name := nonEmptyOr(n.Name, n.shortID())

	hdrLeft := th.Style(th.BgSurface).Foreground(th.TextPrimary).Bold(true).Render("SELECTED FINDING · " + name)
	hdrRight := th.Style(th.BgSurface).Foreground(th.StatusFlag).Bold(true).Render(fmt.Sprintf("%s · -%s/mo", act, theme.FormatCurrency(n.Cost)))
	hdrGap := max(1, innerW-lipglossWidth(hdrLeft)-lipglossWidth(hdrRight))

	sauLine := fmt.Sprintf("%s Graph verified (%d inbound, %d outbound BadgerDB edges)", g.Verified, inEdges, outEdges)
	sauFg := th.StatusOptimal
	if act == "BLOCK" {
		sauLine = fmt.Sprintf("%s S.A.U. BLOCKED (%d active dependencies in BadgerDB)", g.Block, inEdges+outEdges)
		sauFg = th.StatusBlock
	}

	evidence := fmt.Sprintf("Engine: %s · Carbon saved: %.0f kgCO2e/yr", nonEmptyOr(n.Engine, "s.a.u."), kg)
	if r := nodeFindingReason(n); r != "" {
		evidence = fitLine(fmt.Sprintf("%s  (engine: %s)", theme.Sanitize(r), nonEmptyOr(n.Engine, "s.a.u.")), max(20, innerW-10))
	}

	lines := []string{
		hdrLeft + th.Style(th.BgSurface).Render(strings.Repeat(" ", hdrGap)) + hdrRight,
		th.Style(th.BgSurface).Foreground(th.TextSecondary).Width(innerW).Render(fmt.Sprintf("CRN       %s", theme.Sanitize(n.ID))),
		th.Style(th.BgSurface).Foreground(th.TextSecondary).Width(innerW).Render("EVIDENCE  " + evidence),
		th.Style(th.BgSurface).Foreground(sauFg).Width(innerW).Render("S.A.U.    " + sauLine),
		th.Style(th.BgSurface).Foreground(th.TextMuted).Width(innerW).Render(
			fmt.Sprintf("NEXT      [a] Stage %s   [p] Compile Plan   [Enter] Inspect   [x] Export CSV", act),
		),
	}
	return th.PaneStyle(false, th.BgSurface).Padding(0, 1).Width(w).Height(h).Render(strings.Join(lines[:min(len(lines), max(1, h-2))], "\n"))
}
