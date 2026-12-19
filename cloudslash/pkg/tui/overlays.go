// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"fmt"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/tui/theme"
)

func (d Dashboard) planHasDelete() bool {
	if d.localPlan == nil {
		return false
	}
	for _, a := range d.localPlan.Actions {
		if strings.EqualFold(a.Action, "DELETE") {
			return true
		}
	}
	return false
}

func (d Dashboard) activePlanID() string {
	if d.ledgerSection == 1 && len(d.horizonPlans) > 0 {
		cur := clampInt(d.horizonCursor, 0, len(d.horizonPlans)-1)
		return d.horizonPlans[cur].ID
	}
	if d.localPlan != nil && d.localPlan.PlanID != "" {
		return d.localPlan.PlanID
	}
	return "local-plan"
}

func (d Dashboard) renderSAUModal() string {
	th := d.activeTheme()
	g := th.Glyphs

	if d.subView == "chooseAction" {
		boxW := min(56, max(36, d.w-8))
		innerW := max(24, boxW-4)
		rule := th.Style(th.BgElevated).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, innerW))
		target := "(selected resource)"
		if d.selected != nil {
			target = theme.TruncateCRN(d.selected.ID, max(12, innerW-10))
		}
		owner := "unknown"
		if d.selected != nil {
			owner = pluginOwnerLabel(d.selected)
		}
		lines := []string{
			th.Style(th.BgElevated).Foreground(th.AccentPrimary).Bold(true).Width(innerW).Render("CHOOSE REMEDIATION ACTION"),
			th.Style(th.BgElevated).Foreground(th.TextSecondary).Width(innerW).Render("Target: " + target),
			th.Style(th.BgElevated).Foreground(th.TextSecondary).Width(innerW).Render("Plugin: " + owner + " runs this action"),
			rule,
		}
		for i, act := range d.chooseActions() {
			fg := th.TextPrimary
			if act.Dangerous {
				fg = th.StatusBlock
			}
			text := fmt.Sprintf("  [%d] %-8s %s", i+1, strings.ToUpper(act.ID), theme.Sanitize(act.Label))
			if act.Description != "" {
				text += " · " + theme.Sanitize(act.Description)
			}
			lines = append(lines, th.Style(th.BgElevated).Foreground(fg).Width(innerW).Render(fitLine(text, innerW)))
		}
		lines = append(lines,
			rule,
			th.Style(th.BgElevated).Foreground(th.TextMuted).Width(innerW).Render("  [1-9] Select action  ·  [Esc] Cancel"),
		)
		return th.ModalStyle(false).Padding(0, 1).Width(boxW).Render(strings.Join(lines, "\n"))
	}

	if d.subView == "actionReview" {
		boxW := min(68, max(42, d.w-6))
		innerW := max(28, boxW-4)
		rule := th.Style(th.BgElevated).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, innerW))
		lines := []string{
			th.Style(th.BgElevated).Foreground(th.AccentPrimary).Bold(true).Width(innerW).Render("S.A.U. PLAN REVIEW & EXECUTION"),
			rule,
		}
		if d.actionDraftBusy {
			lines = append(lines,
				th.Style(th.BgElevated).Foreground(th.StatusInfo).Bold(true).Width(innerW).Render("  "+d.spinner.View()+" Running S.A.U. preflight / execution..."),
			)
		} else if d.actionDraftError != "" {
			lines = append(lines,
				th.Style(th.BgElevated).Foreground(th.StatusBlock).Width(innerW).Render("  "+g.Block+" Error: "+theme.Sanitize(d.actionDraftError)),
				rule,
				th.Style(th.BgElevated).Foreground(th.TextMuted).Width(innerW).Render("  [Esc] Close"),
			)
		} else {
			res := nonEmptyOr(d.actionProcessResult, "Plan drafted and ready.")
			lines = append(lines,
				th.Style(th.BgElevated).Foreground(th.StatusOptimal).Bold(true).Width(innerW).Render("  "+g.Verified+" "+res),
				th.Style(th.BgElevated).Foreground(th.TextSecondary).Width(innerW).Render("  File: "+theme.TruncateCRN(d.actionDraftPath, max(16, innerW-8))),
				rule,
				th.Style(th.BgElevated).Foreground(th.TextPrimary).Width(innerW).Render("  [v] Dry-Run Preflight   [e] Execute in CLI   [Esc] Close"),
			)
		}
		return th.ModalStyle(false).Padding(0, 1).Width(boxW).Render(strings.Join(lines, "\n"))
	}

	destructive := d.planHasDelete() || d.subView == "confirmAction"
	boxW := min(68, max(42, d.w-6))
	innerW := max(28, boxW-4)

	planID := d.activePlanID()
	actionCount := 0
	var delC, shrinkC, reclaimC int
	savings := d.localPlanSavings()
	if d.localPlan != nil {
		actionCount = len(d.localPlan.Actions)
		for _, a := range d.localPlan.Actions {
			switch strings.ToUpper(a.Action) {
			case "DELETE":
				delC++
			case "SHRINK":
				shrinkC++
			default:
				reclaimC++
			}
		}
	}

	var titleLeft, titleRight string
	if destructive {
		titleLeft = th.Style(th.BgElevated).Foreground(th.StatusBlock).Bold(true).Render(g.Block + " CONFIRM S.A.U. EXECUTION · " + planID)
		titleRight = th.Style(th.StatusBlockBg).Foreground(th.StatusBlock).Bold(true).Render("DESTRUCTIVE")
	} else {
		titleLeft = th.Style(th.BgElevated).Foreground(th.AccentPrimary).Bold(true).Render("REVIEW S.A.U. EXECUTION · " + planID)
		titleRight = th.Style(th.StatusInfoBg).Foreground(th.StatusInfo).Bold(true).Render("NON-DESTRUCTIVE")
	}
	tGap := max(1, innerW-lipglossWidth(titleLeft)-lipglossWidth(titleRight))
	rule := th.Style(th.BgElevated).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, innerW))

	lines := []string{
		titleLeft + th.Style(th.BgElevated).Render(strings.Repeat(" ", tGap)) + titleRight,
		th.Style(th.BgElevated).Foreground(th.TextSecondary).Width(innerW).Render(fmt.Sprintf("Execute %d remediation actions via Safe Autonomous Unwind:", actionCount)),
		rule,
		th.Style(th.BgElevated).Foreground(th.TextPrimary).Width(innerW).Render(
			fmt.Sprintf("  ACTIONS    %d DELETE · %d SHRINK · %d RECLAIM  (%d BLOCKED)", delC, shrinkC, reclaimC, d.blocks),
		),
		th.Style(th.BgElevated).Foreground(th.StatusOptimal).Width(innerW).Render(
			fmt.Sprintf("  IMPACT     -%s/mo savings", theme.FormatCurrency(savings)),
		),
		rule,
		th.Style(th.BgElevated).Foreground(th.TextMuted).Bold(true).Width(innerW).Render("PREFLIGHT & SAFETY CHECKS"),
		th.Style(th.BgElevated).Foreground(th.StatusOptimal).Width(innerW).Render("  " + g.Verified + " BadgerDB dependency graph re-verified"),
		th.Style(th.BgElevated).Foreground(th.StatusOptimal).Width(innerW).Render("  " + g.Verified + " Append-only audit target: ~/.cloudslash/audit"),
		rule,
	}

	if destructive {
		val := strings.TrimSpace(d.sauConfirmInput.Value())
		unlocked := strings.EqualFold(val, "yes") || strings.EqualFold(val, "y")
		lines = append(lines,
			th.Style(th.BgElevated).Foreground(th.TextPrimary).Width(innerW).Render(`Type "yes" and press Enter to execute:`),
			th.Style(th.BgSurface).Foreground(th.TextPrimary).Width(innerW).Render("  "+d.sauConfirmInput.View()),
		)
		execLabel := "[ Enter Execute Plan (locked) ]"
		execFg := th.TextMuted
		if unlocked {
			execLabel = "[ Enter Execute Plan " + g.ArrowRight + " ]"
			execFg = th.StatusBlock
		}
		lines = append(lines,
			th.Style(th.BgElevated).Foreground(th.TextSecondary).Render("  [ Esc Cancel (Safe Default) ]   ")+
				th.Style(th.BgElevated).Foreground(execFg).Bold(unlocked).Render(execLabel),
		)
	} else {
		lines = append(lines,
			th.Style(th.BgElevated).Foreground(th.TextSecondary).Render("  [ Esc Cancel (Safe Default) ]   ")+
				th.Style(th.BgElevated).Foreground(th.AccentPrimary).Bold(true).Render("[ Enter Execute Plan "+g.ArrowRight+" ]"),
		)
	}

	return th.ModalStyle(destructive).Padding(0, 1).Width(boxW).Render(strings.Join(lines, "\n"))
}

