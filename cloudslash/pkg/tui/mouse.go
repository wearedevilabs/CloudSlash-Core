// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	tea "charm.land/bubbletea/v2"
)

// handleMouseClick routes left/right clicks across every TUI mode and modal.
func (d Dashboard) handleMouseClick(msg tea.MouseClickMsg, cmds *[]tea.Cmd) (Dashboard, tea.Cmd) {
	m := msg.Mouse()
	if m.Button != tea.MouseLeft {
		return d, nil
	}

	// Dismiss non-destructive overlays on click
	if d.helpOpen || d.supportOpen || d.paletteOpen || d.egressCalcOpen {
		d.helpOpen = false
		d.supportOpen = false
		d.paletteOpen = false
		d.egressCalcOpen = false
		return d, nil
	}
	if d.subView != "" {
		return d, nil
	}

	// 1. Top tab bar click (Y == 0)
	if m.Y == 0 {
		if mode, ok := d.modeAtTabX(m.X); ok {
			d.switchToMode(mode, cmds)
			return d, tea.Batch(*cmds...)
		}
		return d, nil
	}

	// 2. Bottom keycap bar click (Y == d.h-1)
	if m.Y == d.h-1 {
		if m.X >= d.w-10 {
			return d, tea.Quit
		}
		return d, nil
	}

	const topChromeH = 2
	const bottomChromeH = 2
	mainH := max(1, d.h-topChromeH-bottomChromeH)
	relY := m.Y - topChromeH
	if relY < 0 || relY >= mainH {
		return d, nil
	}

	switch d.mode {
	case ModeOverview:
		return d.handleOverviewClick(m.X, relY, mainH, cmds)
	case ModeResources:
		return d.handleResourcesClick(m.X, relY, mainH, cmds)
	case ModeWaste:
		return d.handleWasteClick(m.X, relY, mainH, cmds)
	case ModeCarbon:
		return d.handleCarbonClick(relY, mainH, cmds)
	case ModeTopology:
		return d.handleTopologyClick(relY, mainH, cmds)
	case ModeLedger:
		return d.handleLedgerClick(m.X, relY, mainH, cmds)
	case ModePlugins:
		return d.handlePluginsClick(relY, mainH, cmds)
	}
	return d, nil
}

// handleMouseWheel scrolls whichever pane lies directly beneath the pointer.
func (d Dashboard) handleMouseWheel(msg tea.MouseWheelMsg, cmds *[]tea.Cmd) (Dashboard, tea.Cmd) {
	if d.helpOpen || d.supportOpen || d.paletteOpen || d.egressCalcOpen || d.subView != "" {
		return d, nil
	}
	m := msg.Mouse()
	delta := 3
	if m.Button == tea.MouseWheelUp {
		delta = -3
	} else if m.Button != tea.MouseWheelDown {
		return d, nil
	}
	return d.scrollBy(delta, m.X, cmds), tea.Batch(*cmds...)
}

func (d Dashboard) scrollBy(delta, mouseX int, _ *[]tea.Cmd) Dashboard {
	switch d.mode {
	case ModeOverview:
		if len(d.visibleNodes) > 0 {
			d.treeCursor = clampInt(d.treeCursor+delta, 0, len(d.visibleNodes)-1)
			d.selected = d.GetSelectedResource()
		}
	case ModeResources:
		leftW := d.resourcesLeftWidth()
		if d.w >= 80 && mouseX > leftW+2 {
			d.inspectorFocus = true
			d.detailScroll = max(0, d.detailScroll+delta)
			return d
		}
		d.inspectorFocus = false
		if len(d.visibleNodes) > 0 {
			d.treeCursor = clampInt(d.treeCursor+delta, 0, len(d.visibleNodes)-1)
			d.selected = d.GetSelectedResource()
		}
	case ModeWaste:
		waste := d.filteredWasteNodes()
		if len(waste) > 0 {
			d.cursor = clampInt(d.cursor+delta, 0, len(waste)-1)
		}
	case ModeCarbon:
		nodes := d.carbonSortedNodes()
		if len(nodes) > 0 {
			d.cursor = clampInt(d.cursor+delta, 0, len(nodes)-1)
		}
	case ModeTopology:
		if len(d.conns) > 0 {
			d.selConn = clampInt(d.selConn+delta, 0, len(d.conns)-1)
		}
	case ModeLedger:
		switch d.ledgerSection {
		case 0:
			if d.localPlan != nil && len(d.localPlan.Actions) > 0 {
				d.planCursor = clampInt(d.planCursor+delta, 0, len(d.localPlan.Actions)-1)
			}
		case 1:
			if len(d.horizonPlans) > 0 {
				d.horizonCursor = clampInt(d.horizonCursor+delta, 0, len(d.horizonPlans)-1)
			}
		case 2:
			if len(d.sauLog) > 0 {
				d.cursor = clampInt(d.cursor+delta, 0, len(d.sauLog)-1)
			}
		}
	case ModePlugins:
		if len(d.pluginRows) > 0 {
			d.pluginCursor = clampInt(d.pluginCursor+delta, 0, len(d.pluginRows)-1)
		}
	}
	return d
}

