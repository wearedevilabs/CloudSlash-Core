// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"fmt"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/ops"
)

// ── Mode 7 — Plugins ──────────────────────────────────────────────────────────

type PluginRow = ops.PluginStatus

func (d Dashboard) renderMode7(h int) string {
	var lines []string
	lines = append(lines, StyleBoldWhite.Render("UNIVERSAL PLUGIN ARCHITECTURE · ISOLATED RUNTIMES"))
	lines = append(lines, StyleCaption.Render(rule(d.w-2)))

	// Build outdated lookup map so available upgrades show inline.
	outdatedMap := make(map[string]ops.OutdatedItem, len(d.pluginOutdated))
	for _, item := range d.pluginOutdated {
		outdatedMap[item.Name] = item
	}

	if d.pluginInstallActive {
		lines = append(lines,
			StyleOchre.Render("  Install plugin (Enter to install · Esc to cancel):"),
			"  "+d.pluginInstallInput.View(),
			StyleCaption.Render(rule(d.w-2)),
		)
	} else if d.pluginConfirmUninstall {
		name := d.selectedPluginName()
		lines = append(lines,
			StyleTerracotta.Render(fmt.Sprintf("  Confirm uninstall of %q? Press [x] again to remove, or [Esc] to cancel.", name)),
			StyleCaption.Render(rule(d.w-2)),
		)
	} else if d.pluginBusy {
		lines = append(lines,
			StyleOchre.Render("  Plugin operation in progress..."),
			StyleCaption.Render(rule(d.w-2)),
		)
	}

	header := StyleTableHeader.Render(fmt.Sprintf("  %s %s %s %s %s",
		padCol("PLUGIN NAME", 20),
		padCol("VERSION", 12),
		padCol("RUNTIME", 12),
		padCol("SOURCE / PATH", 26),
		"STATUS"))
	lines = append(lines, header, StyleCaption.Render(rule(d.w-2)))

	if len(d.pluginRows) == 0 {
		lines = append(lines, "")
		lines = append(lines, StyleSubtitle.Render("  No out-of-process plugins installed in ~/.cloudslash/plugins/"))
		lines = append(lines, StyleCaption.Render("  All sources, analyzers, and actions are supplied by installed plugins."))
		lines = append(lines, "")
		lines = append(lines, StyleSage.Render("  Install or scaffold a plugin:"))
		lines = append(lines, "    [i]  Install from registry or github:owner/repo")
		lines = append(lines, "    $ cs plugin create <name>")
	} else {
		listH := max(1, h-len(lines)-3)
		start, end := scrollWindow(d.pluginCursor, len(d.pluginRows), listH)
		for i := start; i < end; i++ {
			p := d.pluginRows[i]
			cursor := "  "
			if i == d.pluginCursor {
				cursor = StyleSage.Render("> ")
			}
			status := StyleSage.Render(p.Status)
			if p.Status == "unsigned" {
				status = StyleOchre.Render("unsigned")
			}
			if item, ok := outdatedMap[p.Name]; ok && item.Latest != "" {
				status = StyleOchre.Render(fmt.Sprintf("update -> %s", item.Latest))
			}

			row := fmt.Sprintf("%s%s %s %s %s %s",
				cursor,
				padCol(truncStr(p.Name, 18), 20),
				padCol(truncStr(p.Version, 10), 12),
				padCol(truncStr(p.Type, 10), 12),
				padCol(truncStr(p.Source, 24), 26),
				status)
			if i == d.pluginCursor {
				row = StyleCursorRow.Width(max(1, d.w-2)).Render(row)
			}
			lines = append(lines, row)
		}
	}

	lines = append(lines, "")
	lines = append(lines, StyleCaption.Render(rule(d.w-2)))
	lines = append(lines, StyleCaption.Render("  [i] Install  ·  [o] Outdated  ·  [u] Update  ·  [U] Update All  ·  [x] Uninstall  ·  [r] Reload"))

	return fitFrame(strings.Join(lines, "\n"), d.w, h)
}
