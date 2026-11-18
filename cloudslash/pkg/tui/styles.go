// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import "github.com/charmbracelet/lipgloss"

// CloudSlash Horizon Sovereign Design System
// Apple Pro / Linear Industrial Minimalism: Understated confidence,
// quiet hairlines, and generous spatial hierarchy. Zero emoji clutter.
var (
	// Base Surface Palette (Warm Obsidian)
	ColorBaseBg   = lipgloss.Color("#121214") // Warm Obsidian base
	ColorSurface  = lipgloss.Color("#18181B") // Subtle elevated surface
	ColorDivider  = lipgloss.Color("#27272A") // Quiet Zinc hairline divider
	ColorBorder   = lipgloss.Color("#3F3F46") // Modal border
	ColorCursor   = lipgloss.Color("#202024") // Subtle cursor focus row

	// Typography Palette
	ColorTextPrimary   = lipgloss.Color("#F2F0EB") // Warm off-white
	ColorTextSecondary = lipgloss.Color("#A1A1AA") // Muted zinc
	ColorTextCaption   = lipgloss.Color("#71717A") // Quiet caption zinc

	// Refined Semantic Accent Tokens
	ColorSage       = lipgloss.Color("#50FA7B") // Eucalyptus / Forest Sage — healthy, active, verified
	ColorOchre      = lipgloss.Color("#F1FA8C") // Warm Ochre — warnings, attention, drift
	ColorTerracotta = lipgloss.Color("#FF5555") // Muted Terracotta — waste, deletions, violations
	ColorSlateBlue  = lipgloss.Color("#8BE9FD") // Slate Blue — network, telemetry, links
	ColorViolet     = lipgloss.Color("#BD93F9") // Muted Lavender — cryptographic audit ledger

	// Text Styles
	StyleTitle       = lipgloss.NewStyle().Foreground(ColorTextPrimary).Bold(true)
	StyleSubtitle    = lipgloss.NewStyle().Foreground(ColorTextSecondary)
	StyleCaption     = lipgloss.NewStyle().Foreground(ColorTextCaption)
	StyleSage        = lipgloss.NewStyle().Foreground(ColorSage)
	StyleOchre       = lipgloss.NewStyle().Foreground(ColorOchre)
	StyleTerracotta  = lipgloss.NewStyle().Foreground(ColorTerracotta).Bold(true)
	StyleSlateBlue   = lipgloss.NewStyle().Foreground(ColorSlateBlue)
	StyleViolet      = lipgloss.NewStyle().Foreground(ColorViolet)
	StyleBoldWhite   = lipgloss.NewStyle().Foreground(ColorTextPrimary).Bold(true)
	StyleTableHeader = lipgloss.NewStyle().Foreground(ColorTextCaption).Bold(true)

	// Clean Typographic Badges (No garish neon blocks)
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
			Foreground(ColorTextSecondary).
			Background(ColorDivider).
			Padding(0, 1)

	// Tab Styles
	StyleTabActive = lipgloss.NewStyle().
			Foreground(ColorTextPrimary).
			Background(ColorDivider).
			Bold(true).
			Padding(0, 1)

	StyleTabInactive = lipgloss.NewStyle().
			Foreground(ColorTextCaption).
			Padding(0, 1)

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
			Background(ColorCursor)
)
