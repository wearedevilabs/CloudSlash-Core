// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"github.com/DrSkyle/cloudslash/v2/pkg/tui/theme"
	"charm.land/lipgloss/v2"
)

// DefaultTheme is the active Adaptive Slate-and-Cobalt theme (dark by default until tea.BackgroundColorMsg arrives).
var DefaultTheme = theme.New(true, false, false)

// Semantic color aliases backed by the 22-token Adaptive Slate-and-Cobalt palette.
var (
	ColorBaseBg    = lipgloss.Color("#0D1117")
	ColorSurface   = lipgloss.Color("#141922")
	ColorElevated  = lipgloss.Color("#1B2230")
	ColorDivider   = lipgloss.Color("#263042")
	ColorBorder    = lipgloss.Color("#3B4861")
	ColorFocus     = lipgloss.Color("#6E9BFF")
	ColorCursor    = lipgloss.Color("#1F2A3C")
	ColorCursorDim = lipgloss.Color("#171D28")

	ColorTextPrimary   = lipgloss.Color("#E6EDF3")
	ColorTextSecondary = lipgloss.Color("#9CA8BA")
	ColorTextCaption   = lipgloss.Color("#7B879A")

	ColorIndigo     = lipgloss.Color("#6E9BFF")
	ColorIndigoBg   = lipgloss.Color("#1E2D4A")
	ColorSage       = lipgloss.Color("#34D399")
	ColorOchre      = lipgloss.Color("#FBBF24")
	ColorRisk       = lipgloss.Color("#FB923C")
	ColorTerracotta = lipgloss.Color("#F87171")
	ColorSlateBlue  = lipgloss.Color("#60A5FA")
	ColorViolet     = lipgloss.Color("#9CA8BA")

	StyleTitle       = DefaultTheme.Style(ColorBaseBg).Foreground(ColorTextPrimary).Bold(true)
	StyleSubtitle    = DefaultTheme.Style(ColorBaseBg).Foreground(ColorTextSecondary)
	StyleCaption     = DefaultTheme.Style(ColorBaseBg).Foreground(ColorTextCaption)
	StyleIndigo      = DefaultTheme.Style(ColorBaseBg).Foreground(ColorIndigo).Bold(true)
	StyleSage        = DefaultTheme.Style(ColorBaseBg).Foreground(ColorSage)
	StyleOchre       = DefaultTheme.Style(ColorBaseBg).Foreground(ColorOchre)
	StyleTerracotta  = DefaultTheme.Style(ColorBaseBg).Foreground(ColorTerracotta).Bold(true)
	StyleSlateBlue   = DefaultTheme.Style(ColorBaseBg).Foreground(ColorSlateBlue)
	StyleViolet      = DefaultTheme.Style(ColorBaseBg).Foreground(ColorViolet)
	StyleBoldWhite   = DefaultTheme.Style(ColorBaseBg).Foreground(ColorTextPrimary).Bold(true)
	StyleTableHeader = DefaultTheme.Style(ColorBaseBg).Foreground(ColorTextCaption)

	StyleBadgeWaste   = DefaultTheme.Style(DefaultTheme.StatusFlagBg).Foreground(DefaultTheme.StatusFlag).Bold(true)
	StyleBadgeOptimal = DefaultTheme.Style(DefaultTheme.StatusOptimalBg).Foreground(DefaultTheme.StatusOptimal).Bold(true)
	StyleBadgeBlock   = DefaultTheme.Style(DefaultTheme.StatusBlockBg).Foreground(DefaultTheme.StatusBlock).Bold(true)
	StyleBadgeAnchor  = DefaultTheme.Style(DefaultTheme.StatusInfoBg).Foreground(DefaultTheme.StatusInfo).Bold(true)
	StyleBadgeRisk    = DefaultTheme.Style(DefaultTheme.StatusRiskBg).Foreground(DefaultTheme.StatusRisk).Bold(true)

	StyleKeyBadge = DefaultTheme.Style(ColorSurface).Foreground(ColorIndigo).Bold(true).Padding(0, 1)
	StyleDemoBadge = DefaultTheme.Style(DefaultTheme.StatusFlagBg).Foreground(DefaultTheme.StatusFlag).Bold(true).Padding(0, 1)

	StyleTabActive   = DefaultTheme.Style(ColorSurface).Foreground(ColorTextPrimary).Bold(true).Padding(0, 1)
	StyleTabInactive = DefaultTheme.Style(ColorSurface).Foreground(ColorTextSecondary).Padding(0, 1)
	StyleStatusBar   = DefaultTheme.Style(ColorSurface).Foreground(ColorTextSecondary)

	StyleCard      = DefaultTheme.PaneStyle(false, ColorSurface).Padding(0, 1)
	StyleModal     = DefaultTheme.ModalStyle(false).Padding(1, 2)
	StyleCursorRow = DefaultTheme.Style(ColorCursor).Foreground(ColorTextPrimary).Bold(true)
)
