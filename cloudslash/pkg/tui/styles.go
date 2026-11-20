// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import "github.com/charmbracelet/lipgloss"

// CloudSlash Horizon Design System
// Minimal industrial layout with intentional, high-contrast semantic color accents.
var (
	// Base Surface Palette (Deep Slate / Obsidian)
	ColorBaseBg   = lipgloss.Color("#101218") // Deep obsidian canvas
	ColorSurface  = lipgloss.Color("#161922") // Subtle elevated card/bar surface
	ColorDivider  = lipgloss.Color("#272C3A") // Quiet slate hairline divider
	ColorBorder   = lipgloss.Color("#4F46E5") // Indigo accent border for modals/focus
	ColorCursor   = lipgloss.Color("#1F2436") // Soft indigo-tinted cursor row

	// Typography Palette
	ColorTextPrimary   = lipgloss.Color("#F3F4F6") // Crisp off-white
	ColorTextSecondary = lipgloss.Color("#9CA3AF") // Cool muted gray
	ColorTextCaption   = lipgloss.Color("#6B7280") // Quiet caption slate

	// Semantic Accent Palette (Minimal yet expressive)
	ColorIndigo     = lipgloss.Color("#818CF8") // Brand primary & active focus
	ColorIndigoBg   = lipgloss.Color("#4338CA") // Active tab pill background
	ColorSage       = lipgloss.Color("#34D399") // Mint emerald — optimal, verified, greenops
	ColorOchre      = lipgloss.Color("#FBBF24") // Warm amber — review, warning, demo
	ColorTerracotta = lipgloss.Color("#FB7185") // Coral rose — waste, deletions, violations
	ColorSlateBlue  = lipgloss.Color("#38BDF8") // Crisp sky cyan — resources, topology, links
	ColorViolet     = lipgloss.Color("#A78BFA") // Soft lavender — plans, plugins, audit ledger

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
	StyleTableHeader = lipgloss.NewStyle().Foreground(ColorIndigo).Bold(true)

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
			Foreground(ColorSlateBlue).
			Background(ColorSurface).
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
			Foreground(ColorTextPrimary)
)
