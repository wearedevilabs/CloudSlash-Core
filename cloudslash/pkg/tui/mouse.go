// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	tea "github.com/charmbracelet/bubbletea"
)

// handleMouse routes mouse clicks and wheel scrolling across every TUI mode.
func (d Dashboard) handleMouse(msg tea.MouseMsg, cmds *[]tea.Cmd) (Dashboard, tea.Cmd) {
	// Close modals on outside click or wheel ignored
	if d.helpOpen || d.supportOpen || d.paletteOpen {
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			d.helpOpen = false
			d.supportOpen = false
			d.paletteOpen = false
		}
		return d, nil
	}

	// 1. Mouse wheel scrolling everywhere
	if msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown {
		delta := 3
		if msg.Button == tea.MouseButtonWheelUp {
			delta = -3
		}
		return d.scrollBy(delta, msg.X, cmds), tea.Batch(*cmds...)
	}

	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return d, nil
	}

	// 2. Top tab bar click (Y == 1 when width >= 100)
	if d.w >= 100 && msg.Y == 1 {
		if mode, ok := d.modeAtTabX(msg.X); ok {
			d.switchToMode(mode, cmds)
			return d, tea.Batch(*cmds...)
		}
	}

	// 3. Bottom status bar click (quit / help)
	if msg.Y == d.h-1 {
		if msg.X >= d.w-10 {
			return d, tea.Quit
		}
		return d, nil
	}

	chromeH := 3
	if d.w < 100 {
		chromeH = 2
	}
	mainH := max(1, d.h-chromeH-1)
	relY := msg.Y - chromeH
	if relY < 0 || relY >= mainH {
		return d, nil
	}

	switch d.mode {
	case ModeOverview:
		return d.handleOverviewClick(msg.X, relY, mainH, cmds)
	case ModeResources:
		return d.handleResourcesClick(msg.X, relY, mainH, cmds)
	case ModeWaste:
		return d.handleWasteClick(relY, mainH, cmds)
	case ModeCarbon:
		return d.handleCarbonClick(relY, mainH, cmds)
	case ModeTopology:
		return d.handleTopologyClick(relY, mainH, cmds)
	case ModeLedger:
		return d.handleLedgerClick(relY, mainH, cmds)
	case ModePlugins:
		return d.handlePluginsClick(relY, mainH, cmds)
	}
	return d, nil
}

func (d Dashboard) scrollBy(delta, mouseX int, cmds *[]tea.Cmd) Dashboard {
	switch d.mode {
	case ModeOverview:
		if len(d.visibleNodes) > 0 {
			d.treeCursor = clampInt(d.treeCursor+delta, 0, len(d.visibleNodes)-1)
			d.selected = d.GetSelectedResource()
		}
	case ModeResources:
		leftW := max(36, (d.w*46)/100)
		if d.w >= 90 && mouseX > leftW+2 {
			d.inspectorFocus = true
			if delta > 0 {
				d.detailScroll += delta
			} else {
				d.detailScroll = max(0, d.detailScroll+delta)
			}
			return d
		}
		d.inspectorFocus = false
		if len(d.visibleNodes) > 0 {
			d.treeCursor = clampInt(d.treeCursor+delta, 0, len(d.visibleNodes)-1)
			d.selected = d.GetSelectedResource()
		}
	case ModeWaste:
		waste := d.wasteNodes()
		if len(waste) > 0 {
			d.cursor = clampInt(d.cursor+delta, 0, len(waste)-1)
		}
	case ModeCarbon:
		nodes := d.visibleNodesList()
		if len(nodes) > 0 {
			d.cursor = clampInt(d.cursor+delta, 0, len(nodes)-1)
		}
	case ModeTopology:
		if len(d.conns) > 0 {
			d.selConn = clampInt(d.selConn+delta, 0, len(d.conns)-1)
		}
	case ModeLedger:
		if d.horizonFocus && len(d.horizonPlans) > 0 {
			d.horizonCursor = clampInt(d.horizonCursor+delta, 0, len(d.horizonPlans)-1)
		} else if d.localPlan != nil && len(d.localPlan.Actions) > 0 {
			d.planCursor = clampInt(d.planCursor+delta, 0, len(d.localPlan.Actions)-1)
		}
	case ModePlugins:
		if len(d.pluginRows) > 0 {
			d.pluginCursor = clampInt(d.pluginCursor+delta, 0, len(d.pluginRows)-1)
		}
	}
	return d
}

func (d Dashboard) handleOverviewClick(x, relY, mainH int, cmds *[]tea.Cmd) (Dashboard, tea.Cmd) {
	if d.w < 90 {
		return d.handleTreeClick(relY, 2, mainH, cmds, false)
	}
	// KPI row occupies relY 0..3 (4 lines with rounded border)
	if relY >= 0 && relY <= 3 {
		cardSpan := max(1, d.w/5)
		idx := x / cardSpan
		switch idx {
		case 0:
			d.switchToMode(ModeResources, cmds)
		case 1, 2, 4:
			d.switchToMode(ModeWaste, cmds)
		case 3:
			d.switchToMode(ModeCarbon, cmds)
		}
		return d, tea.Batch(*cmds...)
	}

	// Left tree starts at relY == 5 (header=5, rule=6, colHeader=7, rows=8+)
	leftW := (d.w * 58) / 100
	if x <= leftW {
		headerRows := 8
		if d.searchActive || d.searchQuery != "" {
			headerRows++
		}
		contentH := max(4, mainH-6)
		listH := max(1, contentH-3)
		return d.handleTreeClick(relY, headerRows, listH, cmds, true)
	}
	return d, nil
}

