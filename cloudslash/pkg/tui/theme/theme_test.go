// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package theme

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestThemeModesAndGlyphs(t *testing.T) {
	dark := New(true, false, false)
	if dark.Glyphs.Brand != "◆" || dark.Glyphs.Optimal != "●" {
		t.Fatalf("unexpected unicode glyphs: %+v", dark.Glyphs)
	}

	light := New(false, false, true)
	if light.Glyphs.Brand != "*" || light.Glyphs.FoldOpen != "v" {
		t.Fatalf("unexpected ascii glyphs: %+v", light.Glyphs)
	}

	nc := New(true, true, false)
	if _, ok := nc.AccentPrimary.(lipgloss.NoColor); !ok {
		t.Fatalf("expected NoColor when noColor=true, got %T", nc.AccentPrimary)
	}
}

func TestTruncateCRNAndMiddleEllipsis(t *testing.T) {
	crn := "crn:devi:aws:us-east-1:ec2/volume:vol-0a9f8c2d1e4b9031"
	got := TruncateCRN(crn, 28)
	if !strings.HasSuffix(got, "vol-0a9f8c2d1e4b9031") {
		t.Fatalf("expected suffix preserved, got %q", got)
	}
	if ansi.StringWidth(got) > 28 {
		t.Fatalf("expected width <= 28, got %d (%q)", ansi.StringWidth(got), got)
	}

	digest := "sha256:9f4e2c1188aabbccddeeff0011223344a12b80"
	mid := MiddleEllipsis(digest, 21)
	if !strings.HasPrefix(mid, "sha256:") || !strings.HasSuffix(mid, "a12b80") {
		t.Fatalf("expected prefix and suffix preserved, got %q", mid)
	}
	if ansi.StringWidth(mid) > 21 {
		t.Fatalf("expected width <= 21, got %d", ansi.StringWidth(mid))
	}
}

func TestRenderRowWidthAndSanitize(t *testing.T) {
	th := New(true, false, false)
	row := th.RenderRow([]Cell{
		{Text: "RECLAIM", Width: 9, Style: th.Style(th.StatusInfoBg).Foreground(th.StatusInfo), KeepBg: true},
		{Text: "unattached-gp3-2tb", Width: 24, Style: th.Style(th.BgSelection).Foreground(th.TextPrimary)},
		{Text: "$1,240/mo", Width: 10, Align: lipgloss.Right, Style: th.Style(th.BgSelection).Foreground(th.TextPrimary).Bold(true)},
	}, th.BgSelection, 60, true)

	if w := ansi.StringWidth(row); w != 60 {
		t.Fatalf("expected exact row width 60, got %d", w)
	}

	dirty := "\x1b[31mevil-tag\x1b[0m"
	if clean := Sanitize(dirty); clean != "evil-tag" {
		t.Fatalf("expected sanitized string, got %q", clean)
	}
}
