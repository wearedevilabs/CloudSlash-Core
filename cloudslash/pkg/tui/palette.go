// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type paletteCommand struct {
	ID       string
	Label    string
	Hint     string
	Category string
}

var allPaletteCommands = []paletteCommand{
	{ID: "mode:overview", Label: "Go to Overview", Hint: "1", Category: "NAVIGATE"},
	{ID: "mode:resources", Label: "Go to Resources & Inspector", Hint: "2", Category: "NAVIGATE"},
	{ID: "mode:waste", Label: "Go to Waste & Sprawl", Hint: "3", Category: "NAVIGATE"},
	{ID: "mode:carbon", Label: "Go to Carbon (ISO/IEC 21031)", Hint: "4", Category: "NAVIGATE"},
	{ID: "mode:topology", Label: "Go to Topology & Links", Hint: "5", Category: "NAVIGATE"},
	{ID: "mode:plans", Label: "Go to Remediation Plans & Audit", Hint: "6", Category: "NAVIGATE"},
	{ID: "mode:plugins", Label: "Go to Plugin Manager", Hint: "7", Category: "NAVIGATE"},
	{ID: "action:filter", Label: "Filter / Search Resources", Hint: "/", Category: "ACTION"},
	{ID: "action:sort", Label: "Cycle Sort Order (cost / name / status)", Hint: "s", Category: "ACTION"},
	{ID: "action:plan", Label: "Build Local S.A.U. Remediation Plan", Hint: "p", Category: "ACTION"},
	{ID: "action:csv", Label: "Export Snapshot Findings to CSV", Hint: "x", Category: "ACTION"},
	{ID: "action:help", Label: "Toggle Keyboard Shortcuts", Hint: "?", Category: "HELP"},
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

func (d Dashboard) updatePalette(msg tea.KeyMsg, cmds *[]tea.Cmd) (Dashboard, tea.Cmd) {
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
		if len(msg.Runes) > 0 {
			d.paletteQuery += string(msg.Runes)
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
	case "action:plan":
		d.switchToMode(ModeLedger, cmds)
		*cmds = append(*cmds, d.setStatus("Switched to Plans — press [p] to build local plan"))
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
	boxW := min(68, max(36, d.w-8))
	innerW := max(20, boxW-6)

	var lines []string
	lines = append(lines, StyleIndigo.Render("◆ ")+StyleTitle.Render("Command Palette"))
	prompt := StyleIndigo.Render("> ") + StyleBoldWhite.Render(d.paletteQuery) + StyleCaption.Render("▏")
	if d.paletteQuery == "" {
		prompt = StyleIndigo.Render("> ") + StyleCaption.Render("Type to filter commands or modes...")
	}
	lines = append(lines, prompt)
	lines = append(lines, lipgloss.NewStyle().Foreground(ColorDivider).Render(rule(innerW)))

	items := d.filteredPaletteCommands()
	if len(items) == 0 {
		lines = append(lines, StyleCaption.Render("  No matching commands."))
	} else {
		maxShow := min(10, len(items))
		cur := clampInt(d.paletteCursor, 0, len(items)-1)
		start, end := scrollWindow(cur, len(items), maxShow)
		for i := start; i < end; i++ {
			item := items[i]
			cat := padCol(StyleCaption.Render(item.Category), 10)
			lbl := padCol(truncStr(item.Label, max(12, innerW-18)), max(12, innerW-18))
			hint := StyleKeyBadge.Render(item.Hint)
			row := fmt.Sprintf("  %s %s %s", cat, lbl, hint)
			if i == cur {
				row = highlightRow(row, innerW)
			}
			lines = append(lines, row)
		}
	}

	lines = append(lines, "", StyleCaption.Render("  ↑/↓ select  ·  Enter run  ·  Esc close"))
	return StyleModal.Width(boxW).Render(strings.Join(lines, "\n"))
}
