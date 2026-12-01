// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"fmt"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/tui/theme"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

type paletteCommand struct {
	ID       string
	Label    string
	Hint     string
	Category string
}

var allPaletteCommands = []paletteCommand{
	{ID: "action:auto", Label: "Let CloudSlash Decide (Autonomous S.A.U. Batch)", Hint: "A", Category: "ACTION"},
	{ID: "action:plan", Label: "Build local remediation plan", Hint: "p", Category: "ACTION"},
	{ID: "mode:overview", Label: "Go to Overview", Hint: "1", Category: "MODE"},
	{ID: "mode:resources", Label: "Go to Resources & Inspector", Hint: "2", Category: "MODE"},
	{ID: "mode:waste", Label: "Go to Waste & Sprawl", Hint: "3", Category: "MODE"},
	{ID: "mode:carbon", Label: "Go to Carbon (ISO/IEC 21031)", Hint: "4", Category: "MODE"},
	{ID: "mode:topology", Label: "Go to Topology & Links", Hint: "5", Category: "MODE"},
	{ID: "mode:plans", Label: "Go to Plans & Audit Ledger", Hint: "6", Category: "MODE"},
	{ID: "mode:plugins", Label: "Go to Plugin Manager", Hint: "7", Category: "MODE"},
	{ID: "action:filter", Label: "Filter / Search Resources", Hint: "/", Category: "ACTION"},
	{ID: "action:sort", Label: "Cycle Sort Order (cost / name / status)", Hint: "s", Category: "ACTION"},
	{ID: "action:sync", Label: "Sync local snapshot to Horizon", Hint: "S", Category: "SYNC"},
	{ID: "action:fetch", Label: "Fetch Horizon signed plan handoffs", Hint: "f", Category: "SYNC"},
	{ID: "action:csv", Label: "Export filtered findings to CSV", Hint: "x", Category: "ACTION"},
	{ID: "action:help", Label: "Toggle Contextual Help", Hint: "?", Category: "HELP"},
	{ID: "action:quit", Label: "Quit CloudSlash TUI", Hint: "q", Category: "SYSTEM"},
}

func (d Dashboard) filteredPaletteCommands() []paletteCommand {
	q := strings.ToLower(strings.TrimSpace(d.paletteQuery))
	if q == "" {
		return allPaletteCommands
	}
	out := make([]paletteCommand, 0, len(allPaletteCommands))
	for _, cmd := range allPaletteCommands {
		hay := strings.ToLower(cmd.Label + " " + cmd.Category + " " + cmd.Hint)
		if strings.Contains(hay, q) {
			out = append(out, cmd)
		}
	}
	return out
}

func (d Dashboard) updatePalette(msg tea.KeyPressMsg, cmds *[]tea.Cmd) (Dashboard, tea.Cmd) {
	items := d.filteredPaletteCommands()
	switch msg.String() {
	case "esc", "ctrl+p":
		d.paletteOpen = false
		d.paletteQuery = ""
		d.paletteCursor = 0
		return d, nil
	case "up", "ctrl+k":
		if len(items) > 0 && d.paletteCursor > 0 {
			d.paletteCursor--
		}
		return d, nil
	case "down", "ctrl+j":
		if len(items) > 0 && d.paletteCursor < len(items)-1 {
			d.paletteCursor++
		}
		return d, nil
	case "backspace":
		if len(d.paletteQuery) > 0 {
			r := []rune(d.paletteQuery)
			d.paletteQuery = string(r[:len(r)-1])
			d.paletteCursor = 0
		}
		return d, nil
	case "enter":
		d.paletteOpen = false
		d.paletteQuery = ""
		if len(items) == 0 {
			return d, nil
		}
		idx := clampInt(d.paletteCursor, 0, len(items)-1)
		d.paletteCursor = 0
		return d.executePaletteCommand(items[idx].ID, cmds)
	default:
		if msg.Text != "" {
			d.paletteQuery += msg.Text
			d.paletteCursor = 0
		}
		return d, nil
	}
}