func (d Dashboard) handleOverviewClick(x, relY, mainH int, cmds *[]tea.Cmd) (Dashboard, tea.Cmd) {
	// Metric Ribbon occupies relY 0..2 (or 0..4 when wrapped < 100 cols)
	ribbonH := 3
	if d.w < 100 {
		ribbonH = 5
	}
	if relY < ribbonH {
		if d.w >= 100 {
			colW := max(1, d.w/4)
			switch x / colW {
			case 0:
				d.switchToMode(ModeResources, cmds)
			case 1, 2:
				d.switchToMode(ModeWaste, cmds)
			default:
				d.switchToMode(ModeCarbon, cmds)
			}
		} else {
			if relY < 2 {
				if x < d.w/2 {
					d.switchToMode(ModeResources, cmds)
				} else {
					d.switchToMode(ModeWaste, cmds)
				}
			} else {
				if x < d.w/2 {
					d.switchToMode(ModeWaste, cmds)
				} else {
					d.switchToMode(ModeCarbon, cmds)
				}
			}
		}
		return d, tea.Batch(*cmds...)
	}

	leftW := d.overviewLeftWidth()
	if d.w < 80 || x <= leftW {
		d.inspectorFocus = false
		headerRows := ribbonH + 4 // gap(1) + paneBorder(1) + colHeader(1) + rule(1)
		if d.searchActive || d.searchQuery != "" {
			headerRows++
		}
		listH := max(1, mainH-headerRows-2)
		return d.handleTreeClick(relY, headerRows, listH, cmds, true)
	}
	d.inspectorFocus = true
	return d, nil
}

func (d Dashboard) handleResourcesClick(x, relY, mainH int, cmds *[]tea.Cmd) (Dashboard, tea.Cmd) {
	if d.w < 80 {
		if d.inspectorFocus {
			return d, nil
		}
		headerRows := 2
		if d.searchActive || d.searchQuery != "" {
			headerRows++
		}
		listH := max(1, mainH-headerRows-2)
		return d.handleTreeClick(relY, headerRows, listH, cmds, false)
	}
	leftW := d.resourcesLeftWidth()
	if x > leftW+2 {
		d.inspectorFocus = true
		return d, nil
	}
	d.inspectorFocus = false
	headerRows := 2
	if d.searchActive || d.searchQuery != "" {
		headerRows++
	}
	listH := max(1, mainH-headerRows-2)
	return d.handleTreeClick(relY, headerRows, listH, cmds, false)
}