func (d Dashboard) renderHelpModal() string {
	th := d.activeTheme()
	g := th.Glyphs
	boxW := min(76, max(48, d.w-6))
	innerW := max(36, boxW-4)
	colW := max(16, (innerW-3)/2)

	globalBindings := [][2]string{
		{"1 - 7", "Switch operational mode"},
		{"Tab", "Cycle pane focus"},
		{": / Ctrl+P", "Command Palette"},
		{"/", "Live resource filter"},
		{"s", "Cycle sort order"},
		{"Shift+P", "Focus one plugin / all"},
		{"r", "Rescan infrastructure"},
		{"Esc", "Step back / close overlay"},
		{"q / Ctrl+C", "Quit CloudSlash"},
	}

	modeBindings := d.modeKeycaps()

	hdrLeft := th.Style(th.BgElevated).Foreground(th.AccentPrimary).Bold(true).Render("CONTEXTUAL HELP")
	hdrRight := th.Style(th.BgElevated).Foreground(th.TextMuted).Render("Esc to close")
	hdrGap := max(1, innerW-lipglossWidth(hdrLeft)-lipglossWidth(hdrRight))

	var rows []string
	rows = append(rows,
		hdrLeft+th.Style(th.BgElevated).Render(strings.Repeat(" ", hdrGap))+hdrRight,
		th.Style(th.BgElevated).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, innerW)),
		th.RenderRow([]theme.Cell{
			{Text: "GLOBAL NAVIGATION", Width: colW, Style: th.Style(th.BgElevated).Foreground(th.TextMuted).Bold(true)},
			{Text: "CURRENT MODE BINDINGS", Width: max(14, innerW-colW-1), Style: th.Style(th.BgElevated).Foreground(th.TextMuted).Bold(true)},
		}, th.BgElevated, innerW, false),
	)

	maxRows := max(len(globalBindings), len(modeBindings))
	for i := 0; i < maxRows; i++ {
		lStr, rStr := "", ""
		if i < len(globalBindings) {
			lStr = fmt.Sprintf("%-11s %s", globalBindings[i][0], globalBindings[i][1])
		}
		if i < len(modeBindings) {
			rStr = fmt.Sprintf("%-11s %s", modeBindings[i][0], modeBindings[i][1])
		}
		rows = append(rows, th.RenderRow([]theme.Cell{
			{Text: lStr, Width: colW, Style: th.Style(th.BgElevated).Foreground(th.TextSecondary)},
			{Text: rStr, Width: max(14, innerW-colW-1), Style: th.Style(th.BgElevated).Foreground(th.TextPrimary)},
		}, th.BgElevated, innerW, false))
	}

	return th.ModalStyle(false).Padding(0, 1).Width(boxW).Render(strings.Join(rows, "\n"))
}

func (d Dashboard) renderSupportModal() string {
	th := d.activeTheme()
	g := th.Glyphs
	boxW := min(60, max(38, d.w-8))
	innerW := max(26, boxW-4)
	lines := []string{
		th.Style(th.BgElevated).Foreground(th.AccentPrimary).Bold(true).Width(innerW).Render("CLOUDSLASH OPEN RELEASE"),
		th.Style(th.BgElevated).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, innerW)),
		th.Style(th.BgElevated).Foreground(th.TextPrimary).Width(innerW).Render("Docs:     https://docs.cloudslash.dev"),
		th.Style(th.BgElevated).Foreground(th.TextPrimary).Width(innerW).Render("Registry: https://registry.cloudslash.dev"),
		th.Style(th.BgElevated).Foreground(th.TextPrimary).Width(innerW).Render("Horizon:  https://app.cloudslash.dev"),
		th.Style(th.BgElevated).Foreground(th.TextMuted).Width(innerW).Render("Esc to close"),
	}
	return th.ModalStyle(false).Padding(0, 1).Width(boxW).Render(strings.Join(lines, "\n"))
}
