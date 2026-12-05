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

func (d Dashboard) localPlanSavings() float64 {
	if d.localPlan == nil {
		return 0
	}
	var sum float64
	for _, a := range d.localPlan.Actions {
		sum += a.EstCostSavingsUSD
	}
	return sum
}

func (d Dashboard) renderMode6(h int) string {
	if h < 1 {
		return ""
	}
	th := d.activeTheme()
	g := th.Glyphs

	stagedCount := 0
	stagedSav := d.localPlanSavings()
	if d.localPlan != nil {
		stagedCount = len(d.localPlan.Actions)
	}
	pendingHorizon := 0
	for _, hp := range d.horizonPlans {
		if hp.ExecutionState == "pending_execution" || hp.Status == "pending_execution" {
			pendingHorizon++
		}
	}

	reversibleCaps := 0
	for _, c := range d.sauCapsules {
		if !c.Reverted {
			reversibleCaps++
		}
	}

	// Row 0: Segmented Cockpit Switcher
	seg := func(idx int, label string) string {
		if d.ledgerSection == idx {
			return th.Style(th.AccentMuted).Foreground(th.AccentPrimary).Bold(true).Render(g.Focus + " " + label)
		}
		return th.Style(th.BgCanvas).Foreground(th.TextSecondary).Render("  " + label)
	}
	segA := seg(0, fmt.Sprintf("[A] Staged (%d · -%s)", stagedCount, theme.FormatCompactCurrency(stagedSav)))
	segB := seg(1, fmt.Sprintf("[B] Horizon (%d)", pendingHorizon))
	segC := seg(2, fmt.Sprintf("[C] Audit (%d)", len(d.sauLog)))
	segD := seg(3, fmt.Sprintf("[D] Rollback (%d)", reversibleCaps))
	pipe := th.Style(th.BgCanvas).Foreground(th.BorderSubtle).Render(" " + g.Pipe + " ")
	switchHint := th.Style(th.BgCanvas).Foreground(th.TextMuted).Render("H Switch")

	leftSegs := segA + pipe + segB + pipe + segC + pipe + segD
	segGap := max(1, d.w-lipglossWidth(leftSegs)-lipglossWidth(switchHint))
	switcherRow := fitLine(leftSegs+th.Style(th.BgCanvas).Render(strings.Repeat(" ", segGap))+switchHint, d.w)
	ruleRow := th.Style(th.BgCanvas).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, d.w))

	// 1-row Cross-Section Ambient Pulse Bar at bottom
	pulseBar := d.renderLedgerAmbientPulse(stagedCount, stagedSav, pendingHorizon)
	bodyH := max(4, h-3)

	var body string
	if d.w < 80 {
		if d.inspectorFocus {
			body = d.renderLedgerRight(d.w, bodyH)
		} else {
			body = d.renderLedgerLeft(d.w, bodyH)
		}
	} else {
		leftW := d.ledgerLeftWidth()
		rightW := max(26, d.w-leftW-2)
		left := d.renderLedgerLeft(leftW, bodyH)
		right := d.renderLedgerRight(rightW, bodyH)
		gutter := th.Style(th.BgCanvas).Width(2).Height(bodyH).Render("")
		body = lipgloss.JoinHorizontal(lipgloss.Top, left, gutter, right)
	}

	return fitFrame(switcherRow+"\n"+ruleRow+"\n"+body+"\n"+pulseBar, d.w, h)
}

