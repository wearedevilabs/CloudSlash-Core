// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import "github.com/charmbracelet/lipgloss"

// CloudSlash TUI Design System
// Warm obsidian surfaces, parchment typography, eucalyptus primary, terracotta waste accents.
var (
	// Base Surface Palette (Warm Obsidian & Slate)
	ColorBaseBg  = lipgloss.Color("#0D100F") // Deep warm charcoal canvas
	ColorSurface = lipgloss.Color("#151A18") // Elevated card / bar surface
	ColorDivider = lipgloss.Color("#26302C") // Quiet eucalyptus-tinted hairline
	ColorBorder  = lipgloss.Color("#3A7D6F") // Eucalyptus accent border for modals/focus
	ColorCursor  = lipgloss.Color("#1B2A25") // Soft eucalyptus-tinted cursor row

	// Typography Palette
	ColorTextPrimary   = lipgloss.Color("#EFECE6") // Warm parchment off-white
	ColorTextSecondary = lipgloss.Color("#9BA6A1") // Muted sage-gray
	ColorTextCaption   = lipgloss.Color("#63706A") // Quiet caption slate

	// Semantic Accent Palette (Restrained & high-contrast)
	ColorIndigo     = lipgloss.Color("#4BA692") // Brand primary eucalyptus & active focus
	ColorIndigoBg   = lipgloss.Color("#2C6E5F") // Active tab pill background
	ColorSage       = lipgloss.Color("#52C49B") // Emerald — optimal, verified, greenops
	ColorOchre      = lipgloss.Color("#E9B44C") // Warm amber — review, warning, demo
	ColorTerracotta = lipgloss.Color("#E06C53") // Terracotta — waste, deletions, violations
	ColorSlateBlue  = lipgloss.Color("#64B5C9") // Muted teal-cyan — resources, topology, links
	ColorViolet     = lipgloss.Color("#B8B2A6") // Warm stone — plans, plugins, audit ledger

	// Text Styles
	StyleTitle       = lipgloss.NewStyle().Foreground(ColorTextPrimary).Bold(true)
	StyleSubtitle    = lipgloss.NewStyle().Foreground(ColorTextSecondary)
	StyleCaption     = lipgloss.NewStyle().Foreground(ColorTextCaption)
	StyleIndigo      = lipgloss.NewStyle().Foreground(ColorIndigo).Bold(true)
	StyleSage        = lipgloss.NewStyle().Foreground(ColorSage)
	StyleOchre       = lipgloss.NewStyle().Foreground(ColorOchre)
	StyleTerracotta  = lipgloss.NewStyle().Foreground(ColorTerracotta).Bold(true)
	StyleSlateBlue   = lipgloss.NewStyle().Foreground(ColorSlateBlue)
	StyleViolet      = lipgloss.NewStyle().Foreground(ColorViolet)
	StyleBoldWhite   = lipgloss.NewStyle().Foreground(ColorTextPrimary).Bold(true)
	StyleTableHeader = lipgloss.NewStyle().Foreground(ColorTextSecondary).Bold(true)

	// Clean Typographic Badges
	StyleBadgeWaste = lipgloss.NewStyle().
			Foreground(ColorTerracotta).
			Bold(true)

	StyleBadgeOptimal = lipgloss.NewStyle().
			Foreground(ColorSage).
			Bold(true)

	StyleBadgeBlock = lipgloss.NewStyle().
			Foreground(ColorTerracotta).
			Bold(true)

	StyleBadgeAnchor = lipgloss.NewStyle().
			Foreground(ColorSlateBlue).
			Bold(true)

	StyleBadgeRisk = lipgloss.NewStyle().
			Foreground(ColorOchre).
			Bold(true)

	StyleKeyBadge = lipgloss.NewStyle().
			Foreground(ColorIndigo).
			Background(ColorSurface).
			Bold(true).
			Padding(0, 1)

	StyleDemoBadge = lipgloss.NewStyle().
			Foreground(ColorBaseBg).
			Background(ColorOchre).
			Bold(true).
			Padding(0, 1)

	// Tab Styles
	StyleTabActive = lipgloss.NewStyle().
			Foreground(ColorTextPrimary).
			Background(ColorIndigoBg).
			Bold(true).
			Padding(0, 1)

	StyleTabInactive = lipgloss.NewStyle().
			Foreground(ColorTextSecondary).
			Padding(0, 1)

	// Status Strip Style
	StyleStatusBar = lipgloss.NewStyle().
			Background(ColorSurface).
			Foreground(ColorTextSecondary)

	// Card & Container Styles
	StyleCard = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(ColorDivider).
			Background(ColorSurface).
			Padding(0, 1)

	StyleModal = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(ColorBorder).
			Background(ColorSurface).
			Padding(1, 2)

	StyleCursorRow = lipgloss.NewStyle().
			Background(ColorCursor).
			Foreground(ColorTextPrimary).
			Bold(true)
)
