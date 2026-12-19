// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/carbon"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// ── Time formatting utilities ───────────────────────────────────────────────────

func formatLastAccessed(timestamp string) string {
	if timestamp == "" {
		return sDim.Render("Unknown")
	}

	t, err := time.Parse(time.RFC3339, timestamp)
	if err != nil {
		t, err = time.Parse(time.RFC3339Nano, timestamp)
		if err != nil {
			return sDim.Render("Invalid format")
		}
	}

	duration := time.Since(t)
	daysSinceAccess := duration.Hours() / 24
	if daysSinceAccess > 90 {
		return sAmber.Render(durationRound(duration))
	}

	if duration < 24*time.Hour {
		return sEmerald.Bold(true).Render("Just now") + " · " + formatRelativeTime(duration)
	}

	return formatRelativeTime(duration)
}

func durationRound(d time.Duration) string {
	switch {
	case d.Abs() < time.Minute:
		return "< 1 minute ago"
	case d.Abs() < time.Hour:
		return fmt.Sprintf("%.0f minutes ago", d.Minutes())
	case d.Abs() < 24*time.Hour:
		return fmt.Sprintf("%.0f hours ago", d.Hours())
	case d.Abs() < 7*24*time.Hour:
		return fmt.Sprintf("%.0f days ago", d.Hours()/24)
	case d.Abs() < 30*24*time.Hour:
		return fmt.Sprintf("%.0f weeks ago", d.Hours()/(7*24))
	case d.Abs() < 365*24*time.Hour:
		return fmt.Sprintf("%.0f months ago", d.Hours()/(30*24))
	default:
		return fmt.Sprintf("%.0f years ago", d.Hours()/(365*24))
	}
}

func getLastAccessedFromProps(props map[string]interface{}) string {
	if props == nil {
		return ""
	}
	if v, ok := props["last_accessed"].(string); ok {
		return v
	}
	return ""
}

func getDaysSinceAccess(timestamp string) float64 {
	if timestamp == "" {
		return 9999
	}
	t, err := time.Parse(time.RFC3339, timestamp)
	if err != nil {
		t, err = time.Parse(time.RFC3339Nano, timestamp)
		if err != nil {
			return 9999
		}
	}
	return time.Since(t).Hours() / 24
}

func formatRelativeTime(d time.Duration) string {
	switch {
	case d.Abs() < time.Minute:
		return "< 1m ago"
	case d.Abs() < time.Hour:
		return fmt.Sprintf("%.0fm ago", d.Minutes())
	case d.Abs() < 24*time.Hour:
		return fmt.Sprintf("%.0fh ago", d.Hours())
	case d.Abs() < 7*24*time.Hour:
		return fmt.Sprintf("%.0fd ago", d.Hours()/24)
	case d.Abs() < 30*24*time.Hour:
		return fmt.Sprintf("%.0fw ago", d.Hours()/(7*24))
	case d.Abs() < 365*24*time.Hour:
		return fmt.Sprintf("%.0fmo ago", d.Hours()/(30*24))
	default:
		return durationRound(d)
	}
}

// ── Shared Helpers ─────────────────────────────────────────────────────────────