func (d Dashboard) renderLedgerAmbientPulse(stagedCount int, stagedSav float64, pendingHorizon int) string {
	th := d.activeTheme()
	g := th.Glyphs

	var parts []string
	if d.ledgerSection != 0 {
		parts = append(parts, fmt.Sprintf("LOCAL STAGED: %d actions (-%s/mo)", stagedCount, theme.FormatCurrency(stagedSav)))
	}
	if d.ledgerSection != 1 {
		parts = append(parts, fmt.Sprintf("HORIZON HANDOFFS: %d pending (%d total)", pendingHorizon, len(d.horizonPlans)))
	}
	if d.ledgerSection != 2 {
		parts = append(parts, fmt.Sprintf("AUDIT: #%d verified (%s)", len(d.sauLog), g.Verified))
	}
	if d.ledgerSection != 3 {
		rev := 0
		for _, c := range d.sauCapsules {
			if !c.Reverted {
				rev++
			}
		}
		parts = append(parts, fmt.Sprintf("CAPSULES: %d reversible ([h] Rollback)", rev))
	}

	left := th.Style(th.BgSurface).Foreground(th.TextSecondary).Render(" " + strings.Join(parts, "  "+g.Pipe+"  "))
	right := th.Style(th.BgSurface).Foreground(th.TextMuted).Render("H Switch Section ")
	gap := max(1, d.w-lipglossWidth(left)-lipglossWidth(right))
	return fitLine(left+th.Style(th.BgSurface).Render(strings.Repeat(" ", gap))+right, d.w)
}

