// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"fmt"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/ops"
	"github.com/DrSkyle/cloudslash/v2/pkg/tui/theme"
	"charm.land/lipgloss/v2"
)

// PluginRow aliases ops.PluginStatus for Mode 7 Plugin Manager.
type PluginRow = ops.PluginStatus

func (d Dashboard) installedPluginStatus(name string) (string, bool) {
	for _, p := range d.pluginRows {
		if strings.EqualFold(p.Name, name) {
			if strings.EqualFold(p.Status, "inactive") {
				return "inactive", true
			}
			return "active", true
		}
	}
	return "", false
}

func (d Dashboard) renderMode7(h int) string {
	if h < 1 {
		return ""
	}
	th := d.activeTheme()
	g := th.Glyphs

	// Top Segmented Switcher: [A] Installed | [B] Live Registry + Publish hint
	seg := func(idx int, label string) string {
		if d.pluginSection == idx {
			return th.Style(th.AccentMuted).Foreground(th.AccentPrimary).Bold(true).Render(g.Focus + " " + label)
		}
		return th.Style(th.BgCanvas).Foreground(th.TextSecondary).Render("  " + label)
	}
	regCount := fmt.Sprintf("%d", len(d.registryPlugins))
	if !d.registryLoaded {
		regCount = "loading"
	}
	segA := seg(0, fmt.Sprintf("[A] Installed (%d)", len(d.pluginRows)))
	segB := seg(1, fmt.Sprintf("[B] Live Registry (%s)", regCount))
	pipe := th.Style(th.BgCanvas).Foreground(th.BorderSubtle).Render(" " + g.Pipe + " ")
	pubHint := th.Style(th.BgCanvas).Foreground(th.TextMuted).Render("H Switch  ·  Publish: cs plugin publish")
	leftSegs := segA + pipe + segB
	segGap := max(1, d.w-lipglossWidth(leftSegs)-lipglossWidth(pubHint))
	topSwitcher := fitLine(leftSegs+th.Style(th.BgCanvas).Render(strings.Repeat(" ", segGap))+pubHint, d.w)
	rule := th.Style(th.BgCanvas).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, d.w))

	topLines := []string{topSwitcher, rule}
	if d.pluginInstallActive {
		topLines = append(topLines,
			th.Style(th.BgSurface).Foreground(th.AccentPrimary).Bold(true).Width(d.w).Render(" INSTALL PLUGIN  "+d.pluginInstallInput.View()+"  (Enter install · Esc cancel)"),
			rule,
		)
	} else if d.pluginConfirmUninstall && len(d.pluginRows) > 0 && d.pluginSection == 0 {
		cur := clampInt(d.pluginCursor, 0, len(d.pluginRows)-1)
		topLines = append(topLines,
			th.Style(th.StatusBlockBg).Foreground(th.StatusBlock).Bold(true).Width(d.w).Render(
				fmt.Sprintf(" %s Uninstall plugin %q? Press [x] again to confirm or [Esc] to cancel.", g.Block, d.pluginRows[cur].Name),
			),
			rule,
		)
	}

	if d.pluginSection == 1 {
		return d.renderLiveRegistryView(h, topLines, rule)
	}

	if len(d.pluginRows) == 0 {
		msg := lipgloss.JoinVertical(lipgloss.Center,
			th.Style(th.BgCanvas).Foreground(th.TextSecondary).Bold(true).Render(g.Offline+" No plugins found in ~/.cloudslash/plugins"),
			th.Style(th.BgCanvas).Foreground(th.TextMuted).Render("Press [H] to browse Live Registry, [i] to install, or [r] to reload."),
		)
		topBlock := strings.Join(topLines, "\n") + "\n"
		availH := max(1, h-len(topLines))
		return fitFrame(topBlock+lipgloss.Place(d.w, availH, lipgloss.Center, lipgloss.Center, msg,
			lipgloss.WithWhitespaceStyle(th.Style(th.BgCanvas))), d.w, h)
	}

	const footerH = 4
	tableH := max(3, h-len(topLines)-footerH)

	srcW := max(14, d.w-59)
	hdr := th.RenderRow([]theme.Cell{
		{Text: "PLUGIN", Width: 18, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
		{Text: "VERSION", Width: 10, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
		{Text: "RUNTIME", Width: 11, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
		{Text: "SOURCE / PATH", Width: srcW, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
		{Text: "STATUS", Width: 16, Align: lipgloss.Right, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
	}, th.BgCanvas, d.w, false)

	var tableLines []string
	tableLines = append(tableLines, hdr, rule)

	listH := max(1, tableH-2)
	cur := clampInt(d.pluginCursor, 0, len(d.pluginRows)-1)
	start, end := scrollWindow(cur, len(d.pluginRows), listH)

	for i := start; i < end; i++ {
		p := d.pluginRows[i]
		sel := i == cur
		rowBg := th.BgCanvas
		if sel {
			rowBg = th.BgSelection
		}
		prefix := "  "
		if sel {
			prefix = g.Focus + " "
		}

		runtime := nonEmptyOr(p.Type, "gRPC")

		statusKey := "READY"
		statusLabel := nonEmptyOr(p.Status, "active")
		if strings.EqualFold(statusLabel, "loaded") || strings.EqualFold(statusLabel, "installed") {
			statusLabel = "active"
		}
		for _, od := range d.pluginOutdated {
			if od.Name == p.Name && od.Latest != "" && od.Latest != od.Current {
				statusKey = "UPDATE"
				statusLabel = "update " + od.Latest
				break
			}
		}
		if d.pluginBusy && sel {
			statusLabel = d.spinner.View() + " checking"
		}
		_, stFg, stBg := th.StatusBadge(statusKey, sel)
		stText := g.Optimal + " " + statusLabel
		if strings.EqualFold(statusLabel, "inactive") {
			stFg = th.TextMuted
			stBg = rowBg
			stText = g.Offline + " inactive"
		} else if statusKey == "UPDATE" {
			stText = g.Flag + " " + statusLabel
		}

		tableLines = append(tableLines, th.RenderRow([]theme.Cell{
			{Text: prefix + theme.Sanitize(p.Name), Width: 18, Style: th.Style(rowBg).Foreground(th.TextPrimary).Bold(sel)},
			{Text: nonEmptyOr(p.Version, "v1.0.0"), Width: 10, Style: th.Style(rowBg).Foreground(th.TextSecondary)},
			{Text: "[" + runtime + "]", Width: 11, Style: th.Style(th.AccentMuted).Foreground(th.AccentPrimary), KeepBg: true},
			{Text: theme.TruncateCRN(nonEmptyOr(p.Source, "local"), srcW), Width: srcW, Style: th.Style(rowBg).Foreground(th.TextSecondary)},
			{Text: stText, Width: 16, Align: lipgloss.Right, Style: th.Style(stBg).Foreground(stFg).Bold(true), KeepBg: sel},
		}, rowBg, d.w, sel))
	}

	for len(tableLines) < tableH {
		tableLines = append(tableLines, th.Style(th.BgCanvas).Width(d.w).Render(""))
	}

	selP := d.pluginRows[cur]
	innerW := max(24, d.w-4)
	var footLines []string
	if d.pluginLogsOpen {
		footLines = []string{
			th.Style(th.BgSurface).Foreground(th.AccentPrimary).Bold(true).Width(innerW).Render(fitLine("PLUGIN STDERR RING BUFFER · "+theme.Sanitize(selP.Name)+"  ([l] close)", innerW)),
			th.Style(th.BgSurface).Foreground(th.TextMuted).Width(innerW).Render(fitLine("  No stderr errors captured in ring buffer (plugin stdout/stderr isolated from alt-screen).", innerW)),
		}
	} else {
		authInfo := ops.InspectPluginAuth(selP.Name)
		sandboxSpec := strings.Join(authInfo.AllowedEnv, ", ")
		footLines = []string{
			th.Style(th.BgSurface).Foreground(th.TextPrimary).Bold(true).Width(innerW).Render(
				fitLine(fmt.Sprintf("PLUGIN DETAIL · %s · Env Sandbox [%s]  ([Space] Toggle · [a] Auth)", theme.Sanitize(selP.Name), sandboxSpec), innerW),
			),
			th.Style(th.BgSurface).Foreground(th.TextSecondary).Width(innerW).Render(
				fitLine(fmt.Sprintf("  Connect: %s  ·  [h] Registry  [i] Install  [o] Outdated  [u] Update  [x] Uninstall", ops.PluginConnectHint(selP.Name)), innerW),
			),
		}
	}
	footer := th.PaneStyle(false, th.BgSurface).Padding(0, 1).Width(d.w).Height(footerH).Render(strings.Join(footLines, "\n"))

	out := strings.Join(append(topLines, tableLines[:tableH]...), "\n") + "\n" + footer
	return fitFrame(out, d.w, h)
}

func (d Dashboard) renderLiveRegistryView(h int, topLines []string, rule string) string {
	th := d.activeTheme()
	g := th.Glyphs
	topBlock := strings.Join(topLines, "\n") + "\n"
	availH := max(1, h-len(topLines))

	if !d.registryLoaded {
		msg := th.Style(th.BgCanvas).Foreground(th.StatusInfo).Bold(true).Render(d.spinner.View() + " Fetching live catalog from registry.cloudslash.dev...")
		return fitFrame(topBlock+lipgloss.Place(d.w, availH, lipgloss.Center, lipgloss.Center, msg,
			lipgloss.WithWhitespaceStyle(th.Style(th.BgCanvas))), d.w, h)
	}
	if d.registryErr != "" {
		msg := lipgloss.JoinVertical(lipgloss.Center,
			th.Style(th.BgCanvas).Foreground(th.StatusBlock).Bold(true).Render(g.Block+" Registry fetch failed: "+theme.Sanitize(d.registryErr)),
			th.Style(th.BgCanvas).Foreground(th.TextMuted).Render("Press [r] to retry, or [H] to return to Installed plugins."),
		)
		return fitFrame(topBlock+lipgloss.Place(d.w, availH, lipgloss.Center, lipgloss.Center, msg,
			lipgloss.WithWhitespaceStyle(th.Style(th.BgCanvas))), d.w, h)
	}
	if len(d.registryPlugins) == 0 {
		msg := th.Style(th.BgCanvas).Foreground(th.TextMuted).Render(g.Offline + " Live registry returned 0 plugins. Press [r] to refresh.")
		return fitFrame(topBlock+lipgloss.Place(d.w, availH, lipgloss.Center, lipgloss.Center, msg,
			lipgloss.WithWhitespaceStyle(th.Style(th.BgCanvas))), d.w, h)
	}

	const footerH = 4
	tableH := max(3, availH-footerH)
	descW := max(14, d.w-70)
	hdr := th.RenderRow([]theme.Cell{
		{Text: "PLUGIN", Width: 18, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
		{Text: "VERSION", Width: 9, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
		{Text: "TYPE", Width: 11, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
		{Text: "DESCRIPTION", Width: descW, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
		{Text: "STATUS", Width: 14, Align: lipgloss.Right, Style: th.Style(th.BgCanvas).Foreground(th.TextMuted)},
	}, th.BgCanvas, d.w, false)

	var tableLines []string
	tableLines = append(tableLines, hdr, rule)
	listH := max(1, tableH-2)
	cur := clampInt(d.registryCursor, 0, len(d.registryPlugins)-1)
	start, end := scrollWindow(cur, len(d.registryPlugins), listH)
	for i := start; i < end; i++ {
		p := d.registryPlugins[i]
		sel := i == cur
		rowBg := th.BgCanvas
		if sel {
			rowBg = th.BgSelection
		}
		prefix := "  "
		if sel {
			prefix = g.Focus + " "
		}

		stTxt := "[Enter] install"
		stFg := th.AccentPrimary
		stBg := rowBg
		keepBg := false
		if st, ok := d.installedPluginStatus(p.Name); ok {
			if st == "inactive" {
				stTxt = g.Offline + " inactive"
				stFg = th.TextMuted
			} else {
				stTxt = g.Optimal + " active"
				stFg = th.StatusOptimal
				if sel {
					stBg = th.StatusOptimalBg
					keepBg = true
				}
			}
		}

		tableLines = append(tableLines, th.RenderRow([]theme.Cell{
			{Text: prefix + theme.Sanitize(p.Name), Width: 18, Style: th.Style(rowBg).Foreground(th.TextPrimary).Bold(sel)},
			{Text: nonEmptyOr(p.Version, "latest"), Width: 9, Style: th.Style(rowBg).Foreground(th.TextSecondary)},
			{Text: "[" + nonEmptyOr(p.Type, "plugin") + "]", Width: 11, Style: th.Style(th.AccentMuted).Foreground(th.AccentPrimary), KeepBg: true},
			{Text: theme.Sanitize(p.Description), Width: descW, Style: th.Style(rowBg).Foreground(th.TextSecondary)},
			{Text: stTxt, Width: 14, Align: lipgloss.Right, Style: th.Style(stBg).Foreground(stFg).Bold(true), KeepBg: keepBg},
		}, rowBg, d.w, sel))
	}
	for len(tableLines) < tableH {
		tableLines = append(tableLines, th.Style(th.BgCanvas).Width(d.w).Render(""))
	}

	selP := d.registryPlugins[cur]
	innerW := max(24, d.w-4)
	actionHint := "Enter Install"
	if st, ok := d.installedPluginStatus(selP.Name); ok {
		actionHint = "Installed (" + st + ") · Space/Enter Toggle Active/Inactive"
	}
	footLines := []string{
		th.Style(th.BgSurface).Foreground(th.TextPrimary).Bold(true).Width(innerW).Render(fitLine("REGISTRY PLUGIN · "+theme.Sanitize(selP.Name)+"  ("+actionHint+")", innerW)),
		th.Style(th.BgSurface).Foreground(th.TextSecondary).Width(innerW).Render(fitLine("  Repo: "+nonEmptyOr(selP.Repository, "registry.cloudslash.dev")+"  ·  Publish yours: cs plugin publish --version=v1.0.0", innerW)),
	}
	footer := th.PaneStyle(false, th.BgSurface).Padding(0, 1).Width(d.w).Height(footerH).Render(strings.Join(footLines, "\n"))
	return fitFrame(topBlock+strings.Join(tableLines[:tableH], "\n")+"\n"+footer, d.w, h)
}
