// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package demo

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const registryDemos = "../../../cloudslash-registry/demos"

func TestEveryRegistryScenarioLoadsAndRanks(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join(registryDemos, "*.json"))
	if len(files) == 0 {
		t.Fatal("no demo scenarios found in the registry")
	}
	for _, f := range files {
		sc, err := LoadScenario(f)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		r := Analyze(sc)
		var safe, blocked float64
		for i, x := range r.Findings {
			if i > 0 && x.MonthlyCost > r.Findings[i-1].MonthlyCost {
				t.Fatalf("%s: not ranked at %s", f, x.ID)
			}
			if x.Safe() {
				safe += x.MonthlyCost
			} else {
				blocked += x.MonthlyCost
			}
		}
		if blocked == 0 {
			t.Errorf("%s: should include a blocked resource with a blast radius", f)
		}
		if math.Abs(safe-r.SafeMonthly) > 0.001 || math.Abs(blocked-r.BlockedMonthly) > 0.001 {
			t.Errorf("%s: totals disagree", f)
		}
		out := Render(r)
		for _, want := range []string{"YOU COULD SAVE", "Blocked until you act", "no credentials used"} {
			if !strings.Contains(out, want) {
				t.Errorf("%s: render missing %q", f, want)
			}
		}
	}
}

func TestLoadScenarioRejectsBadData(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"empty.json":   `{"findings":[]}`,
		"noundo.json":  `{"resources_scanned":5,"findings":[{"id":"x","monthly_cost":1}]}`,
		"toofew.json":  `{"resources_scanned":0,"findings":[{"id":"x","undo":"u"}]}`,
		"badjson.json": `{`,
	} {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte(body), 0o600)
		if _, err := LoadScenario(p); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := FindScenario("does-not-exist-xyz"); err == nil {
		t.Error("missing scenario should error")
	}
}
