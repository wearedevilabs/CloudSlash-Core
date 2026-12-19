// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package engine

import (
	"testing"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/policy"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

func TestFindingSeverityHonoursPolicyRuleSeverity(t *testing.T) {
	low := &graph.Node{RiskScore: 5, Properties: map[string]interface{}{"policy_severity": "critical"}}
	if got := findingSeverity(low); got != SeverityCritical {
		t.Fatalf("a critical rule must grade the finding critical, got %s", got)
	}
	// A rule can raise severity but never lowers a high risk score.
	high := &graph.Node{RiskScore: 90, Properties: map[string]interface{}{"policy_severity": "info"}}
	if got := findingSeverity(high); got != SeverityCritical {
		t.Fatalf("risk score 90 must stay critical, got %s", got)
	}
	none := &graph.Node{RiskScore: 5}
	if got := findingSeverity(none); got != SeverityInfo {
		t.Fatalf("no policy means the risk score decides, got %s", got)
	}
	if got := mostSevere([]policy.DynamicRule{{Severity: "warning"}, {Severity: "critical"}, {Severity: "info"}}); got != "critical" {
		t.Fatalf("mostSevere = %q", got)
	}
}
