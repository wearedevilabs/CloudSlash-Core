// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package trend persists a rolling cost/savings ledger (one JSONL record per
// scan) and exposes it to the `cloudslash trend` and `cloudslash report`
// commands for historical analysis.
package trend

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// Entry is a single cost-trend sample recorded after a scan.
type Entry struct {
	Timestamp  time.Time `json:"timestamp"`
	WasteCount int       `json:"waste_count"`
	Savings    float64   `json:"savings"`
}

// Load reads the trend ledger (trend.jsonl) under dataDir and returns entries
// from the last `days` days in ascending (chronological) order. A missing or
// malformed ledger degrades gracefully: absent files yield an empty slice, and
// individual corrupt lines are skipped rather than aborting the whole read.
func Load(dataDir string, days int) ([]Entry, error) {
	f, err := os.Open(filepath.Join(dataDir, "trend.jsonl"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	cutoff := time.Now().AddDate(0, 0, -days)
	var entries []Entry

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 64*1024)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var e Entry
		if err := json.Unmarshal(line, &e); err != nil {
			continue
		}
		if e.Timestamp.Before(cutoff) {
			continue
		}
		entries = append(entries, e)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return entries, nil
}