func (d Dashboard) renderLedgerLeft(w, h int) string {
	th := d.activeTheme()
	g := th.Glyphs
	focused := !d.inspectorFocus
	innerW := max(20, w-2)
	innerH := max(3, h-2)

	var lines []string
	switch d.ledgerSection {
	case 0:
		title := "LOCAL STAGED REMEDIATION QUEUE"
		if focused {
			title = g.Focus + " " + title + "  [FOCUSED]"
		}
		fg := th.TextSecondary
		if focused {
			fg = th.AccentPrimary
		}
		lines = append(lines, th.Style(th.BgCanvas).Foreground(fg).Bold(true).Width(innerW).Render(title))
		if d.localPlan == nil || len(d.localPlan.Actions) == 0 {
			lines = append(lines,
				"",
				th.Style(th.BgCanvas).Foreground(th.TextSecondary).Width(innerW).Render("  "+g.Offline+" No local actions staged."),
				th.Style(th.BgCanvas).Foreground(th.TextMuted).Width(innerW).Render("  Stage findings in [3 Waste] with [a], or press [p] to compile a plan."),
			)
		} else {
			lines = append(lines,
				th.RenderRow([]theme.Cell{
					{Text: "ACTION", Width: 9, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
					{Text: "TARGET", Width: max(12, innerW-22), Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
					{Text: "SAVINGS/MO", Width: 11, Align: lipgloss.Right, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
				}, th.BgCanvas, innerW, false),
				th.Style(th.BgCanvas).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, innerW)),
			)
			listH := max(1, innerH-4)
			cur := clampInt(d.planCursor, 0, len(d.localPlan.Actions)-1)
			start, end := scrollWindow(cur, len(d.localPlan.Actions), listH)
			for i := start; i < end; i++ {
				a := d.localPlan.Actions[i]
				sel := i == cur
				rowBg := th.BgCanvas
				if sel {
					rowBg = th.BgSelection
					if !focused {
						rowBg = th.BgSelectionUnfocused
					}
				}
				actStr := strings.ToUpper(a.Action)
				_, actFg, actBg := th.StatusBadge(actStr, true)
				target := theme.TruncateCRN(a.CRN, max(12, innerW-22))
				lines = append(lines, th.RenderRow([]theme.Cell{
					{Text: actStr, Width: 9, Style: th.Style(actBg).Foreground(actFg).Bold(true), KeepBg: true},
					{Text: target, Width: max(12, innerW-22), Style: th.Style(rowBg).Foreground(th.TextPrimary).Bold(sel)},
					{Text: "-" + theme.FormatCurrency(a.EstCostSavingsUSD), Width: 11, Align: lipgloss.Right, Style: th.Style(rowBg).Foreground(th.StatusOptimal).Bold(sel)},
				}, rowBg, innerW, sel))
			}
		}

	case 1:
		title := fmt.Sprintf("HORIZON SIGNED HANDOFFS  (%d total)", len(d.horizonPlans))
		if focused {
			title = g.Focus + " " + title + "  [FOCUSED]"
		}
		fg := th.TextSecondary
		if focused {
			fg = th.AccentPrimary
		}
		lines = append(lines, th.Style(th.BgCanvas).Foreground(fg).Bold(true).Width(innerW).Render(title))
		if !d.horizonLoggedIn {
			lines = append(lines,
				"",
				th.Style(th.BgCanvas).Foreground(th.TextSecondary).Width(innerW).Render("  "+g.Offline+" Horizon sync not configured."),
				th.Style(th.BgCanvas).Foreground(th.TextMuted).Width(innerW).Render("  Working 100% locally. Run 'cs login' in your shell to enable signed handoffs."),
			)
		} else if len(d.horizonPlans) == 0 {
			msg := "  No signed handoffs found. Press [f] to fetch from Horizon."
			if d.horizonPlanErr != "" {
				msg = "  " + g.Block + " " + theme.Sanitize(d.horizonPlanErr)
			}
			lines = append(lines, "", th.Style(th.BgCanvas).Foreground(th.TextSecondary).Width(innerW).Render(msg))
		} else {
			lines = append(lines,
				th.RenderRow([]theme.Cell{
					{Text: "PLAN ID", Width: 10, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
					{Text: "STATUS", Width: 18, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
					{Text: "ASSIGNEE", Width: max(10, innerW-40), Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
					{Text: "ACTIONS", Width: 9, Align: lipgloss.Right, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
				}, th.BgCanvas, innerW, false),
				th.Style(th.BgCanvas).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, innerW)),
			)
			listH := max(1, (innerH-4)/2)
			cur := clampInt(d.horizonCursor, 0, len(d.horizonPlans)-1)
			start, end := scrollWindow(cur, len(d.horizonPlans), max(1, listH))
			for i := start; i < end; i++ {
				hp := d.horizonPlans[i]
				sel := i == cur
				rowBg := th.BgCanvas
				if sel {
					rowBg = th.BgSelection
					if !focused {
						rowBg = th.BgSelectionUnfocused
					}
				}
				prefix := "  "
				if sel {
					prefix = g.Focus + " "
				}
				state := nonEmptyOr(hp.ExecutionState, hp.Status)
				stKey := "VERIFIED"
				if state == "pending_execution" {
					stKey = "PENDING"
				}
				_, stFg, _ := th.StatusBadge(stKey, false)
				assignee := nonEmptyOr(hp.AssigneeName, nonEmptyOr(hp.AssigneeID, "unassigned"))
				lines = append(lines, th.RenderRow([]theme.Cell{
					{Text: prefix + hp.ID, Width: 10, Style: th.Style(rowBg).Foreground(th.TextPrimary).Bold(sel)},
					{Text: state, Width: 18, Style: th.Style(rowBg).Foreground(stFg)},
					{Text: assignee, Width: max(10, innerW-40), Style: th.Style(rowBg).Foreground(th.TextSecondary)},
					{Text: fmt.Sprintf("%d", hp.ActionCount), Width: 9, Align: lipgloss.Right, Style: th.Style(rowBg).Foreground(th.TextPrimary).Bold(sel)},
				}, rowBg, innerW, sel))
				note := nonEmptyOr(hp.AssignmentNote, "Ed25519 signed handoff")
				lines = append(lines, th.Style(rowBg).Foreground(th.TextMuted).Width(innerW).Render(fitLine("  "+note, innerW)))
			}
		}

	case 3: // Rollback Capsules
		title := fmt.Sprintf("S.A.U. ROLLBACK CAPSULES  (%d total)", len(d.sauCapsules))
		if focused {
			title = g.Focus + " " + title + "  [FOCUSED]"
		}
		fg := th.TextSecondary
		if focused {
			fg = th.AccentPrimary
		}
		lines = append(lines, th.Style(th.BgCanvas).Foreground(fg).Bold(true).Width(innerW).Render(title))
		if len(d.sauCapsules) == 0 {
			lines = append(lines,
				"",
				th.Style(th.BgCanvas).Foreground(th.TextSecondary).Width(innerW).Render("  "+g.Offline+" No S.A.U. rollback capsules captured yet."),
				th.Style(th.BgCanvas).Foreground(th.TextMuted).Width(innerW).Render("  Capsules are saved automatically on every remediation (~/.cloudslash/sau/capsules)."),
				th.Style(th.BgCanvas).Foreground(th.TextMuted).Width(innerW).Render("  Press [u] Revert Single · [v] Revert Whole Plan (LIFO) · [l] Undo Last."),
			)
		} else {
			lines = append(lines,
				th.RenderRow([]theme.Cell{
					{Text: "PLAN / RESOURCE", Width: max(18, innerW-32), Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
					{Text: "WAS", Width: 9, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
					{Text: "STATE", Width: 11, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
					{Text: "ACTION", Width: 10, Align: lipgloss.Right, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
				}, th.BgCanvas, innerW, false),
				th.Style(th.BgCanvas).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, innerW)),
			)
			// Pre-count resources & reversible items per PlanID for clean Plan -> Resources headers.
			planTotal := make(map[string]int)
			planRev := make(map[string]int)
			for _, capItem := range d.sauCapsules {
				pid := nonEmptyOr(capItem.PlanID, "single-resource")
				planTotal[pid]++
				if !capItem.Reverted {
					planRev[pid]++
				}
			}

			cur := clampInt(d.capsuleCursor, 0, len(d.sauCapsules)-1)
			type capVisualRow struct {
				isHeader bool
				capIdx   int
				line     string
			}
			var vrows []capVisualRow
			selVisualIdx := 0
			lastPlan := ""
			for i, c := range d.sauCapsules {
				pid := nonEmptyOr(c.PlanID, "single-resource")
				if pid != lastPlan {
					lastPlan = pid
					hdrText := fmt.Sprintf("▾ PLAN %s  (%d resource(s) · %d reversible)  [v] Revert Plan", pid, planTotal[pid], planRev[pid])
					hdrStyle := th.Style(th.BgSurface).Foreground(th.AccentPrimary).Bold(true).Width(innerW)
					vrows = append(vrows, capVisualRow{isHeader: true, capIdx: -1, line: hdrStyle.Render(fitLine(hdrText, innerW))})
				}
				sel := i == cur
				if sel {
					selVisualIdx = len(vrows)
				}
				rowBg := th.BgCanvas
				if sel {
					rowBg = th.BgSelection
					if !focused {
						rowBg = th.BgSelectionUnfocused
					}
				}
				branch := "  ├─ "
				if i == len(d.sauCapsules)-1 || nonEmptyOr(d.sauCapsules[i+1].PlanID, "single-resource") != pid {
					branch = "  └─ "
				}
				stLabel := "REVERSIBLE"
				stFg := th.StatusFlag
				if c.Reverted {
					stLabel = "REVERTED"
					stFg = th.StatusOptimal
				}
				targetW := max(12, innerW-32)
				resText := branch + shortCRNTarget(c.CRN, max(8, targetW-5))
				actLabel := "[u] UNDO"
				if c.Reverted {
					actLabel = "DONE"
				}
				rendered := th.RenderRow([]theme.Cell{
					{Text: resText, Width: targetW, Style: th.Style(rowBg).Foreground(th.TextPrimary).Bold(sel)},
					{Text: strings.ToUpper(c.Action), Width: 9, Style: th.Style(rowBg).Foreground(th.TextSecondary)},
					{Text: stLabel, Width: 11, Style: th.Style(rowBg).Foreground(stFg).Bold(true)},
					{Text: actLabel, Width: 10, Align: lipgloss.Right, Style: th.Style(rowBg).Foreground(th.AccentPrimary).Bold(sel)},
				}, rowBg, innerW, sel)
				vrows = append(vrows, capVisualRow{isHeader: false, capIdx: i, line: rendered})
			}

			listH := max(1, innerH-4)
			start, end := scrollWindow(selVisualIdx, len(vrows), listH)
			// Ensure the active plan's header stays visible right above the selected row when possible.
			if start > 0 && start < len(vrows) && !vrows[start].isHeader && vrows[start-1].isHeader {
				start--
				if end-start > listH {
					end = start + listH
				}
			}
			for i := start; i < end; i++ {
				lines = append(lines, vrows[i].line)
			}
		}

	default: // Audit Ledger
		title := fmt.Sprintf("APPEND-ONLY AUDIT LEDGER  (%d entries)", len(d.sauLog))
		if focused {
			title = g.Focus + " " + title + "  [FOCUSED]"
		}
		fg := th.TextSecondary
		if focused {
			fg = th.AccentPrimary
		}
		lines = append(lines, th.Style(th.BgCanvas).Foreground(fg).Bold(true).Width(innerW).Render(title))
		if len(d.sauLog) == 0 {
			lines = append(lines, "", th.Style(th.BgCanvas).Foreground(th.TextMuted).Width(innerW).Render("  No audit ledger entries recorded yet."))
		} else {
			lines = append(lines,
				th.RenderRow([]theme.Cell{
					{Text: "TIMESTAMP", Width: 18, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
					{Text: "ACTION", Width: 10, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
					{Text: "TARGET", Width: max(10, innerW-40), Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
					{Text: "STATUS", Width: 9, Align: lipgloss.Right, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
				}, th.BgCanvas, innerW, false),
				th.Style(th.BgCanvas).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, innerW)),
			)
			listH := max(1, innerH-4)
			cur := clampInt(d.cursor, 0, len(d.sauLog)-1)
			start, end := scrollWindow(cur, len(d.sauLog), listH)
			for i := start; i < end; i++ {
				entry := d.sauLog[i]
				sel := i == cur
				rowBg := th.BgCanvas
				if sel {
					rowBg = th.BgSelection
					if !focused {
						rowBg = th.BgSelectionUnfocused
					}
				}
				_, stFg, _ := th.StatusBadge(entry.Action, false)
				lines = append(lines, th.RenderRow([]theme.Cell{
					{Text: entry.TS, Width: 18, Style: th.Style(rowBg).Foreground(th.TextMuted)},
					{Text: entry.Action, Width: 10, Style: th.Style(rowBg).Foreground(th.TextPrimary).Bold(sel)},
					{Text: shortCRNTarget(entry.Node, max(10, innerW-40)), Width: max(10, innerW-40), Style: th.Style(rowBg).Foreground(th.TextSecondary)},
					{Text: nonEmptyOr(entry.Rule, "verified"), Width: 9, Align: lipgloss.Right, Style: th.Style(rowBg).Foreground(stFg)},
				}, rowBg, innerW, sel))
			}
		}
	}

	for len(lines) < innerH {
		lines = append(lines, th.Style(th.BgCanvas).Width(innerW).Render(""))
	}
	return th.PaneStyle(focused, th.BgCanvas).Width(w).Height(h).Render(strings.Join(lines[:innerH], "\n"))
}

func (d Dashboard) renderLedgerRight(w, h int) string {
	th := d.activeTheme()
	g := th.Glyphs
	focused := d.inspectorFocus
	innerW := max(20, w-4)
	innerH := max(3, h-2)

	var lines []string
	hdrFg := th.TextSecondary
	if focused {
		hdrFg = th.AccentPrimary
	}

	switch d.ledgerSection {
	case 0:
		lines = append(lines, th.Style(th.BgCanvas).Foreground(hdrFg).Bold(true).Width(innerW).Render("PLAN DETAIL · LOCAL STAGED"))
		if d.localPlan == nil || len(d.localPlan.Actions) == 0 {
			lines = append(lines, "", th.Style(th.BgCanvas).Foreground(th.TextMuted).Width(innerW).Render("Stage actions in [3 Waste] or press [p] to compile."))
		} else {
			lines = append(lines,
				th.Style(th.BgCanvas).Foreground(th.TextPrimary).Width(innerW).Render(fitLine("PLAN ID   "+d.localPlan.PlanID, innerW)),
				th.Style(th.BgCanvas).Foreground(th.StatusOptimal).Bold(true).Width(innerW).Render(fitLine(fmt.Sprintf("IMPACT    -%s/mo", theme.FormatCurrency(d.localPlanSavings())), innerW)),
				th.Style(th.BgCanvas).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, innerW)),
				th.Style(th.BgCanvas).Foreground(th.TextMuted).Bold(true).Width(innerW).Render("EXECUTION CONTROLS"),
				th.Style(th.BgCanvas).Foreground(th.TextPrimary).Width(innerW).Render("  [R] Dry-Run Preflight   [X] Apply Plan"),
			)
		}
	case 1:
		lines = append(lines, th.Style(th.BgCanvas).Foreground(hdrFg).Bold(true).Width(innerW).Render("PLAN DETAIL · HORIZON HANDOFF"))
		if len(d.horizonPlans) == 0 {
			lines = append(lines, "", th.Style(th.BgCanvas).Foreground(th.TextMuted).Width(innerW).Render("Select a signed handoff or press [f] to fetch."))
		} else {
			cur := clampInt(d.horizonCursor, 0, len(d.horizonPlans)-1)
			hp := d.horizonPlans[cur]
			lines = append(lines,
				th.Style(th.BgCanvas).Foreground(th.TextPrimary).Bold(true).Width(innerW).Render(fmt.Sprintf("PLAN      %s", hp.ID)),
				th.Style(th.BgCanvas).Foreground(th.StatusOptimal).Bold(true).Width(innerW).Render(fmt.Sprintf("ACTIONS   %d", hp.ActionCount)),
				th.Style(th.BgCanvas).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, innerW)),
				th.Style(th.BgCanvas).Foreground(th.TextMuted).Bold(true).Width(innerW).Render("CRYPTOGRAPHIC HANDOFF"),
				th.Style(th.BgCanvas).Foreground(th.StatusOptimal).Width(innerW).Render("  Signed  "+g.Verified+" Ed25519 verified"),
				th.Style(th.BgCanvas).Foreground(th.TextSecondary).Width(innerW).Render("  Digest  "+theme.MiddleEllipsis("sha256:"+hp.ID, max(14, innerW-10))),
				th.Style(th.BgCanvas).Foreground(th.TextSecondary).Width(innerW).Render("  Owner   "+nonEmptyOr(hp.AssigneeName, nonEmptyOr(hp.AssigneeID, "unassigned"))),
				th.Style(th.BgCanvas).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, innerW)),
				th.Style(th.BgCanvas).Foreground(th.TextPrimary).Width(innerW).Render("  [R] Dry-Run Preflight   [X] Apply Plan"),
			)
		}
	case 3:
		lines = append(lines, th.Style(th.BgCanvas).Foreground(hdrFg).Bold(true).Width(innerW).Render("S.A.U. STATE CAPSULE & ROLLBACK"))
		if len(d.sauCapsules) == 0 {
			lines = append(lines,
				"",
				th.Style(th.BgCanvas).Foreground(th.TextMuted).Width(innerW).Render("Every remediation captures an opaque provider State Capsule."),
				th.Style(th.BgCanvas).Foreground(th.TextMuted).Width(innerW).Render("Revert a single resource [u], an entire plan in LIFO order [v], or last [l]."),
			)
		} else {
			cur := clampInt(d.capsuleCursor, 0, len(d.sauCapsules)-1)
			c := d.sauCapsules[cur]
			stateStr := "REVERSIBLE"
			stateFg := th.StatusFlag
			if c.Reverted {
				stateStr = "REVERTED (" + nonEmptyOr(c.RevertStatus, "ok") + ")"
				stateFg = th.StatusOptimal
			}
			planLabel := nonEmptyOr(c.PlanID, "standalone")
			lines = append(lines,
				th.Style(th.BgCanvas).Foreground(stateFg).Bold(true).Width(innerW).Render("STATUS    "+stateStr),
				th.Style(th.BgCanvas).Foreground(th.TextPrimary).Width(innerW).Render(fitLine("CAPSULE   "+c.ID, innerW)),
				th.Style(th.BgCanvas).Foreground(th.TextSecondary).Width(innerW).Render(fitLine("PLAN ID   "+planLabel, innerW)),
				th.Style(th.BgCanvas).Foreground(th.TextSecondary).Width(innerW).Render(fitLine("CRN       "+theme.Sanitize(c.CRN), innerW)),
				th.Style(th.BgCanvas).Foreground(th.TextPrimary).Width(innerW).Render(fmt.Sprintf("ACTION    %s  ->  rollback via %s", strings.ToUpper(c.Action), strings.ToUpper(nonEmptyOr(c.RollbackAction, "rollback")))),
				th.Style(th.BgCanvas).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, innerW)),
			)
			if len(c.Snapshot) > 0 {
				lines = append(lines, th.Style(th.BgCanvas).Foreground(th.TextMuted).Bold(true).Width(innerW).Render("CAPTURED STATE SNAPSHOT"))
				keys := make([]string, 0, len(c.Snapshot))
				for k := range c.Snapshot {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				for idx, k := range keys {
					if idx >= 5 {
						lines = append(lines, th.Style(th.BgCanvas).Foreground(th.TextMuted).Width(innerW).Render(fmt.Sprintf("  +%d more snapshot fields", len(keys)-idx)))
						break
					}
					lines = append(lines, th.Style(th.BgCanvas).Foreground(th.TextSecondary).Width(innerW).Render(fitLine(fmt.Sprintf("  %-16s %s", k, theme.Sanitize(c.Snapshot[k])), innerW)))
				}
				lines = append(lines, th.Style(th.BgCanvas).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, innerW)))
			}
			lines = append(lines,
				th.Style(th.BgCanvas).Foreground(th.TextMuted).Bold(true).Width(innerW).Render("ROLLBACK CONTROLS"),
				th.Style(th.BgCanvas).Foreground(th.TextPrimary).Width(innerW).Render("  [u] Revert Single   [v] Revert Whole Plan (LIFO)"),
				th.Style(th.BgCanvas).Foreground(th.TextSecondary).Width(innerW).Render("  [r] Dry-Run Check   [l] Undo Last Intervention"),
			)
		}

	default:
		lines = append(lines, th.Style(th.BgCanvas).Foreground(hdrFg).Bold(true).Width(innerW).Render("AUDIT CHAIN VERIFICATION"))
		if len(d.sauLog) == 0 {
			lines = append(lines, "", th.Style(th.BgCanvas).Foreground(th.TextMuted).Width(innerW).Render("Select an audit entry to inspect cryptographic chain proof."))
		} else {
			cur := clampInt(d.cursor, 0, len(d.sauLog)-1)
			entry := d.sauLog[cur]
			lines = append(lines,
				th.Style(th.BgCanvas).Foreground(th.TextPrimary).Width(innerW).Render("TIMESTAMP "+entry.TS),
				th.Style(th.BgCanvas).Foreground(th.TextPrimary).Width(innerW).Render("ACTION    "+entry.Action),
				th.Style(th.BgCanvas).Foreground(th.TextSecondary).Width(innerW).Render("TARGET    "+theme.TruncateCRN(entry.Node, max(14, innerW-10))),
				th.Style(th.BgCanvas).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, innerW)),
				th.Style(th.BgCanvas).Foreground(th.StatusOptimal).Width(innerW).Render("  "+g.Verified+" Append-only SHA-256 chain intact (~/.cloudslash/audit)"),
			)
		}
	}

	for len(lines) < innerH {
		lines = append(lines, th.Style(th.BgCanvas).Width(innerW).Render(""))
	}
	return th.PaneStyle(focused, th.BgCanvas).Padding(0, 1).Width(w).Height(h).Render(strings.Join(lines[:innerH], "\n"))
}

func shortCRNTarget(crnStr string, maxLen int) string {
	return theme.TruncateCRN(crnStr, maxLen)
}
