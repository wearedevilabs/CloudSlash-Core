// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"fmt"
	"image"
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/DrSkyle/cloudslash/v2/pkg/tui/theme"
	"github.com/charmbracelet/x/ansi"
)

type tabSpec struct {
	num   int
	label string
}

func (d Dashboard) activeTheme() theme.Theme {
	if d.theme.BgCanvas == nil && !d.noColor {
		return theme.New(d.isDark, d.noColor, d.asciiMode)
	}
	return d.theme
}

func (d Dashboard) breakpoint() string {
	switch {
	case d.w >= 150:
		return "wide"
	case d.w >= 100:
		return "standard"
	case d.w >= 80:
		return "compact"
	default:
		return "single"
	}
}

func (d Dashboard) tabLabels() []tabSpec {
	if d.w < 100 {
		return []tabSpec{
			{ModeOverview, "1 Over"},
			{ModeResources, "2 Res"},
			{ModeWaste, "3 Wast"},
			{ModeCarbon, "4 Carb"},
			{ModeTopology, "5 Topo"},
			{ModeLedger, "6 Plan"},
			{ModePlugins, "7 Plug"},
		}
	}
	return []tabSpec{
		{ModeOverview, "1 Overview"},
		{ModeResources, "2 Resources"},
		{ModeWaste, "3 Waste"},
		{ModeCarbon, "4 Carbon"},
		{ModeTopology, "5 Topology"},
		{ModeLedger, "6 Plans"},
		{ModePlugins, "7 Plugins"},
	}
}

func lipglossWidth(s string) int {
	return ansi.StringWidth(s)
}

func (d Dashboard) overviewLeftWidth() int {
	if d.w < 80 {
		return d.w
	}
	return max(40, (d.w*63)/100)
}

func (d Dashboard) resourcesLeftWidth() int {
	if d.w < 80 {
		return d.w
	}
	return max(32, (d.w*37)/100)
}

func (d Dashboard) ledgerLeftWidth() int {
	if d.w < 80 {
		return d.w
	}
	return max(40, (d.w*60)/100)
}

// renderTopChrome renders the 2-row global header: brand + 7 mode tabs + 5-state pill,
// and an embedded active-tab heavy underline (━) in the separating hairline.
func (d Dashboard) renderTopChrome() string {
	th := d.activeTheme()
	g := th.Glyphs

	brand := th.Style(th.BgSurface).Foreground(th.AccentPrimary).Bold(true).Render(g.Brand) +
		th.Style(th.BgSurface).Foreground(th.TextPrimary).Bold(true).Render(" CloudSlash")

	tabs := d.tabLabels()
	var tabParts []string
	activeStart := -1
	activeWidth := 0

	curX := 2 + lipglossWidth(brand) + 3
	for _, tab := range tabs {
		lbl := tab.label
		if d.unseenTabs[tab.num] {
			lbl += " " + g.Optimal
		}
		w := lipglossWidth(lbl)
		if tab.num == d.mode {
			activeStart = curX
			activeWidth = w
			tabParts = append(tabParts, th.Style(th.BgSurface).Foreground(th.TextPrimary).Bold(true).Render(lbl))
		} else {
			fg := th.TextSecondary
			tabParts = append(tabParts, th.Style(th.BgSurface).Foreground(fg).Render(lbl))
		}
		curX += w + 2
	}

	// Right-aligned 5-state operational pill
	var pillText string
	var pillFg color.Color
	switch {
	case d.scanning:
		pillText = d.spinner.View() + " SCANNING..."
		pillFg = th.StatusInfo
	case d.horizonSyncing:
		pillText = d.spinner.View() + " SYNCING..."
		pillFg = th.StatusInfo
	case d.horizonLoggedIn:
		pillText = g.Optimal + " HORIZON " + g.Optimal + " SYNCED"
		pillFg = th.StatusOptimal
	default:
		pillText = g.Offline + " LOCAL · OFFLINE"
		pillFg = th.TextSecondary
	}
	if chip := d.pluginStatusChip(); chip != "" && d.w >= 100 {
		pillText = chip + "  " + pillText
	}
	pill := th.Style(th.BgSurface).Foreground(pillFg).Bold(true).Render(pillText)

	left := th.Style(th.BgSurface).Render("  ") + brand + th.Style(th.BgSurface).Render("   ") +
		strings.Join(tabParts, th.Style(th.BgSurface).Render("  "))
	gap := max(1, d.w-lipglossWidth(left)-lipglossWidth(pill)-1)
	row0 := fitLine(left+th.Style(th.BgSurface).Render(strings.Repeat(" ", gap))+pill+th.Style(th.BgSurface).Render(" "), d.w)

	// Row 1: hairline with embedded active tab heavy underline (━)
	var row1 strings.Builder
	for x := 0; x < d.w; x++ {
		if activeStart >= 0 && x >= activeStart && x < activeStart+activeWidth {
			row1.WriteString(th.Style(th.BgCanvas).Foreground(th.AccentPrimary).Render(g.HeavyRule))
		} else {
			row1.WriteString(th.Style(th.BgCanvas).Foreground(th.BorderSubtle).Render(g.Hairline))
		}
	}
	return row0 + "\n" + row1.String()
}

