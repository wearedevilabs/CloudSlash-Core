// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package theme

import (
	"fmt"
	"image/color"
	"math"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Cell represents a styled cell in a horizontal row.
type Cell struct {
	Text   string
	Width  int
	Align  lipgloss.Position
	Style  lipgloss.Style
	KeepBg bool // Keep cell's own pill background instead of overriding with rowBg
}

// RenderRow renders cells horizontally without ANSI reset clobbering across rowBg.
func (t Theme) RenderRow(cells []Cell, rowBg color.Color, totalWidth int, selected bool) string {
	if totalWidth <= 0 {
		return ""
	}
	var b strings.Builder
	used := 0
	for i, c := range cells {
		if i > 0 {
			gap := t.Style(rowBg).Render(" ")
			if selected && t.NoColor {
				gap = lipgloss.NewStyle().Reverse(true).Render(" ")
			}
			b.WriteString(gap)
			used++
		}
		if used >= totalWidth {
			break
		}
		w := c.Width
		if w <= 0 {
			w = ansi.StringWidth(c.Text)
		}
		if used+w > totalWidth {
			w = max(0, totalWidth-used)
		}
		txt := ansi.Truncate(c.Text, w, "…")
		st := c.Style
		if !c.KeepBg && !t.NoColor && rowBg != nil {
			st = st.Background(rowBg)
		}
		if selected && t.NoColor {
			st = st.Reverse(true)
		}
		rendered := st.Width(w).Align(c.Align).Render(txt)
		b.WriteString(rendered)
		used += w
	}
	if used < totalWidth {
		pad := strings.Repeat(" ", totalWidth-used)
		padStyle := t.Style(rowBg)
		if selected && t.NoColor {
			padStyle = padStyle.Reverse(true)
		}
		b.WriteString(padStyle.Render(pad))
	}
	return b.String()
}

// PreserveRowBg rewrites full SGR resets inside externally styled spans so rowBg persists.
func PreserveRowBg(inner, bgSGR string) string {
	s := strings.ReplaceAll(inner, "\x1b[0m", "\x1b[39;22m"+bgSGR)
	return strings.ReplaceAll(s, "\x1b[m", "\x1b[39;22m"+bgSGR)
}

// TruncateCRN preserves the discriminating right-hand resource ID suffix in narrow cells.
func TruncateCRN(crn string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	w := ansi.StringWidth(crn)
	if w <= maxWidth {
		return crn
	}
	if maxWidth == 1 {
		return "…"
	}
	cut := w - maxWidth + 1 // +1 cell for the "…" prefix
	return ansi.TruncateLeft(crn, cut, "…")
}

// MiddleEllipsis preserves both prefix and suffix of cryptographic digests (e.g. sha256:9f4e2c…a12b80).
func MiddleEllipsis(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if ansi.StringWidth(s) <= maxWidth {
		return s
	}
	if maxWidth <= 3 {
		return ansi.Truncate(s, maxWidth, "…")
	}
	headW := (maxWidth - 1) * 2 / 3
	tailW := maxWidth - 1 - headW
	runes := []rune(s)
	if len(runes) <= headW+tailW {
		return s
	}
	return string(runes[:headW]) + "…" + string(runes[len(runes)-tailW:])
}

// Sanitize strips untrusted ANSI escape sequences from cloud resource tags and plugin output.
func Sanitize(s string) string {
	return ansi.Strip(s)
}

// FormatInt formats an integer with comma thousand-separators.
func FormatInt(n int) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := strconv.Itoa(n)
	if len(s) <= 3 {
		if neg {
			return "-" + s
		}
		return s
	}
	var out []byte
	rem := len(s) % 3
	if rem > 0 {
		out = append(out, s[:rem]...)
	}
	for i := rem; i < len(s); i += 3 {
		if len(out) > 0 {
			out = append(out, ',')
		}
		out = append(out, s[i:i+3]...)
	}
	if neg {
		return "-" + string(out)
	}
	return string(out)
}

// FormatCurrency formats a monthly dollar figure with comma separators (e.g. $1,840).
func FormatCurrency(v float64) string {
	rounded := int(math.Round(math.Abs(v)))
	if v < 0 {
		return "-$" + FormatInt(rounded)
	}
	return "$" + FormatInt(rounded)
}

// FormatCompactCurrency formats larger amounts cleanly (e.g. $30.3k).
func FormatCompactCurrency(v float64) string {
	abs := math.Abs(v)
	sign := ""
	if v < 0 {
		sign = "-"
	}
	if abs >= 1000 {
		return fmt.Sprintf("%s$%.1fk", sign, abs/1000.0)
	}
	return fmt.Sprintf("%s$%d", sign, int(math.Round(abs)))
}

// StatusBadge returns a dual-channel (1-cell glyph + terse label + WCAG AA color) badge.
func (t Theme) StatusBadge(verdict string, pillBg bool) (string, color.Color, color.Color) {
	v := strings.ToUpper(strings.TrimSpace(verdict))
	switch v {
	case "OPT", "OPTIMAL", "HEALTHY", "READY", "VERIFIED":
		bg := t.BgCanvas
		if pillBg {
			bg = t.StatusOptimalBg
		}
		return t.Glyphs.Optimal + " " + v, t.StatusOptimal, bg
	case "FLAG", "SHRINK", "PENDING", "UPDATE":
		bg := t.BgCanvas
		if pillBg {
			bg = t.StatusFlagBg
		}
		return t.Glyphs.Flag + " " + v, t.StatusFlag, bg
	case "RISK", "CROSS-SCOPE", "EXPIRING":
		bg := t.BgCanvas
		if pillBg {
			bg = t.StatusRiskBg
		}
		return t.Glyphs.Risk + " " + v, t.StatusRisk, bg
	case "BLCK", "BLOCK", "BLOCKED", "DELETE", "VIOLATION", "ERROR":
		bg := t.BgCanvas
		if pillBg {
			bg = t.StatusBlockBg
		}
		return t.Glyphs.Block + " " + v, t.StatusBlock, bg
	default:
		bg := t.BgCanvas
		if pillBg {
			bg = t.StatusInfoBg
		}
		return t.Glyphs.Optimal + " " + v, t.StatusInfo, bg
	}
}