func (d Dashboard) handleResourcesClick(x, relY, mainH int, cmds *[]tea.Cmd) (Dashboard, tea.Cmd) {
	if d.w < 90 {
		return d, nil
	}
	leftW := max(36, (d.w*46)/100)
	if x > leftW+2 {
		d.inspectorFocus = true
		return d, nil
	}
	d.inspectorFocus = false
	headerRows := 2
	if d.searchActive || d.searchQuery != "" {
		headerRows++
	}
	listH := max(1, mainH-headerRows)
	return d.handleTreeClick(relY, headerRows, listH, cmds, false)
}

func (d Dashboard) handleTreeClick(relY, headerRows, listH int, cmds *[]tea.Cmd, openResourceOnReclick bool) (Dashboard, tea.Cmd) {
	rowOffset := relY - headerRows
	if rowOffset < 0 || len(d.visibleNodes) == 0 {
		return d, nil
	}
	start, _ := scrollWindow(d.treeCursor, len(d.visibleNodes), listH)
	idx := start + rowOffset
	if idx < 0 || idx >= len(d.visibleNodes) {
		return d, nil
	}
	wasSelected := idx == d.treeCursor
	d.treeCursor = idx
	node := d.visibleNodes[idx]
	if node.Resource == nil {
		// Clicking a folder toggles expand/collapse immediately.
		d.toggleExpand()
		if d.treeCursor >= len(d.visibleNodes) {
			d.treeCursor = max(0, len(d.visibleNodes)-1)
		}
		d.selected = d.GetSelectedResource()
		return d, nil
	}
	d.selected = node.Resource
	if openResourceOnReclick && wasSelected {
		d.enterResourcesMode(cmds)
	}
	return d, tea.Batch(*cmds...)
}

func (d Dashboard) handleWasteClick(relY, mainH int, cmds *[]tea.Cmd) (Dashboard, tea.Cmd) {
	waste := d.wasteNodes()
	if len(waste) == 0 {
		return d, nil
	}
	headerRows := 7
	if d.searchActive || d.searchQuery != "" {
		headerRows++
	}
	listH := max(1, mainH-headerRows-4)
	rowOffset := relY - headerRows
	if rowOffset < 0 || rowOffset >= listH {
		return d, nil
	}
	start, _ := scrollWindow(d.cursor, len(waste), listH)
	idx := start + rowOffset
	if idx < 0 || idx >= len(waste) {
		return d, nil
	}
	wasSelected := idx == d.cursor
	d.cursor = idx
	if wasSelected {
		d.selected = waste[idx]
		d.enterResourcesMode(cmds)
		return d, tea.Batch(*cmds...)
	}
	return d, nil
}

func (d Dashboard) handleCarbonClick(relY, mainH int, _ *[]tea.Cmd) (Dashboard, tea.Cmd) {
	nodes := d.visibleNodesList()
	if len(nodes) == 0 {
		return d, nil
	}
	headerRows := 6
	listH := max(1, mainH-headerRows-1)
	rowOffset := relY - headerRows
	if rowOffset < 0 || rowOffset >= listH {
		return d, nil
	}
	start, _ := scrollWindow(d.cursor, len(nodes), listH)
	idx := start + rowOffset
	if idx >= 0 && idx < len(nodes) {
		d.cursor = idx
	}
	return d, nil
}

func (d Dashboard) handleTopologyClick(relY, mainH int, _ *[]tea.Cmd) (Dashboard, tea.Cmd) {
	if len(d.conns) == 0 {
		return d, nil
	}
	headerRows := 4
	listH := max(1, mainH-headerRows-6)
	rowOffset := relY - headerRows
	if rowOffset < 0 || rowOffset >= listH {
		return d, nil
	}
	start, _ := scrollWindow(d.selConn, len(d.conns), listH)
	idx := start + rowOffset
	if idx >= 0 && idx < len(d.conns) {
		d.selConn = idx
	}
	return d, nil
}

func (d Dashboard) handleLedgerClick(relY, mainH int, _ *[]tea.Cmd) (Dashboard, tea.Cmd) {
	if d.localPlan == nil || len(d.localPlan.Actions) == 0 {
		return d, nil
	}
	headerRows := 7
	rowOffset := relY - headerRows
	if rowOffset < 0 || rowOffset >= 6 {
		return d, nil
	}
	start, _ := scrollWindow(d.planCursor, len(d.localPlan.Actions), 6)
	idx := start + rowOffset
	if idx >= 0 && idx < len(d.localPlan.Actions) {
		d.horizonFocus = false
		d.planCursor = idx
	}
	return d, nil
}

func (d Dashboard) handlePluginsClick(relY, mainH int, _ *[]tea.Cmd) (Dashboard, tea.Cmd) {
	if len(d.pluginRows) == 0 {
		return d, nil
	}
	headerRows := 4
	listH := max(1, mainH-headerRows-3)
	rowOffset := relY - headerRows
	if rowOffset < 0 || rowOffset >= listH {
		return d, nil
	}
	start, _ := scrollWindow(d.pluginCursor, len(d.pluginRows), listH)
	idx := start + rowOffset
	if idx >= 0 && idx < len(d.pluginRows) {
		d.pluginCursor = idx
	}
	return d, nil
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
