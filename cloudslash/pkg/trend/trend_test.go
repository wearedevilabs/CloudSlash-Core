// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package trend

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// writeTrend writes the given JSON lines (with trailing newlines) to
// dir/trend.jsonl, truncating any prior contents.
func writeTrend(t *testing.T, dir string, lines ...string) {
	t.Helper()
	p := filepath.Join(dir, "trend.jsonl")
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		t.Fatalf("open ledger: %v", err)
	}
	defer f.Close()
	for _, l := range lines {
		if _, err := f.WriteString(l + "\n"); err != nil {
			t.Fatalf("write ledger: %v", err)
		}
	}
}

// entry marshals an Entry n days ago (relative to now) to its JSONL form.
func entry(daysAgo int, waste int, savings float64) string {
	e := Entry{
		Timestamp:  time.Now().AddDate(0, 0, -daysAgo).Truncate(time.Second),
		WasteCount: waste,
		Savings:    savings,
	}
	b, _ := json.Marshal(e)
	return string(b)
}

func TestLoadMissingFileReturnsNil(t *testing.T) {
	out, err := Load(t.TempDir(), 30)
	if err != nil {
		t.Fatalf("Load on missing ledger: %v", err)
	}
	if out != nil {
		t.Errorf("missing ledger: got %d entries, want nil", len(out))
	}
}

func TestLoadFiltersEntriesOlderThanDays(t *testing.T) {
	dir := t.TempDir()
	// One recent, one 40 days old — the old one must be excluded by days=30.
	writeTrend(t, dir, entry(2, 1, 10.5), entry(40, 9, 100.0))

	out, err := Load(dir, 30)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(out) != 1 {
		t.Fatalf("Load() = %d entries, want 1 (oldest filtered)", len(out))
	}
	if out[0].WasteCount != 1 {
		t.Errorf("surviving entry WasteCount = %d, want 1", out[0].WasteCount)
	}
	if out[0].Savings != 10.5 {
		t.Errorf("surviving entry Savings = %v, want 10.5", out[0].Savings)
	}
}

func TestLoadSkipsMalformedLines(t *testing.T) {
	dir := t.TempDir()
	writeTrend(t, dir, "this is not json", entry(1, 2, 5.0))

	out, err := Load(dir, 30)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(out) != 1 {
		t.Errorf("Load() = %d entries, want 1 (corrupt line skipped)", len(out))
	}
}

func TestLoadIgnoresBlankLines(t *testing.T) {
	dir := t.TempDir()
	writeTrend(t, dir, "", "", entry(0, 1, 1.0), "")

	out, err := Load(dir, 30)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(out) != 1 {
		t.Errorf("Load() = %d entries, want 1 (blank lines ignored)", len(out))
	}
}

func TestLoadReturnsAscendingChronologicalOrder(t *testing.T) {
	dir := t.TempDir()
	// Written out of order; Load must return them ascending by timestamp.
	writeTrend(t, dir, entry(4, 1, 1), entry(2, 2, 2), entry(1, 3, 3))

	out, err := Load(dir, 30)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(out) != 3 {
		t.Fatalf("Load() = %d entries, want 3", len(out))
	}
	for i := 1; i < len(out); i++ {
		if !out[i-1].Timestamp.Before(out[i].Timestamp) {
			t.Errorf("entries not ascending at index %d: %v >= %v",
				i, out[i-1].Timestamp, out[i].Timestamp)
		}
	}
}
