// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package policy

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
)

type packFixtures struct {
	Cases []struct {
		Name  string         `yaml:"name"`
		Rule  string         `yaml:"rule"`
		Hit   bool           `yaml:"hit"`
		Cost  float64        `yaml:"cost"`
		Props map[string]any `yaml:"props"`
	} `yaml:"cases"`
}

// TestRegistryPackFixtures runs each policy pack's own tests.yaml against its
// rules.yaml. The engine knows nothing about any provider; packs bring their data.
func TestRegistryPackFixtures(t *testing.T) {
	dirs, err := filepath.Glob(filepath.Join("..", "..", "..", "..", "cloudslash-registry", "policies", "*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range dirs {
		raw, err := os.ReadFile(filepath.Join(dir, "tests.yaml"))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		var fx packFixtures
		if err := yaml.Unmarshal(raw, &fx); err != nil {
			t.Fatalf("%s/tests.yaml: %v", dir, err)
		}
		rules, err := LoadRulesFromFile(filepath.Join(dir, "rules.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		eng, err := NewCELEngine()
		if err != nil {
			t.Fatal(err)
		}
		if err := eng.Compile(rules); err != nil {
			t.Fatal(err)
		}
		for _, tc := range fx.Cases {
			var provider string
			for _, r := range rules {
				if r.ID == tc.Rule && len(r.Providers) > 0 {
					provider = r.Providers[0]
				}
			}
			matches, err := eng.Evaluate(context.Background(), EvaluationContext{
				ID: "x", Kind: "any", Provider: provider, Region: "r", Cost: tc.Cost, Props: tc.Props,
			})
			if err != nil {
				t.Fatalf("%s/%s: %v", filepath.Base(dir), tc.Name, err)
			}
			got := false
			for _, m := range matches {
				got = got || m.ID == tc.Rule
			}
			if got != tc.Hit {
				t.Errorf("%s/%s: rule %s matched=%v, want %v", filepath.Base(dir), tc.Name, tc.Rule, got, tc.Hit)
			}
		}
	}
}