func (d Dashboard) executePaletteCommand(id string, cmds *[]tea.Cmd) (Dashboard, tea.Cmd) {
	switch id {
	case "mode:overview":
		d.switchToMode(ModeOverview, cmds)
	case "mode:resources":
		d.switchToMode(ModeResources, cmds)
	case "mode:waste":
		d.switchToMode(ModeWaste, cmds)
	case "mode:carbon":
		d.switchToMode(ModeCarbon, cmds)
	case "mode:topology":
		d.switchToMode(ModeTopology, cmds)
	case "mode:plans":
		d.switchToMode(ModeLedger, cmds)
	case "mode:plugins":
		d.switchToMode(ModePlugins, cmds)
	case "action:filter":
		if d.mode != ModeOverview && d.mode != ModeResources && d.mode != ModeWaste {
			d.switchToMode(ModeResources, cmds)
		}
		d.searchActive = true
		d.searchInput.Focus()
	case "action:sort":
		d.cycleSort()
		*cmds = append(*cmds, d.setStatus("Sorted by "+d.SortMode))
	case "action:auto":
		d.triggerAutoDecide(cmds)
	case "action:plan":
		d.switchToMode(ModeLedger, cmds)
		d.ledgerSection = 0
		*cmds = append(*cmds, d.setStatus("Switched to Plans — press [p] to build local plan"))
	case "action:sync":
		d.horizonSyncing = true
		*cmds = append(*cmds, d.spinner.Tick, syncToHorizonCmd(d.graph, d.demoMode), d.setStatus("Syncing snapshot to Horizon..."))
	case "action:fetch":
		d.switchToMode(ModeLedger, cmds)
		d.ledgerSection = 1
		*cmds = append(*cmds, loadHorizonPlansCmd(), d.setStatus("Fetching Horizon signed handoffs..."))
	case "action:csv":
		if err := d.exportCSV(); err != nil {
			*cmds = append(*cmds, d.setStatus("CSV export failed: "+err.Error()))
		} else {
			*cmds = append(*cmds, d.setStatus("Exported findings to cloudslash-report.csv"))
		}
	case "action:help":
		d.helpOpen = true
	case "action:quit":
		return d, tea.Quit
	}
	return d, tea.Batch(*cmds...)
}

func (d Dashboard) renderCommandPalette() string {
	th := d.activeTheme()
	boxW := min(64, max(38, d.w-8))
	innerW := max(24, boxW-4) // border (2) + horizontal padding (2)

	var lines []string

	// Title row
	titleLeft := th.Style(th.BgElevated).Foreground(th.AccentPrimary).Bold(true).Render("COMMAND PALETTE")
	titleRight := th.Style(th.BgElevated).Foreground(th.TextMuted).Render("Esc to close")
	gapW := max(1, innerW-lipgloss.Width(titleLeft)-lipgloss.Width(titleRight))
	lines = append(lines, titleLeft+th.Style(th.BgElevated).Render(strings.Repeat(" ", gapW))+titleRight)

	// Input row
	var prompt string
	if d.paletteQuery == "" {
		prompt = th.Style(th.BgElevated).Foreground(th.AccentPrimary).Bold(true).Render("> ") +
			th.Style(th.BgElevated).Foreground(th.TextMuted).Render("Type to filter commands or modes...")
	} else {
		prompt = th.Style(th.BgElevated).Foreground(th.AccentPrimary).Bold(true).Render("> ") +
			th.Style(th.BgElevated).Foreground(th.TextPrimary).Bold(true).Render(d.paletteQuery) +
			th.Style(th.BgElevated).Foreground(th.AccentPrimary).Render("_")
	}
	lines = append(lines, th.Style(th.BgElevated).Width(innerW).Render(prompt))
	lines = append(lines, th.Style(th.BgElevated).Foreground(th.BorderSubtle).Render(strings.Repeat(th.Glyphs.Hairline, innerW)))

	items := d.filteredPaletteCommands()
	if len(items) == 0 {
		lines = append(lines, th.Style(th.BgElevated).Foreground(th.TextMuted).Width(innerW).Render("  No matching commands."))
	} else {
		maxShow := min(8, len(items))
		cur := clampInt(d.paletteCursor, 0, len(items)-1)
		start, end := scrollWindow(cur, len(items), maxShow)
		for i := start; i < end; i++ {
			item := items[i]
			sel := i == cur
			rowBg := th.BgElevated
			prefix := " "
			lblFg := th.TextPrimary
			if sel {
				rowBg = th.BgSelection
				prefix = th.Glyphs.Focus
			}
			lblW := max(12, innerW-15)
			row := th.RenderRow([]theme.Cell{
				{Text: prefix, Width: 1, Style: th.Style(rowBg).Foreground(th.AccentPrimary).Bold(true)},
				{Text: item.Category, Width: 7, Style: th.Style(rowBg).Foreground(th.TextMuted)},
				{Text: item.Label, Width: lblW, Style: th.Style(rowBg).Foreground(lblFg).Bold(sel)},
				{Text: item.Hint, Width: 4, Align: lipgloss.Right, Style: th.Style(rowBg).Foreground(th.AccentPrimary).Bold(true)},
			}, rowBg, innerW, sel)
			lines = append(lines, row)
		}
	}

	lines = append(lines, th.Style(th.BgElevated).Foreground(th.BorderSubtle).Render(strings.Repeat(th.Glyphs.Hairline, innerW)))
	footer := fmt.Sprintf("%d matches  %s  ↑/↓ Move  %s  Enter Run  %s  Esc Cancel",
		len(items), th.Glyphs.Pipe, th.Glyphs.Pipe, th.Glyphs.Pipe)
	lines = append(lines, th.Style(th.BgElevated).Foreground(th.TextMuted).Width(innerW).Render(footer))

	return th.ModalStyle(false).Padding(0, 1).Width(boxW).Render(strings.Join(lines, "\n"))
}