func (d Dashboard) handleTreeClick(relY, headerRows, listH int, cmds *[]tea.Cmd, openResourceOnReclick bool) (Dashboard, tea.Cmd) {
	rowOffset := relY - headerRows
	if rowOffset < 0 || rowOffset >= listH || len(d.visibleNodes) == 0 {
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

func (d Dashboard) handleWasteClick(x, relY, mainH int, cmds *[]tea.Cmd) (Dashboard, tea.Cmd) {
	// Row 0 is Filter + Action Facets bar
	if relY == 0 {
		switch {
		case x >= 18 && x < 28:
			d.wasteActionFilter = ""
			d.cursor = 0
		case x >= 28 && x < 39:
			d.wasteActionFilter = "DELETE"
			d.cursor = 0
		case x >= 39 && x < 50:
			d.wasteActionFilter = "SHRINK"
			d.cursor = 0
		case x >= 50 && x < 62:
			d.wasteActionFilter = "RECLAIM"
			d.cursor = 0
		case x >= 62 && x < 72:
			d.wasteActionFilter = "BLOCK"
			d.cursor = 0
		}
		return d, nil
	}

	waste := d.filteredWasteNodes()
	if len(waste) == 0 {
		return d, nil
	}
	const headerRows = 4 // filter(1) + rule(1) + colHeader(1) + rule(1)
	const drawerH = 6
	listH := max(1, mainH-headerRows-drawerH-1)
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
	nodes := d.carbonSortedNodes()
	if len(nodes) == 0 {
		return d, nil
	}
	const headerRows = 6 // ribbon(3) + rule(1) + colHeader(1) + rule(1)
	const drawerH = 5
	listH := max(1, mainH-headerRows-drawerH-1)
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
	const headerRows = 2
	listH := max(1, mainH-headerRows-1)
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

func (d Dashboard) handleLedgerClick(x, relY, mainH int, _ *[]tea.Cmd) (Dashboard, tea.Cmd) {
	// Row 0 is the Segmented Cockpit switcher: [A] Local Staged | [B] Horizon Handoffs | [C] Audit Ledger
	if relY == 0 {
		segW := max(1, d.w/3)
		switch x / segW {
		case 0:
			d.ledgerSection = 0
			d.horizonFocus = false
		case 1:
			d.ledgerSection = 1
			d.horizonFocus = true
		default:
			d.ledgerSection = 2
			d.horizonFocus = false
		}
		return d, nil
	}

	leftW := d.ledgerLeftWidth()
	if d.w >= 80 && x > leftW+2 {
		d.inspectorFocus = true
		return d, nil
	}
	d.inspectorFocus = false

	const headerRows = 5 // switcher(1) + rule(1) + paneBorder(1) + colHeader(1) + rule(1)
	listH := max(1, mainH-headerRows-3)
	rowOffset := relY - headerRows
	if rowOffset < 0 || rowOffset >= listH {
		return d, nil
	}

	switch d.ledgerSection {
	case 0:
		if d.localPlan != nil && len(d.localPlan.Actions) > 0 {
			start, _ := scrollWindow(d.planCursor, len(d.localPlan.Actions), listH)
			idx := start + rowOffset
			if idx >= 0 && idx < len(d.localPlan.Actions) {
				d.planCursor = idx
			}
		}
	case 1:
		if len(d.horizonPlans) > 0 {
			start, _ := scrollWindow(d.horizonCursor, len(d.horizonPlans), listH)
			idx := start + rowOffset
			if idx >= 0 && idx < len(d.horizonPlans) {
				d.horizonCursor = idx
			}
		}
	case 2:
		if len(d.sauLog) > 0 {
			start, _ := scrollWindow(d.cursor, len(d.sauLog), listH)
			idx := start + rowOffset
			if idx >= 0 && idx < len(d.sauLog) {
				d.cursor = idx
			}
		}
	}
	return d, nil
}

func (d Dashboard) handlePluginsClick(relY, mainH int, _ *[]tea.Cmd) (Dashboard, tea.Cmd) {
	if len(d.pluginRows) == 0 {
		return d, nil
	}
	headerRows := 2
	if d.pluginInstallActive {
		headerRows = 4
	}
	listH := max(1, mainH-headerRows-5)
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

// modeAtTabX maps a horizontal click X coordinate on Row 0 to a mode (1..7).
func (d Dashboard) modeAtTabX(x int) (int, bool) {
	curX := 2 + lipglossWidth(d.activeTheme().Glyphs.Brand+" CloudSlash") + 3
	labels := d.tabLabels()
	for _, tab := range labels {
		w := lipglossWidth(tab.label)
		if d.unseenTabs[tab.num] {
			w += 2
		}
		if x >= curX && x < curX+w {
			return tab.num, true
		}
		curX += w + 2
	}
	return 0, false
}
