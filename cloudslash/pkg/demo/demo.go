// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package demo renders a fictional scenario so anyone can see what CloudSlash
// finds without credentials. It is provider-agnostic: scenarios are plain JSON
// data shipped by the provider's registry pack, and nothing here talks to a
// cloud API.
package demo

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Finding is one wasteful resource with what it costs, what depends on it, and
// how to take it back.
type Finding struct {
	Kind        string   `json:"kind"`
	ID          string   `json:"id"`
	Region      string   `json:"region"`
	Reason      string   `json:"reason"`
	MonthlyCost float64  `json:"monthly_cost"`
	Dependents  []string `json:"blast_radius"`
	Undo        string   `json:"undo"`
	Reversible  bool     `json:"reversible"`
}

// Safe reports whether nothing depends on the resource.
func (f Finding) Safe() bool { return len(f.Dependents) == 0 }

// Scenario is the input data for a demo.
type Scenario struct {
	Name         string    `json:"name"`
	Account      string    `json:"account"`
	ScannedCount int       `json:"resources_scanned"`
	Findings     []Finding `json:"findings"`
}

// Report is the ranked result of a scenario.
type Report struct {
	Account        string    `json:"account"`
	ScannedCount   int       `json:"resources_scanned"`
	Findings       []Finding `json:"findings"`
	SafeMonthly    float64   `json:"safe_monthly_savings"`
	BlockedMonthly float64   `json:"blocked_monthly_savings"`
}

// LoadScenario reads and validates a scenario file.
func LoadScenario(path string) (*Scenario, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s Scenario
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(s.Findings) == 0 || s.ScannedCount < len(s.Findings) {
		return nil, fmt.Errorf("%s: scenario needs findings and resources_scanned >= findings", path)
	}
	for _, f := range s.Findings {
		if f.ID == "" || f.Undo == "" || f.MonthlyCost < 0 {
			return nil, fmt.Errorf("%s: finding %q needs an id, an undo statement and a non-negative cost", path, f.ID)
		}
	}
	return &s, nil
}

// FindScenario locates a scenario by name in the usual places: a demos folder
// next to the working directory's registry checkout, or ~/.cloudslash/demos.
func FindScenario(name string) (string, error) {
	var dirs []string
	if wd, err := os.Getwd(); err == nil {
		for d := wd; ; d = filepath.Dir(d) {
			dirs = append(dirs, filepath.Join(d, "cloudslash-registry", "demos"))
			if filepath.Dir(d) == d {
				break
			}
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".cloudslash", "demos"))
	}
	for _, d := range dirs {
		p := filepath.Join(d, name+".json")
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("demo scenario %q not found; pass --scenario <file> (see cloudslash-registry/demos)", name)
}

// Analyze ranks a scenario's findings by monthly savings and totals them.
func Analyze(s *Scenario) Report {
	f := append([]Finding(nil), s.Findings...)
	sort.SliceStable(f, func(i, j int) bool { return f[i].MonthlyCost > f[j].MonthlyCost })
	r := Report{Account: s.Account, ScannedCount: s.ScannedCount, Findings: f}
	for _, x := range f {
		if x.Safe() {
			r.SafeMonthly += x.MonthlyCost
		} else {
			r.BlockedMonthly += x.MonthlyCost
		}
	}
	return r
}

// Render formats the report as a terminal table suitable for a screenshot.
func Render(r Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n  CloudSlash demo   %s\n", r.Account)
	fmt.Fprintf(&b, "  Synthetic account: no credentials used, nothing was touched.\n\n")
	fmt.Fprintf(&b, "  Scanned %d resources, %d look healthy, %d are wasting money.\n\n", r.ScannedCount, r.ScannedCount-len(r.Findings), len(r.Findings))
	fmt.Fprintf(&b, "  YOU COULD SAVE  $%.0f/mo  ($%.0f/yr)\n\n", r.SafeMonthly, r.SafeMonthly*12)
	fmt.Fprintf(&b, "  %-3s %-17s %-30s %9s  %-8s %s\n", "#", "TYPE", "RESOURCE", "$/MO", "BLAST", "UNDO")
	for i, x := range r.Findings {
		blast := "none"
		if !x.Safe() {
			blast = fmt.Sprintf("%d deps", len(x.Dependents))
		}
		undo := "no"
		if x.Reversible {
			undo = "yes"
		}
		fmt.Fprintf(&b, "  %-3d %-17s %-30s %9.2f  %-8s %s\n", i+1, x.Kind, x.ID, x.MonthlyCost, blast, undo)
	}
	b.WriteString("\n  Blocked until you act:\n")
	for _, x := range r.Findings {
		if !x.Safe() {
			fmt.Fprintf(&b, "    %s %s ($%.2f/mo) is still used by:\n", x.Kind, x.ID, x.MonthlyCost)
			for _, d := range x.Dependents {
				fmt.Fprintf(&b, "      - %s\n", d)
			}
		}
	}
	b.WriteString("\n  The UNDO column says whether a delete can be taken back. Check it before you delete.\n")
	b.WriteString("  Run it on your own account:  cs scan\n\n")
	return b.String()
}