// renderBottomChrome renders the 2-row global footer: embedded metadata/focus hairline
// and the scannable mode-specific keycap bar.
func (d Dashboard) renderBottomChrome() string {
	th := d.activeTheme()
	g := th.Glyphs

	snapLabel := "Snapshot: " + time.Now().UTC().Format("2006-01-02 15:04 UTC") + " · BadgerDB"
	if d.horizonLastSnap != "" {
		snapLabel = "Snapshot: " + d.horizonLastSnap + " · BadgerDB"
	}

	focusLabel := d.activeFocusLabel()
	if d.statusMsg != "" {
		focusLabel = d.statusMsg
	}

	// Row 0: hairline with embedded metadata & focus
	leftMeta := g.Hairline + g.Hairline + " " + snapLabel + " "
	rightMeta := " " + focusLabel + " " + g.Hairline + g.Hairline
	midLen := max(1, d.w-lipglossWidth(leftMeta)-lipglossWidth(rightMeta))
	row0 := th.Style(th.BgCanvas).Foreground(th.TextMuted).Render(leftMeta) +
		th.Style(th.BgCanvas).Foreground(th.BorderSubtle).Render(strings.Repeat(g.Hairline, midLen)) +
		th.Style(th.BgCanvas).Foreground(th.TextSecondary).Render(rightMeta)
	row0 = fitLine(row0, d.w)

	// Row 1: keycap bar + node count
	hints := d.modeKeycaps()
	var keyParts []string
	for _, h := range hints {
		keyParts = append(keyParts,
			th.Style(th.BgSurface).Foreground(th.AccentPrimary).Bold(true).Render(h[0])+
				th.Style(th.BgSurface).Foreground(th.TextSecondary).Render(" "+h[1]))
	}
	keysStr := th.Style(th.BgSurface).Render(" ") + strings.Join(keyParts, th.Style(th.BgSurface).Render("  "))
	nodeStat := th.Style(th.BgSurface).Foreground(th.TextMuted).Render(
		fmt.Sprintf("%s nodes ", theme.FormatInt(d.total)),
	)
	gap := max(1, d.w-lipglossWidth(keysStr)-lipglossWidth(nodeStat))
	row1 := fitLine(keysStr+th.Style(th.BgSurface).Render(strings.Repeat(" ", gap))+nodeStat, d.w)

	return row0 + "\n" + row1
}

func (d Dashboard) activeFocusLabel() string {
	switch d.mode {
	case ModeOverview:
		if d.inspectorFocus {
			return "Focus: Summary Rail [Tab]"
		}
		return "Focus: Infrastructure Tree"
	case ModeResources:
		if d.inspectorFocus {
			return "Focus: Inspector [Tab]"
		}
		return "Focus: Resources Tree"
	case ModeWaste:
		return fmt.Sprintf("Group: %s [g]", d.wasteGroupLabel())
	case ModeCarbon:
		return "ISO/IEC 21031 SCI"
	case ModeTopology:
		if d.subView == "connDetail" {
			return "Focus: Link Drill-Down [Esc]"
		}
		return "Focus: Network Segments"
	case ModeLedger:
		switch d.ledgerSection {
		case 0:
			return "Section: Local Staged (A/4)"
		case 1:
			return "Section: Horizon Handoffs (B/4)"
		case 2:
			return "Section: Audit Ledger (C/4)"
		default:
			return "Section: Rollback Capsules (D/4)"
		}
	case ModePlugins:
		return "Focus: Plugin Registry"
	default:
		return "Focus: Workspace"
	}
}

func (d Dashboard) modeKeycaps() [][2]string {
	caps := d.baseKeycaps()
	switch d.mode {
	case ModeOverview, ModeResources, ModeWaste, ModeCarbon, ModeTopology:
		if len(d.pluginNames()) > 1 && len(caps) > 1 {
			label := "Plugin"
			if d.pluginFilter != "" {
				label = "Plugin: " + d.pluginFilter
			}
			caps = append(append([][2]string{}, caps[:len(caps)-1]...), [2]string{"P", label}, caps[len(caps)-1])
		}
	}
	return caps
}

