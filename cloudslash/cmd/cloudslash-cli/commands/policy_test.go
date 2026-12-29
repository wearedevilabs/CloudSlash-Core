// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/DrSkyle/cloudslash/v2/pkg/snap"
)

func resetPolicyTestFlags(t *testing.T) {
	t.Helper()
	policyTestJSON = false
	policyTestSnapshot = ""
	policyTestFixtures = ""
	policyTestFailOnBlock = false
	t.Cleanup(func() {
		policyTestJSON = false
		policyTestSnapshot = ""
		policyTestFixtures = ""
		policyTestFailOnBlock = false
	})
}

func captureStdout(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	orig := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	runErr := fn()
	_ = w.Close()
	os.Stdout = orig
	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)
	_ = r.Close()
	return buf.String(), runErr
}

func TestPolicyTestJSONSnapshotAndFailOnBlock(t *testing.T) {
	resetPolicyTestFlags(t)
	dir := t.TempDir()

	rulesPath := filepath.Join(dir, "rules.yaml")
	rulesYAML := `version: "1"
rules:
  - id: block-high-spend
    description: Block resources over 100 USD
    severity: critical
    enforcement: block
    expression: "cost > 100.0"
  - id: warn-dev
    description: Warn on dev tag
    severity: warning
    enforcement: warn
    expression: "'env' in tags && tags.env == 'dev'"
`
	if err := os.WriteFile(rulesPath, []byte(rulesYAML), 0o644); err != nil {
		t.Fatal(err)
	}

	snapPath := filepath.Join(dir, "snapshot.json")
	snapJSON := `{
  "saved_at": "2026-12-01T00:00:00Z",
  "nodes": [
    {
      "crn": "crn:devi:aws:us-east-1:ec2:instance:111122223333:i-big",
      "cost": 250.0,
      "is_waste": false,
      "properties": { "tags": { "env": "dev" } }
    }
  ]
}`
	if err := os.WriteFile(snapPath, []byte(snapJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	policyTestSnapshot = snapPath
	policyTestJSON = true
	out, err := captureStdout(t, func() error {
		return runPolicyTest(nil, []string{rulesPath})
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var report struct {
		NodeCount  int `json:"node_count"`
		TotalMatch int `json:"total_matches"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("invalid JSON output %q: %v", out, err)
	}
	if report.NodeCount != 1 || report.TotalMatch != 2 {
		t.Fatalf("got nodes=%d matches=%d, want 1 and 2", report.NodeCount, report.TotalMatch)
	}

	policyTestFailOnBlock = true
	_, err = captureStdout(t, func() error {
		return runPolicyTest(nil, []string{rulesPath})
	})
	if err == nil || !strings.Contains(err.Error(), "block-high-spend") {
		t.Fatalf("expected fail-on-block error mentioning block-high-spend, got %v", err)
	}
}

func TestPolicyTestGobSnapshotAndNoBlockFailure(t *testing.T) {
	resetPolicyTestFlags(t)
	dir := t.TempDir()

	g := graph.NewGraph()
	c, err := crn.Parse("crn:devi:aws:us-east-1:ec2:volume:111122223333:vol-1")
	if err != nil {
		t.Fatal(err)
	}
	g.Mu.Lock()
	g.Store.AddNode(&graph.Node{CRN: c, Cost: 20, IsWaste: true, Properties: map[string]interface{}{"State": "available"}})
	g.Mu.Unlock()
	if err := snap.Save(g, dir); err != nil {
		t.Fatal(err)
	}

	rulesPath := filepath.Join(dir, "rules.yaml")
	rulesYAML := `version: "1"
rules:
  - id: warn-unattached
    description: Warn on available volume
    severity: warning
    enforcement: warn
    expression: "'State' in props && string(props.State) == 'available'"
`
	if err := os.WriteFile(rulesPath, []byte(rulesYAML), 0o644); err != nil {
		t.Fatal(err)
	}

	policyTestSnapshot = filepath.Join(dir, snap.SnapFile)
	policyTestFailOnBlock = true
	out, err := captureStdout(t, func() error {
		return runPolicyTest(nil, []string{rulesPath})
	})
	if err != nil {
		t.Fatalf("expected no error when only warn matches: %v", err)
	}
	if !strings.Contains(out, "warn-unattached") {
		t.Fatalf("expected rule id in output: %s", out)
	}
}

func TestPolicyTestFixturesPassAndFail(t *testing.T) {
	resetPolicyTestFlags(t)
	dir := t.TempDir()

	rulesPath := filepath.Join(dir, "rules.yaml")
	rulesYAML := `version: "1"
rules:
  - id: high-cost
    description: High cost
    severity: warning
    enforcement: warn
    expression: "cost > 50.0"
`
	if err := os.WriteFile(rulesPath, []byte(rulesYAML), 0o644); err != nil {
		t.Fatal(err)
	}

	passPath := filepath.Join(dir, "pass.yaml")
	if err := os.WriteFile(passPath, []byte(`cases:
  - name: expensive
    rule: high-cost
    hit: true
    cost: 120.0
  - name: cheap
    rule: high-cost
    hit: false
    cost: 10.0
`), 0o644); err != nil {
		t.Fatal(err)
	}

	policyTestFixtures = passPath
	out, err := captureStdout(t, func() error {
		return runPolicyTest(nil, []string{rulesPath})
	})
	if err != nil {
		t.Fatalf("expected fixtures to pass without needing ~/.cloudslash/graph.snap: %v", err)
	}
	if !strings.Contains(out, "[PASS]") {
		t.Fatalf("expected PASS output, got: %s", out)
	}

	failPath := filepath.Join(dir, "fail.yaml")
	if err := os.WriteFile(failPath, []byte(`cases:
  - name: wrong-expectation
    rule: high-cost
    hit: true
    cost: 5.0
`), 0o644); err != nil {
		t.Fatal(err)
	}

	policyTestFixtures = failPath
	_, err = captureStdout(t, func() error {
		return runPolicyTest(nil, []string{rulesPath})
	})
	if err == nil || !strings.Contains(err.Error(), "1 policy fixture case(s) failed") {
		t.Fatalf("expected fixture failure error, got %v", err)
	}
}
