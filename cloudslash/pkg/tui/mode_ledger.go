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
	lines = append(lines, StyleBoldWhite.Render("STAGED REMEDIATION PLANS & AUDIT LEDGER"))
	lines = append(lines, StyleCaption.Render(rule(d.w-2)))

	actionCount := 0
	if d.localPlan != nil {
		actionCount = len(d.localPlan.Actions)
	}
	policyMode := "Advisory"
	if d.enforce {
		policyMode = "Enforcing"
	}

	horizonBadge := StyleCaption.Render("Horizon: local")
	if d.horizonLoggedIn {
		if d.horizonLastSnap != "" {
			horizonBadge = StyleSage.Render("Horizon: synced (" + truncStr(d.horizonLastSnap, 14) + ")")
		} else {
			horizonBadge = StyleSage.Render("Horizon: connected")
		}
	}

	banner := fmt.Sprintf("  %s  ·  %s  ·  %s  ·  Mode: %s  ·  %s",
		StyleSage.Render(fmt.Sprintf("%d staged", actionCount)),
		StyleOchre.Render(fmt.Sprintf("%d blocks", len(d.blocked))),
		StyleTerracotta.Render(fmt.Sprintf("$%.2f/mo", d.savings)),
		StyleBoldWhite.Render(policyMode),
		horizonBadge)
	lines = append(lines, banner, "")

	// Section 1: Staged local remediation plan actions
	lines = append(lines, StyleBoldWhite.Render("  STAGED PLAN ACTIONS (DERIVED FROM CURRENT SNAPSHOT)"))
	lines = append(lines, StyleCaption.Render(rule(d.w-2)))

	planHeader := StyleTableHeader.Render(fmt.Sprintf("  %s %s %s %s %s",
		padCol("ACTION", 10),
		padCol("TARGET RESOURCE", 34),
		padCol("TYPE", 16),
		padCol("EST. SAVINGS", 14),
		"REASON"))
	lines = append(lines, planHeader)

	availH := max(6, h-len(lines)-10)
	planH := max(2, (availH*45)/100)
	horizonH := max(2, (availH*25)/100)
	auditH := max(2, availH-planH-horizonH)

	if d.localPlan == nil || len(d.localPlan.Actions) == 0 {
		lines = append(lines, StyleSubtitle.Render("  No remediation actions staged. Press [p] to derive a local plan from active findings."))
	} else {
		start, end := scrollWindow(d.planCursor, len(d.localPlan.Actions), planH)
		for i := start; i < end; i++ {
			act := d.localPlan.Actions[i]
			prefix := "  "
			if i == d.planCursor {
				prefix = StyleSage.Render("> ")
			}
			verbStyle := StyleTerracotta
			if act.Action == "stop" {
				verbStyle = StyleOchre
			}
			reason := act.Reason
			if reason == "" {
				reason = "flagged finding"
			}
			row := fmt.Sprintf("%s%s %s %s %s %s",
				prefix,
				padCol(verbStyle.Render(strings.ToUpper(act.Action)), 10),
				padCol(shortCRNTarget(act.CRN, 32), 34),
				padCol(truncStr(act.ResourceType, 14), 16),
				padCol(fmt.Sprintf("$%.2f/mo", act.EstCostSavingsUSD), 14),
				truncStr(reason, max(10, d.w-80)))
			if i == d.planCursor {
				row = StyleCursorRow.Width(max(1, d.w-2)).Render(row)
			}
			lines = append(lines, row)
		}
	}

	// Section 2: Horizon SaaS Signed Plan Handoffs (GET /v1/plans)
	focusHorizon := (d.horizonFocus || actionCount == 0) && len(d.horizonPlans) > 0
	horizonTitle := "  HORIZON SAAS SIGNED PLAN HANDOFFS"
	if focusHorizon {
		horizonTitle += " [ACTIVE]"
	}
	lines = append(lines, "", StyleIndigo.Render(horizonTitle))
	lines = append(lines, StyleCaption.Render(rule(d.w-2)))
	switch {
	case d.horizonPlanErr != "":
		lines = append(lines, StyleOchre.Render("  Horizon plans unavailable: "+truncStr(d.horizonPlanErr, max(20, d.w-32))))
	case !d.horizonLoggedIn:
		lines = append(lines, StyleSubtitle.Render("  Local mode — run 'cs login' then press [S] to sync snapshots and [f] to fetch signed Horizon plans."))
	case len(d.horizonPlans) == 0:
		lines = append(lines, StyleSubtitle.Render("  Connected to Horizon · no signed plan handoffs queued. Press [S] to sync snapshot or [f] to refresh."))
	default:
		hpHeader := StyleTableHeader.Render(fmt.Sprintf("  %s %s %s %s %s",
			padCol("PLAN ID", 22),
			padCol("STATE", 19),
			padCol("CHANGES", 9),
			padCol("ASSIGNEE", 18),
			"EXPIRES"))
		lines = append(lines, hpHeader)
		startH, endH := scrollWindow(d.horizonCursor, len(d.horizonPlans), horizonH)
		for i := startH; i < endH; i++ {
			hp := d.horizonPlans[i]
			state := hp.ExecutionState
			if state == "" {
				state = hp.Status
			}
			stateStyle := StyleSlateBlue
			switch state {
			case "pending_execution":
				stateStyle = StyleOchre
			case "executed_immutable":
				stateStyle = StyleSage
			case "expired", "failed":
				stateStyle = StyleTerracotta
			}
			assignee := "Unassigned"
			if hp.AssigneeName != "" {
				assignee = hp.AssigneeName
			} else if hp.AssigneeID != "" {
				assignee = hp.AssigneeID
			}
			changes := "—"
			if hp.ActionCount > 0 {
				changes = fmt.Sprintf("%d", hp.ActionCount)
			}
			exp := "—"
			if !hp.ExpiresAt.IsZero() {
				exp = hp.ExpiresAt.Format("01-02 15:04")
			}
			prefix := "  "
			if i == d.horizonCursor {
				prefix = StyleSage.Render("> ")
			}
			row := fmt.Sprintf("%s%s %s %s %s %s",
				prefix,
				padCol(truncStr(hp.ID, 20), 22),
				padCol(stateStyle.Render(state), 19),
				padCol(changes, 9),
				padCol(truncStr(assignee, 16), 18),
				exp)
			if focusHorizon && i == d.horizonCursor {
				row = StyleCursorRow.Width(max(1, d.w-2)).Render(row)
			}
			lines = append(lines, row)
		}
		if d.horizonCursor >= 0 && d.horizonCursor < len(d.horizonPlans) {
			sel := d.horizonPlans[d.horizonCursor]
			if sel.AssignmentNote != "" {
				lines = append(lines, StyleSubtitle.Render("  Note: \""+truncStr(sel.AssignmentNote, max(20, d.w-14))+"\""))
			}
		}
	}

	// Section 3: Local tamper-evident audit ledger (~/.cloudslash/audit)
	lines = append(lines, "", StyleBoldWhite.Render("  LOCAL AUDIT LEDGER (~/.cloudslash/audit)"))
	lines = append(lines, StyleCaption.Render(rule(d.w-2)))

	logHeader := StyleTableHeader.Render(fmt.Sprintf("  %s %s %s %s",
		padCol("TIME", 13),
		padCol("ACTION", 11),
		padCol("TARGET RESOURCE", 36),
		"OUTCOME / REASON"))
	lines = append(lines, logHeader)

	if len(d.sauLog) == 0 {
		lines = append(lines, StyleSubtitle.Render("  No local audit events recorded yet. Executed actions are logged here automatically."))
	} else {
		for i := 0; i < len(d.sauLog) && i < auditH; i++ {
			entry := d.sauLog[i]
			lines = append(lines, fmt.Sprintf("  %s %s %s %s",
				padCol(entry.TS, 13),
				padCol(StyleSage.Render(entry.Action), 11),
				padCol(shortCRNTarget(entry.Node, 34), 36),
				StyleCaption.Render(truncStr(entry.Rule, max(10, d.w-66)))))
		}
	}

	lines = append(lines, "", StyleCaption.Render("  [H] Switch focus  ·  [p] Local plan  ·  [S] Sync Horizon  ·  [f] Fetch plans  ·  [R] Dry-run plan  ·  [X] Apply plan  ·  [h] Audit"))

	return fitFrame(strings.Join(lines, "\n"), d.w, h)
}

func shortCRNTarget(crnStr string, maxLen int) string {
	s := strings.TrimPrefix(crnStr, "crn:devi:")
	if len(s) <= maxLen {
		return s
	}
	if maxLen <= 3 {
		return s[len(s)-maxLen:]
	}
	return "..." + s[len(s)-(maxLen-3):]
}
