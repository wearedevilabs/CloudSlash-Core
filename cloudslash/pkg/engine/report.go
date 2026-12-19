// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Shift-left scan reporting: aggregates graph state into findings and renders
// them as table, JSON, SARIF, GitHub PR markdown, or GitHub Actions
// annotations. The scan command uses these to gate CI builds.
package engine

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// FindingSeverity classifies the importance of a single finding.
type FindingSeverity string

const (
	SeverityCritical FindingSeverity = "critical"
	SeverityWarning  FindingSeverity = "warning"
	SeverityInfo     FindingSeverity = "info"
)

// Finding is a single flagged resource in a scan report.
type Finding struct {
	CRN             string          `json:"crn"`
	ResourceType    string          `json:"resource_type"`
	Region          string          `json:"region"`
	Category        string          `json:"category,omitempty"`
	Severity        FindingSeverity `json:"severity"`
	Message         string          `json:"message"`
	SuggestedAction string          `json:"suggested_action,omitempty"`
	Cost            float64         `json:"cost"`
}

// Summary is the aggregate rollup of a scan report.
type Summary struct {
	NodeCount     int  `json:"node_count"`
	WasteCount    int  `json:"waste_count"`
	FindingCount  int  `json:"finding_count"`
	CriticalCount int  `json:"critical_count"`
	WarningCount  int  `json:"warning_count"`
	PassedGate    bool `json:"passed_gate"`
}

// Report is the structured output of a scan.
type Report struct {
	Summary  Summary   `json:"summary"`
	Findings []Finding `json:"findings"`
}

// BuildReport aggregates the graph into findings and a quality-gate verdict.
// failOn is one of "none", "warning", or "critical".
func BuildReport(g *graph.Graph, region, failOn string) *Report {
	report := &Report{}
	for n := range g.GetNodes() {
		report.Summary.NodeCount++
		if n.Ignored {
			continue
		}
		hasPluginFinding, _ := n.Properties["has_finding"].(bool)
		hasSecurityFinding, _ := n.Properties["security_finding"].(bool)
		policyBlocked, _ := n.Properties["policy_blocked"].(bool)
		if !n.IsWaste && !hasPluginFinding && !hasSecurityFinding && !policyBlocked {
			continue
		}
		if n.IsWaste {
			report.Summary.WasteCount++
		}
		category := "waste"
		if policyBlocked {
			category = "policy"
		} else if hasSecurityFinding && !n.IsWaste {
			category = "security"
		}

		msg := n.WasteReason
		if msg == "" {
			if r, ok := n.Properties["reason"].(string); ok && r != "" {
				msg = r
			} else if r, ok := n.Properties["Reason"].(string); ok && r != "" {
				msg = r
			} else if r, ok := n.Properties["risk_reason"].(string); ok && r != "" {
				msg = r
			} else if r, ok := n.Properties["policy_message"].(string); ok && r != "" {
				msg = r
			} else {
				msg = "Identified as idle or flagged resource"
			}
		}
		suggested, _ := n.Properties["suggested_action"].(string)
		f := Finding{
			CRN:             n.IDStr(),
			ResourceType:    n.TypeStr(),
			Region:          regionFor(n, region),
			Category:        category,
			Severity:        findingSeverity(n),
			Message:         msg,
			SuggestedAction: suggested,
			Cost:            n.Cost,
		}
		report.Findings = append(report.Findings, f)
	}

	report.Summary.FindingCount = len(report.Findings)
	for _, f := range report.Findings {
		switch f.Severity {
		case SeverityCritical:
			report.Summary.CriticalCount++
		case SeverityWarning:
			report.Summary.WarningCount++
		}
	}

	switch failOn {
	case "critical":
		report.Summary.PassedGate = report.Summary.CriticalCount == 0
	case "warning":
		report.Summary.PassedGate = report.Summary.CriticalCount == 0 && report.Summary.WarningCount == 0
	default:
		report.Summary.PassedGate = true
	}
	return report
}

func regionFor(n *graph.Node, fallback string) string {
	if n.CRN.Region != "" {
		return n.CRN.Region
	}
	return fallback
}

// findingSeverity is the higher of the severity implied by the node's risk score
// and the severity declared by the policy rules that matched it.
func findingSeverity(n *graph.Node) FindingSeverity {
	sev := severityFor(n.RiskScore)
	if declared, _ := n.Properties["policy_severity"].(string); severityRankOf(FindingSeverity(declared)) > severityRankOf(sev) {
		return FindingSeverity(declared)
	}
	return sev
}