func clampInt(v, lo, hi int) int {
	if hi < lo {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (d Dashboard) visibleNodesList() []*NodeRow {
	var list []*NodeRow
	for _, n := range d.visibleNodes {
		if n.Resource != nil {
			list = append(list, n.Resource)
		}
	}
	if len(list) == 0 && len(d.display) > 0 {
		for i := range d.display {
			if d.inPluginScope(&d.display[i]) {
				list = append(list, &d.display[i])
			}
		}
	}
	return list
}

func isNodeWaste(n *NodeRow) bool {
	if n == nil {
		return false
	}
	if n.Verdict == "DELETE" || n.Verdict == "BLOCK" || n.Verdict == "RISK" || n.Verdict == "FLAG" {
		return true
	}
	if n.Props != nil {
		if w, ok := n.Props["is_waste"].(bool); ok && w {
			return true
		}
	}
	return false
}

func (d Dashboard) wasteNodes() []*NodeRow {
	var waste []*NodeRow
	for i := range d.display {
		n := &d.display[i]
		if isNodeWaste(n) && d.inPluginScope(n) {
			waste = append(waste, n)
		}
	}
	sort.SliceStable(waste, func(i, j int) bool {
		if waste[i].Cost != waste[j].Cost {
			return waste[i].Cost > waste[j].Cost
		}
		return waste[i].ID < waste[j].ID
	})
	return waste
}

func wasteReasonFor(n *NodeRow) string {
	if n == nil {
		return ""
	}
	if n.Props != nil {
		for _, k := range []string{"waste_reason", "Reason", "reason"} {
			if r, ok := n.Props[k].(string); ok && strings.TrimSpace(r) != "" {
				return strings.TrimSpace(r)
			}
		}
		if state, ok := n.Props["State"].(string); ok && state == "available" {
			return "unattached resource"
		}
		if dc, ok := n.Props["data_classification"].(string); ok && dc == "PII" {
			return "sovereign PII boundary"
		}
	}
	switch n.Verdict {
	case "RISK":
		return "elevated spot / error risk"
	case "BLOCK":
		return "policy boundary block"
	default:
		return "idle / zero utilization"
	}
}

// scrollWindow computes a [start, end) slice range that keeps cursor visible within height rows.
func scrollWindow(cursor, total, height int) (int, int) {
	if total <= 0 || height <= 0 {
		return 0, 0
	}
	if cursor < 0 {
		cursor = 0
	}
	if cursor >= total {
		cursor = total - 1
	}
	if total <= height {
		return 0, total
	}
	start := cursor - height/2
	if start < 0 {
		start = 0
	}
	if start+height > total {
		start = total - height
	}
	return start, start + height
}

// estimateNodeCarbon estimates monthly kWh, annual kgCO2e, and grid intensity
// using resource properties when available (falling back to standard baselines).
func estimateNodeCarbon(n *NodeRow) (monthlyKWh, annualKg, gridFactor float64) {
	if n == nil {
		return 0, 0, carbon.GridCarbonIntensity("")
	}
	gridFactor = carbon.GridCarbonIntensity(n.Region)
	vcpu := 2
	ramGB := 4.0
	storageGB := 30.0
	if n.Props != nil {
		if v := toFloat(n.Props["vcpu"]); v >= 1 {
			vcpu = int(v)
		} else if v := toFloat(n.Props["vcpus"]); v >= 1 {
			vcpu = int(v)
		}
		if r := toFloat(n.Props["ram_gb"]); r > 0 {
			ramGB = r
		} else if r := toFloat(n.Props["memory_gb"]); r > 0 {
			ramGB = r
		}
		if s := toFloat(n.Props["size_gb"]); s > 0 {
			storageGB = s
		}
	}
	rt := strings.ToLower(n.Rtype)
	if strings.Contains(rt, "volume") || strings.Contains(rt, "disk") || strings.Contains(rt, "snapshot") || strings.Contains(rt, "bucket") {
		monthlyKWh, annualKg = carbon.EstimateStorageCarbon(n.Region, storageGB)
		return monthlyKWh, annualKg, gridFactor
	}
	monthlyKWh, annualKg = carbon.EstimateComputeCarbon(n.Region, vcpu, ramGB, storageGB)
	return monthlyKWh, annualKg, gridFactor
}

func pad(s string, n int) string {
	if len(s) >= n {
		return s[:n]
	}
	return s + strings.Repeat(" ", max(0, n-len(s)))
}

func padCol(s string, n int) string {
	w := lipgloss.Width(s)
	if w >= n {
		return s
	}
	return s + strings.Repeat(" ", n-w)
}

func rule(w int) string {
	if w <= 0 {
		return ""
	}
	return strings.Repeat("─", w)
}

// highlightRow renders an unbroken full-width cursor row with a left eucalyptus bar,
// stripping inner ANSI resets that would otherwise break the row background color.
func highlightRow(s string, w int) string {
	plain := ansi.Strip(s)
	plain = strings.TrimPrefix(plain, "> ")
	plain = strings.TrimPrefix(plain, "  ")
	bar := lipgloss.NewStyle().Foreground(ColorIndigo).Background(ColorCursor).Bold(true).Render("▌ ")
	bodyW := max(1, w-2)
	body := StyleCursorRow.Width(bodyW).Render(truncStr(plain, bodyW))
	return bar + body
}

// formatKeyHints renders compact, scannable keycap-style status hints.
func formatKeyHints(pairs [][2]string) string {
	keyStyle := lipgloss.NewStyle().Foreground(ColorIndigo).Background(ColorSurface).Bold(true)
	lblStyle := lipgloss.NewStyle().Foreground(ColorTextSecondary).Background(ColorSurface)
	sepStyle := lipgloss.NewStyle().Foreground(ColorDivider).Background(ColorSurface)
	parts := make([]string, 0, len(pairs))
	for _, p := range pairs {
		parts = append(parts, keyStyle.Render(p[0])+" "+lblStyle.Render(p[1]))
	}
	return strings.Join(parts, sepStyle.Render("  ·  "))
}

// friendlyResourceName extracts a readable short resource name from a NodeRow,
// avoiding identical truncated "crn:devi:aws:..." prefixes in tables and trees.
func friendlyResourceName(n *NodeRow, maxLen int) string {
	if n == nil {
		return ""
	}
	name := strings.TrimSpace(n.Name)
	if name == "" {
		name = n.shortID()
	}
	if strings.HasPrefix(name, "crn:") {
		parts := strings.Split(name, ":")
		last := parts[len(parts)-1]
		if last != "" {
			if len(parts) >= 2 && parts[len(parts)-2] != "" && !strings.HasPrefix(parts[len(parts)-2], "0000") {
				name = parts[len(parts)-2] + "/" + last
			} else {
				name = last
			}
		}
	}
	return truncStr(name, maxLen)
}

// ── Visual Data Density & Telemetry Primitives ──────────────────────────────────

var sparkBlocks = []rune{' ', '▂', '▃', '▄', '▅', '▆', '▇', '█'}

func RenderSparkline(values []float64, width int) string {
	if len(values) == 0 || width <= 0 {
		return ""
	}
	var samples []float64
	if len(values) <= width {
		samples = values
	} else {
		samples = values[len(values)-width:]
	}
	minVal, maxVal := samples[0], samples[0]
	for _, v := range samples {
		if v < minVal {
			minVal = v
		}
		if v > maxVal {
			maxVal = v
		}
	}
	delta := maxVal - minVal
	if delta == 0 {
		delta = 1
	}
	var b strings.Builder
	for _, v := range samples {
		norm := (v - minVal) / delta
		idx := int(norm * float64(len(sparkBlocks)-1))
		if idx < 0 {
			idx = 0
		}
		if idx >= len(sparkBlocks) {
			idx = len(sparkBlocks) - 1
		}
		b.WriteRune(sparkBlocks[idx])
	}
	return b.String()
}

func RenderProgressBar(ratio float64, width int, filledStyle lipgloss.Style) string {
	if width <= 0 {
		return ""
	}
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	filled := int(ratio * float64(width))
	empty := width - filled
	var res strings.Builder
	if filled > 0 {
		res.WriteString(filledStyle.Render(strings.Repeat("█", filled)))
	}
	if empty > 0 {
		res.WriteString(StyleCaption.Render(strings.Repeat("░", empty)))
	}
	return res.String()
}

type BarSegment struct {
	Label string
	Ratio float64
	Style lipgloss.Style
}

func RenderSegmentBar(segments []BarSegment, width int) string {
	if width <= 0 {
		return ""
	}
	var b strings.Builder
	used := 0
	for i, s := range segments {
		var count int
		if i == len(segments)-1 {
			count = max(0, width-used)
		} else {
			count = int(s.Ratio * float64(width))
			if count+used > width {
				count = width - used
			}
		}
		if count > 0 {
			b.WriteString(s.Style.Render(strings.Repeat("■", count)))
			used += count
		}
	}
	return b.String()
}

func formatCost(cost float64, maxWidth int) string {
	var costStr string
	if cost == 0 {
		costStr = "— /mo"
	} else if cost == float64(int(cost)) {
		costStr = fmt.Sprintf("$%.0f/mo", cost)
	} else {
		costStr = fmt.Sprintf("$%.2f/mo", cost)
	}

	leftPadding := maxWidth - len(costStr)
	if leftPadding > 0 {
		return strings.Repeat(" ", leftPadding) + costStr
	}
	return costStr
}

func statusStyled(s string) string {
	if strings.Contains(s, "VIOLATION") {
		return sRose.Render(s)
	}
	return sEmerald.Render(s)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// ── Sub-view Overlay Renderers ────────────────────────────────────────────────

func (d Dashboard) renderConnDetail(h int) string {
	if d.selConn >= len(d.conns) {
		return "No connection selected. [Esc] Back"
	}
	c := d.conns[d.selConn]
	lines := []string{
		StyleBoldWhite.Render(fmt.Sprintf("CROSS-CLOUD LINK DETAIL — %s (%s)", c.CIDR, c.Provs)),
		StyleCaption.Render(rule(d.w - 2)),
		"",
		fmt.Sprintf("  Status:     %s", statusStyled(c.Status)),
		fmt.Sprintf("  Nodes:      %d", c.Count),
		fmt.Sprintf("  Egress:     $%.2f/mo", c.CostMo),
		"",
		StyleCaption.Render("Press [Esc] to return"),
	}
	return fitFrame(strings.Join(lines, "\n"), d.w, h)
}

func (d Dashboard) renderEgressCalc(h int) string {
	totalEgress := 0.0
	for _, c := range d.conns {
		totalEgress += c.CostMo
	}
	lines := []string{
		StyleBoldWhite.Render("INTER-ZONE EGRESS CALCULATOR"),
		StyleCaption.Render(rule(d.w - 2)),
		"",
		fmt.Sprintf("  Current Egress Spend: %s", StyleOchre.Render(fmt.Sprintf("$%.2f/mo", totalEgress))),
		fmt.Sprintf("  Consolidated Est:     %s", StyleSage.Render("$0.00/mo")),
		"",
		StyleCaption.Render("Press [Esc] to return"),
	}
	return fitFrame(strings.Join(lines, "\n"), d.w, h)
}

func (d Dashboard) renderHistory(h int) string {
	lines := []string{
		StyleBoldWhite.Render("S.A.U. SAGA & TIMELINE AUDIT"),
		StyleCaption.Render(rule(d.w - 2)),
		"",
	}
	if len(d.sauLog) == 0 {
		lines = append(lines, StyleSubtitle.Render("  No recorded mutations in local ledger snapshot."))
	} else {
		for _, e := range d.sauLog {
			lines = append(lines, fmt.Sprintf("  %-12s %-10s %s", e.TS, e.Action, e.Node))
		}
	}
	lines = append(lines, "", StyleCaption.Render("Press [Esc] to return"))
	return fitFrame(strings.Join(lines, "\n"), d.w, h)
}

func (d Dashboard) renderRevert(h int) string {
	lines := []string{
		StyleBoldWhite.Render("REVERT MUTATION"),
		StyleCaption.Render(rule(d.w - 2)),
		"",
		"  [1] Release state block",
		"  [2] Exempt from policy rule",
		"  [3] Revert previous remediation plan",
		"",
		StyleCaption.Render("Press [Esc] to cancel"),
	}
	return fitFrame(strings.Join(lines, "\n"), d.w, h)
}
