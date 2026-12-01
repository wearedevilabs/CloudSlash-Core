// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package theme

import (
	"image/color"
	"os"

	"charm.land/lipgloss/v2"
)

// Glyphs defines strictly 1-cell geometric symbols with --ascii fallbacks.
type Glyphs struct {
	Brand      string
	Focus      string
	FoldClosed string
	FoldOpen   string
	Optimal    string
	Flag       string
	Risk       string
	Block      string
	Verified   string
	Offline    string
	HeavyRule  string
	Hairline   string
	Pipe       string
	ArrowRight string
	Check      string
}

// UnicodeGlyphs is the default 1-cell geometric symbol set.
var UnicodeGlyphs = Glyphs{
	Brand:      "◆",
	Focus:      "▸",
	FoldClosed: "▸",
	FoldOpen:   "▾",
	Optimal:    "●",
	Flag:       "▲",
	Risk:       "◆",
	Block:      "■",
	Verified:   "✓",
	Offline:    "○",
	HeavyRule:  "━",
	Hairline:   "─",
	Pipe:       "│",
	ArrowRight: "→",
	Check:      "✓",
}

// ASCIIGlyphs is the --ascii fallback set.
var ASCIIGlyphs = Glyphs{
	Brand:      "*",
	Focus:      ">",
	FoldClosed: ">",
	FoldOpen:   "v",
	Optimal:    "o",
	Flag:       "^",
	Risk:       "*",
	Block:      "#",
	Verified:   "+",
	Offline:    "o",
	HeavyRule:  "=",
	Hairline:   "-",
	Pipe:       "|",
	ArrowRight: "->",
	Check:      "+",
}

// Theme centralizes all 22 semantic tokens for CloudSlash's Adaptive Slate-and-Cobalt palette.
type Theme struct {
	IsDark  bool
	NoColor bool
	ASCII   bool
	Glyphs  Glyphs

	// Surface ladder
	BgCanvas             color.Color
	BgSurface            color.Color
	BgElevated           color.Color
	BgSelection          color.Color
	BgSelectionUnfocused color.Color

	// Borders & Dividers
	BorderSubtle color.Color
	BorderStrong color.Color
	BorderFocus  color.Color

	// Brand Accent (strictly active focus & CTAs)
	AccentPrimary color.Color
	AccentMuted   color.Color

	// Typography
	TextPrimary   color.Color
	TextSecondary color.Color
	TextMuted     color.Color

	// Semantic Status (paired with unique 1-cell glyphs)
	StatusOptimal   color.Color
	StatusOptimalBg color.Color
	StatusFlag      color.Color
	StatusFlagBg    color.Color
	StatusRisk      color.Color
	StatusRiskBg    color.Color
	StatusBlock     color.Color
	StatusBlockBg   color.Color
	StatusInfo      color.Color
	StatusInfoBg    color.Color
}

