// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package history

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFileBackendAppendLoad(t *testing.T) {
	dir := t.TempDir()
	c := NewClient(NewLocalBackend(filepath.Join(dir, "ledger.jsonl")))

	if err := c.Append(Snapshot{
		Timestamp:        1,
		TotalMonthlyCost: 100,
		WasteCount:       1,
		ResourceCounts:   map[string]int{"EC2": 2},
	}); err != nil {
		t.Fatalf("Append: %v", err)
	}
	if err := c.Append(Snapshot{Timestamp: 2, TotalMonthlyCost: 200}); err != nil {
		t.Fatalf("Append: %v", err)
	}

	got, err := c.LoadWindow(10)
	if err != nil {
		t.Fatalf("LoadWindow: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("LoadWindow len = %d, want 2", len(got))
	}
	if got[0].Timestamp != 1 || got[1].Timestamp != 2 {
		t.Errorf("timestamps not ascending: %v", []int64{got[0].Timestamp, got[1].Timestamp})
	}
	if got[0].TotalMonthlyCost != 100 {
		t.Errorf("first entry cost = %v, want 100", got[0].TotalMonthlyCost)
	}
	if got[0].WasteCount != 1 {
		t.Errorf("first entry WasteCount = %d, want 1", got[0].WasteCount)
	}
}

func TestLoadWindowReturnsLastN(t *testing.T) {
	dir := t.TempDir()
	c := NewClient(NewLocalBackend(filepath.Join(dir, "ledger.jsonl")))
	for i := 0; i < 5; i++ {
		if err := c.Append(Snapshot{Timestamp: int64(i), TotalMonthlyCost: float64(i)}); err != nil {
			t.Fatalf("Append: %v", err)
		}
	}

	got, err := c.LoadWindow(2)
	if err != nil {
		t.Fatalf("LoadWindow: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("LoadWindow(2) len = %d, want 2", len(got))
	}
	if got[0].Timestamp != 3 || got[1].Timestamp != 4 {
		t.Errorf("LoadWindow(2) = %v, want last two (3,4)", []int64{got[0].Timestamp, got[1].Timestamp})
	}
}

func TestLoadMissingFileReturnsEmpty(t *testing.T) {
	c := NewClient(NewLocalBackend(filepath.Join(t.TempDir(), "nope.jsonl")))
	got, err := c.LoadWindow(10)
	if err != nil {
		t.Fatalf("LoadWindow: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("LoadWindow on missing file len = %d, want 0", len(got))
	}
}

func TestLoadSkipsMalformedLines(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "ledger.jsonl")
	data := "not json\n{ \"timestamp\": 7, \"monthly_cost\": 42 }\n"
	if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	c := NewClient(NewLocalBackend(p))
	got, err := c.LoadWindow(10)
	if err != nil {
		t.Fatalf("LoadWindow: %v", err)
	}
	if len(got) != 1 {
		t.Errorf("LoadWindow len = %d, want 1 (corrupt line skipped)", len(got))
	}
	if got[0].TotalMonthlyCost != 42 {
		t.Errorf("parsed cost = %v, want 42", got[0].TotalMonthlyCost)
	}
}

func TestGetLedgerPathLocation(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("UserHomeDir: %v", err)
	}
	want := filepath.Join(home, ".cloudslash", "ledger.jsonl")
	if got, err := GetLedgerPath(); err != nil || got != want {
		t.Errorf("GetLedgerPath() = %q, %v; want %q", got, err, want)
	}
}
