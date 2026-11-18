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

	header := StyleTableHeader.Render(fmt.Sprintf("  %s %s %s %s %s",
		padCol("PLUGIN NAME", 20),
		padCol("VERSION", 10),
		padCol("RUNTIME", 12),
		padCol("SOURCE / PATH", 26),
		"STATUS"))
	lines = append(lines, header, StyleCaption.Render(rule(d.w-2)))

	if len(d.pluginRows) == 0 {
		lines = append(lines, "")
		lines = append(lines, StyleSubtitle.Render("  No out-of-process plugins installed in ~/.cloudslash/plugins/"))
		lines = append(lines, StyleCaption.Render("  CloudSlash Horizon discovers local compiled plugins and gRPC daemons automatically."))
		lines = append(lines, "")
		lines = append(lines, StyleSage.Render("  Create your own provider plugin in seconds:"))
		lines = append(lines, "    $ cs plugin create <provider> --ai")
	} else {
		for i, p := range d.pluginRows {
			cursor := "  "
			if i == d.pluginCursor {
				cursor = StyleSage.Render("> ")
			}
			status := StyleSage.Render(p.Status)
			if p.Status == "unsigned" {
				status = StyleOchre.Render("unsigned")
			}

			row := fmt.Sprintf("%s%s %s %s %s %s",
				cursor,
				padCol(truncStr(p.Name, 18), 20),
				padCol(truncStr(p.Version, 8), 10),
				padCol(truncStr(p.Type, 10), 12),
				padCol(truncStr(p.Source, 24), 26),
				status)
			if i == d.pluginCursor {
				row = StyleCursorRow.Width(d.w - 2).Render(row)
			}
			lines = append(lines, row)
		}
	}

	lines = append(lines, "")
	lines = append(lines, StyleCaption.Render(rule(d.w-2)))
	lines = append(lines, StyleCaption.Render("  [i] Install ref  ·  [u] Update  ·  [x] Uninstall  ·  [R] Rescan Plugins  ·  j/k Navigate"))

	return fitFrame(strings.Join(lines, "\n"), d.w, h)
}