// New builds the Adaptive Slate-and-Cobalt theme for dark or light terminals.
func New(isDark, noColor, ascii bool) Theme {
	if _, ok := os.LookupEnv("NO_COLOR"); ok {
		noColor = true
	}

	ld := lipgloss.LightDark(isDark)
	g := UnicodeGlyphs
	if ascii {
		g = ASCIIGlyphs
	}

	t := Theme{
		IsDark:  isDark,
		NoColor: noColor,
		ASCII:   ascii,
		Glyphs:  g,

		BgCanvas:             ld(lipgloss.Color("#F8F9FB"), lipgloss.Color("#0D1117")),
		BgSurface:            ld(lipgloss.Color("#EEF1F6"), lipgloss.Color("#141922")),
		BgElevated:           ld(lipgloss.Color("#FFFFFF"), lipgloss.Color("#1B2230")),
		BgSelection:          ld(lipgloss.Color("#E4ECFA"), lipgloss.Color("#1F2A3C")),
		BgSelectionUnfocused: ld(lipgloss.Color("#EAEFF5"), lipgloss.Color("#171D28")),

		BorderSubtle: ld(lipgloss.Color("#D4DCE6"), lipgloss.Color("#263042")),
		BorderStrong: ld(lipgloss.Color("#A9B6C8"), lipgloss.Color("#3B4861")),
		BorderFocus:  ld(lipgloss.Color("#2B59D9"), lipgloss.Color("#6E9BFF")),

		AccentPrimary: ld(lipgloss.Color("#2B59D9"), lipgloss.Color("#6E9BFF")),
		AccentMuted:   ld(lipgloss.Color("#DCE6FA"), lipgloss.Color("#1E2D4A")),

		TextPrimary:   ld(lipgloss.Color("#111827"), lipgloss.Color("#E6EDF3")),
		TextSecondary: ld(lipgloss.Color("#475467"), lipgloss.Color("#9CA8BA")),
		TextMuted:     ld(lipgloss.Color("#5C687B"), lipgloss.Color("#7B879A")),

		StatusOptimal:   ld(lipgloss.Color("#046C4E"), lipgloss.Color("#34D399")),
		StatusOptimalBg: ld(lipgloss.Color("#E1F6EE"), lipgloss.Color("#102922")),
		StatusFlag:      ld(lipgloss.Color("#8C5000"), lipgloss.Color("#FBBF24")),
		StatusFlagBg:    ld(lipgloss.Color("#FEF3C7"), lipgloss.Color("#2B2210")),
		StatusRisk:      ld(lipgloss.Color("#B53B08"), lipgloss.Color("#FB923C")),
		StatusRiskBg:    ld(lipgloss.Color("#FFF0DE"), lipgloss.Color("#2D1C12")),
		StatusBlock:     ld(lipgloss.Color("#B91C1C"), lipgloss.Color("#F87171")),
		StatusBlockBg:   ld(lipgloss.Color("#FEE4E4"), lipgloss.Color("#2E1519")),
		StatusInfo:      ld(lipgloss.Color("#1D4ED8"), lipgloss.Color("#60A5FA")),
		StatusInfoBg:    ld(lipgloss.Color("#E0ECFF"), lipgloss.Color("#14243B")),
	}

	if noColor {
		none := lipgloss.NoColor{}
		t.BgCanvas = none
		t.BgSurface = none
		t.BgElevated = none
		t.BgSelection = none
		t.BgSelectionUnfocused = none
		t.BorderSubtle = none
		t.BorderStrong = none
		t.BorderFocus = none
		t.AccentPrimary = none
		t.AccentMuted = none
		t.TextPrimary = none
		t.TextSecondary = none
		t.TextMuted = none
		t.StatusOptimal = none
		t.StatusOptimalBg = none
		t.StatusFlag = none
		t.StatusFlagBg = none
		t.StatusRisk = none
		t.StatusRiskBg = none
		t.StatusBlock = none
		t.StatusBlockBg = none
		t.StatusInfo = none
		t.StatusInfoBg = none
	}

	return t
}

// Style returns a lipgloss.Style pre-seeded with the given background color to prevent canvas holes.
func (t Theme) Style(bg color.Color) lipgloss.Style {
	s := lipgloss.NewStyle()
	if !t.NoColor && bg != nil {
		s = s.Background(bg)
	}
	return s
}

// PaneStyle returns a rounded single-line bordered pane style with matching BorderBackground.
func (t Theme) PaneStyle(focused bool, bg color.Color) lipgloss.Style {
	borderColor := t.BorderSubtle
	if focused {
		borderColor = t.BorderFocus
	}
	s := t.Style(bg).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(borderColor)
	if !t.NoColor && bg != nil {
		s = s.BorderBackground(bg)
	}
	return s
}

// ModalStyle returns a floating overlay style on bg.elevated with border.strong (or status.block).
func (t Theme) ModalStyle(destructive bool) lipgloss.Style {
	borderColor := t.BorderStrong
	if destructive {
		borderColor = t.StatusBlock
	}
	s := t.Style(t.BgElevated).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(borderColor)
	if !t.NoColor {
		s = s.BorderBackground(t.BgElevated)
	}
	return s
}