func severityRankOf(s FindingSeverity) int {
	switch s {
	case SeverityCritical:
		return 3
	case SeverityWarning:
		return 2
	case SeverityInfo:
		return 1
	}
	return 0
}

func severityFor(riskScore int) FindingSeverity {
	switch {
	case riskScore >= 80:
		return SeverityCritical
	case riskScore >= 40:
		return SeverityWarning
	default:
		return SeverityInfo
	}
}

// FormatJSON renders the report as indented JSON.
func FormatJSON(r *Report) string {
	b, _ := json.MarshalIndent(r, "", "  ")
	return string(b)
}

// FormatTable renders a human-readable terminal summary.
func FormatTable(r *Report) string {
	var sb strings.Builder
	status := "PASSED"
	if !r.Summary.PassedGate {
		status = "FAILED"
	}
	sb.WriteString(fmt.Sprintf("\n  CLOUDSLASH SCAN — %s\n", status))
	sb.WriteString(fmt.Sprintf("  Nodes: %d | Waste: %d | Findings: %d (%d critical, %d warning)\n\n",
		r.Summary.NodeCount, r.Summary.WasteCount, r.Summary.FindingCount, r.Summary.CriticalCount, r.Summary.WarningCount))
	for _, f := range r.Findings {
		sb.WriteString(fmt.Sprintf("  [%-8s] %-20s %s  %s\n", f.Severity, f.ResourceType, f.CRN, f.Message))
	}
	return sb.String()
}

// FormatGitHubPR renders a markdown table for PR comments.
func FormatGitHubPR(r *Report) string {
	var sb strings.Builder
	sb.WriteString("## CloudSlash Scan Report\n\n")
	sb.WriteString("| Resource | Type | Severity | Cost | Message |\n")
	sb.WriteString("|----------|------|----------|------|---------|\n")
	for _, f := range r.Findings {
		sb.WriteString(fmt.Sprintf("| `%s` | %s | %s | $%.2f | %s |\n", f.CRN, f.ResourceType, f.Severity, f.Cost, f.Message))
	}
	sb.WriteString(fmt.Sprintf("\n**%d findings (%d critical, %d warning)**\n", r.Summary.FindingCount, r.Summary.CriticalCount, r.Summary.WarningCount))
	return sb.String()
}

// FormatGitHubActions renders GitHub Actions workflow annotations.
func FormatGitHubActions(r *Report) string {
	var sb strings.Builder
	for _, f := range r.Findings {
		level := "warning"
		if f.Severity == SeverityCritical {
			level = "error"
		}
		sb.WriteString(fmt.Sprintf("::%s::%s: %s\n", level, f.CRN, f.Message))
	}
	return sb.String()
}

// FormatSARIF renders a minimal SARIF 2.1.0 document for GitHub Advanced Security.
func FormatSARIF(r *Report) string {
	type sarifResult struct {
		RuleID  string `json:"ruleId"`
		Level   string `json:"level"`
		Message struct {
			Text string `json:"text"`
		} `json:"message"`
		Locations []struct{} `json:"locations"`
	}

	results := make([]sarifResult, 0, len(r.Findings))
	for _, f := range r.Findings {
		level := "warning"
		if f.Severity == SeverityCritical {
			level = "error"
		}
		results = append(results, sarifResult{
			RuleID: "cloudslash/waste",
			Level:  level,
			Message: struct {
				Text string `json:"text"`
			}{Text: fmt.Sprintf("%s: %s", f.CRN, f.Message)},
			Locations: []struct{}{},
		})
	}

	doc := map[string]any{
		"$schema": "https://raw.githubusercontent.com/oasis-tcs/sarif-spec/master/Schemata/sarif-schema-2.1.0.json",
		"version": "2.1.0",
		"runs": []any{
			map[string]any{
				"tool": map[string]any{
					"driver": map[string]any{
						"name":  "CloudSlash",
						"rules": []any{map[string]any{"id": "cloudslash/waste", "name": "cloudslash/waste"}},
					},
				},
				"results": results,
			},
		},
	}
	b, _ := json.MarshalIndent(doc, "", "  ")
	return string(b)
}