func (d Dashboard) baseKeycaps() [][2]string {
	switch d.mode {
	case ModeOverview:
		return [][2]string{{"j/k", "Move"}, {"Space", "Fold"}, {"Enter", "Inspect"}, {"w", "Waste"}, {"c", "Carbon"}, {":", "Palette"}, {"?", "Help"}}
	case ModeResources:
		if d.inspectorFocus {
			return [][2]string{{"a", "Stage"}, {"t", "Topology"}, {"j/k", "Scroll"}, {"Tab", "Tree"}, {"y", "Copy CRN"}, {"/", "Search"}, {"?", "Help"}}
		}
		return [][2]string{{"j/k", "Move"}, {"Space", "Fold"}, {"Tab", "Inspector"}, {"/", "Search"}, {"s", "Sort"}, {":", "Palette"}, {"?", "Help"}}
	case ModeWaste:
		return [][2]string{{"j/k", "Move"}, {"Space", "Select"}, {"p", "Review Plan"}, {"c", "Clear"}, {"b", "Auto-Decide"}, {"/", "Filter"}, {"Enter", "Inspect"}, {"?", "Help"}}
	case ModeCarbon:
		return [][2]string{{"j/k", "Move"}, {"s", "Sort"}, {"Enter", "Inspect"}, {":", "Palette"}, {"?", "Help"}}
	case ModeTopology:
		return [][2]string{{"j/k", "Move"}, {"Enter", "Drill-Down"}, {"e", "Egress Calc"}, {":", "Palette"}, {"?", "Help"}}
	case ModeLedger:
		if d.ledgerSection == 3 {
			return [][2]string{{"h", "Switch Section"}, {"u", "Revert Single"}, {"v", "Revert Plan"}, {"r", "Dry-Run"}, {"l", "Undo Last"}, {"?", "Help"}}
		}
		return [][2]string{{"h", "Switch Section"}, {"b", "Auto-Decide"}, {"p", "Build Local"}, {"r", "Dry-Run"}, {"x", "Apply"}, {"u", "Revert"}, {"?", "Help"}}
	case ModePlugins:
		return [][2]string{{"j/k", "Move"}, {"i", "Install"}, {"o", "Outdated"}, {"u", "Update"}, {"l", "Logs"}, {"x", "Remove"}, {"r", "Reload"}, {"?", "Help"}}
	default:
		return [][2]string{{":", "Palette"}, {"?", "Help"}, {"q", "Quit"}}
	}
}

// renderCompositedFrame builds the full alt-screen frame via Lip Gloss v2 Canvas/Compositor
// with manual backdrop dimming behind floating modals.
func (d Dashboard) renderCompositedFrame() string {
	th := d.activeTheme()
	if d.w <= 0 || d.h <= 0 {
		return "Loading CloudSlash..."
	}

	const topH = 2
	const bottomH = 2
	mainH := max(1, d.h-topH-bottomH)

	top := d.renderTopChrome()
	main := fitFrame(d.renderMain(mainH), d.w, mainH)
	bottom := d.renderBottomChrome()
	baseStr := fitFrame(top+"\n"+main+"\n"+bottom, d.w, d.h)

	modalStr, modalZ := d.activeModalOverlay()
	if modalStr == "" {
		return baseStr
	}

	canvas := lipgloss.NewCanvas(d.w, d.h)
	baseLayer := lipgloss.NewLayer(baseStr).X(0).Y(0).Z(0)
	baseComp := lipgloss.NewCompositor(baseLayer)
	canvas.Compose(baseComp)

	mw := lipgloss.Width(modalStr)
	mh := lipgloss.Height(modalStr)
	mx := max(0, (d.w-mw)/2)
	my := max(0, (d.h-mh)/2)
	modalRect := image.Rect(mx, my, mx+mw, my+mh)

	// Dim base cells outside the modal rectangle toward bg.canvas (Linear-style backdrop)
	if !th.NoColor {
		for y := 0; y < d.h; y++ {
			for x := 0; x < d.w; x++ {
				if image.Pt(x, y).In(modalRect) {
					continue
				}
				if c := canvas.CellAt(x, y); c != nil {
					cloned := c.Clone()
					cloned.Style.Fg = th.TextMuted
					cloned.Style.Bg = th.BgCanvas
					canvas.SetCell(x, y, cloned)
				}
			}
		}
	}

	modalLayer := lipgloss.NewLayer(modalStr).X(mx).Y(my).Z(modalZ)
	canvas.Compose(lipgloss.NewCompositor(modalLayer))
	return canvas.Render()
}

func (d Dashboard) activeModalOverlay() (string, int) {
	switch {
	case d.paletteOpen:
		return d.renderCommandPalette(), 20
	case d.helpOpen:
		return d.renderHelpModal(), 20
	case d.supportOpen:
		return d.renderSupportModal(), 20
	case d.egressCalcOpen:
		return d.renderEgressCalculatorModal(), 20
	case d.subView == "confirmAction" || d.subView == "actionReview" || d.subView == "chooseAction":
		return d.renderSAUModal(), 30
	default:
		return "", 0
	}
}
