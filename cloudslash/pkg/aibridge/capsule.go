// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package aibridge

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/policy"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

const (
	// DefaultMaxChars is the default capsule size budget for browser chat prompts.
	DefaultMaxChars = 6000
	// MinMaxChars prevents producing unusable empty capsules when callers pass tiny limits.
	MinMaxChars = 800
)

// CapsuleOptions controls deterministic capsule generation from a local graph.
type CapsuleOptions struct {
	Question     string
	CapsuleID    string
	MaxChars     int
	NoRedact     bool
	PriorMapping *Mapping
	PolicyFiles  []string
	PolicyRules  []string
}

// CapsuleSummary captures aggregate metrics matching cloudslash_graph_summary.
type CapsuleSummary struct {
	NodeCount             int            `json:"node_count"`
	EdgeCount             int            `json:"edge_count"`
	WasteCount            int            `json:"waste_count"`
	SecurityFindingCount  int            `json:"security_finding_count"`
	PolicyBlockedCount    int            `json:"policy_blocked_count"`
	MonthlySpendUSD       float64        `json:"monthly_spend_usd"`
	RecoverableMonthlyUSD float64        `json:"recoverable_monthly_usd"`
	Providers             map[string]int `json:"providers"`
	Services              map[string]int `json:"services,omitempty"`
}

// CapsuleFinding is one compact, redacted resource/finding entry in a capsule.
type CapsuleFinding struct {
	Resource        string            `json:"resource"`
	Provider        string            `json:"provider"`
	Region          string            `json:"region"`
	Service         string            `json:"service,omitempty"`
	Kind            string            `json:"kind"`
	MonthlyCostUSD  float64           `json:"monthly_cost_usd"`
	IsWaste         bool              `json:"is_waste"`
	SecurityFinding bool              `json:"security_finding,omitempty"`
	PolicyBlocked   bool              `json:"policy_blocked,omitempty"`
	RiskScore       int               `json:"risk_score,omitempty"`
	Reason          string            `json:"reason,omitempty"`
	SuggestedAction string            `json:"suggested_action,omitempty"`
	InboundDeps     int               `json:"inbound_deps,omitempty"`
	OutboundDeps    int               `json:"outbound_deps,omitempty"`
	Tags            map[string]string `json:"tags,omitempty"`
}

// Capsule is the structured, size-budgeted context sent to any external AI chat.
type Capsule struct {
	Version        int              `json:"version"`
	CapsuleID      string           `json:"capsule_id"`
	Redacted       bool             `json:"redacted"`
	Question       string           `json:"question"`
	Summary        CapsuleSummary   `json:"summary"`
	Findings       []CapsuleFinding `json:"findings"`
	TotalFindings  int              `json:"total_findings"`
	Truncated      bool             `json:"truncated,omitempty"`
	ActivePolicies []string         `json:"active_policies,omitempty"`
}

// BuildCapsule compiles a compact, deterministic, size-budgeted Capsule from g.
// It performs zero LLM or network calls.
func BuildCapsule(g *graph.Graph, opts CapsuleOptions) (*Capsule, *Redactor, error) {
	if g == nil {
		return nil, nil, fmt.Errorf("graph is nil")
	}
	capsuleID := strings.TrimSpace(opts.CapsuleID)
	if capsuleID == "" {
		capsuleID = NewCapsuleID()
	}
	if err := ValidateCapsuleID(capsuleID); err != nil {
		return nil, nil, err
	}
	maxChars := opts.MaxChars
	if maxChars <= 0 {
		maxChars = DefaultMaxChars
	}
	if maxChars < MinMaxChars {
		maxChars = MinMaxChars
	}

	redact := !opts.NoRedact
	var red *Redactor
	if opts.PriorMapping != nil {
		red = NewRedactorFromMapping(opts.PriorMapping, capsuleID, redact)
	} else {
		red = NewRedactor(capsuleID, redact)
	}
	red.mapping.Question = opts.Question

	summary := CapsuleSummary{
		Providers: map[string]int{},
		Services:  map[string]int{},
	}

	type rawNode struct {
		crn      string
		provider string
		region   string
		service  string
		kind     string
		account  string
		cost     float64
		isWaste  bool
		secFlag  bool
		blocked  bool
		risk     int
		reason   string
		suggest  string
		inbound  int
		outbound int
		tags     map[string]string
	}
	var allNodes []rawNode

	g.Mu.RLock()
	for n := range g.GetNodes() {
		ec := policy.EvalContextFromNode(n)
		summary.NodeCount++
		summary.MonthlySpendUSD += n.Cost
		prov := ec.Provider
		if prov == "" {
			prov = "unknown"
		}
		summary.Providers[prov]++
		if svc := n.CRN.Service; svc != "" {
			summary.Services[svc]++
		}
		isWaste := n.IsWaste && !n.Ignored
		if isWaste {
			summary.WasteCount++
			summary.RecoverableMonthlyUSD += n.Cost
		}
		secFlag, _ := n.Properties["security_finding"].(bool)
		if secFlag && !n.Ignored {
			summary.SecurityFindingCount++
		}
		blocked, _ := n.Properties["policy_blocked"].(bool)
		if dc, _ := n.Properties["data_classification"].(string); strings.EqualFold(dc, "PII") {
			blocked = true
		}
		if blocked {
			summary.PolicyBlockedCount++
		}
		outbound := len(g.GetEdges(n.GraphID))
		inbound := len(g.GetReverseEdges(n.GraphID))
		summary.EdgeCount += outbound

		suggest, _ := n.Properties["suggested_action"].(string)
		allNodes = append(allNodes, rawNode{
			crn:      ec.ID,
			provider: prov,
			region:   ec.Region,
			service:  n.CRN.Service,
			kind:     ec.Kind,
			account:  n.CRN.Account,
			cost:     n.Cost,
			isWaste:  isWaste,
			secFlag:  secFlag && !n.Ignored,
			blocked:  blocked,
			risk:     n.RiskScore,
			reason:   n.WasteReason,
			suggest:  suggest,
			inbound:  inbound,
			outbound: outbound,
			tags:     ec.Tags,
		})
	}
	g.Mu.RUnlock()

	// Sort deterministically: waste/security findings first, then cost desc, then CRN asc.
	sort.Slice(allNodes, func(i, j int) bool {
		if allNodes[i].isWaste != allNodes[j].isWaste {
			return allNodes[i].isWaste
		}
		if allNodes[i].secFlag != allNodes[j].secFlag {
			return allNodes[i].secFlag
		}
		if allNodes[i].cost != allNodes[j].cost {
			return allNodes[i].cost > allNodes[j].cost
		}
		return allNodes[i].crn < allNodes[j].crn
	})

	findings := make([]CapsuleFinding, 0, len(allNodes))
	for _, rn := range allNodes {
		// Always register account IDs before redacting any free-text strings.
		if rn.account != "" {
			red.AliasAccount(rn.account)
		}
		resourceRef := red.AliasResource(rn.crn)
		if opts.NoRedact {
			resourceRef = rn.crn
		}
		findings = append(findings, CapsuleFinding{
			Resource:        resourceRef,
			Provider:        rn.provider,
			Region:          rn.region,
			Service:         rn.service,
			Kind:            rn.kind,
			MonthlyCostUSD:  rn.cost,
			IsWaste:         rn.isWaste,
			SecurityFinding: rn.secFlag,
			PolicyBlocked:   rn.blocked,
			RiskScore:       rn.risk,
			Reason:          red.RedactText(rn.reason),
			SuggestedAction: red.RedactText(rn.suggest),
			InboundDeps:     rn.inbound,
			OutboundDeps:    rn.outbound,
			Tags:            red.RedactTags(rn.tags),
		})
	}

	var policies []string
	for _, p := range opts.PolicyRules {
		policies = append(policies, red.RedactText(p))
	}
	if len(policies) == 0 {
		for _, pf := range opts.PolicyFiles {
			policies = append(policies, pf)
		}
	}
	sort.Strings(policies)

	question := red.RedactText(strings.TrimSpace(opts.Question))
	capsule := &Capsule{
		Version:        1,
		CapsuleID:      capsuleID,
		Redacted:       redact,
		Question:       question,
		Summary:        summary,
		Findings:       findings,
		TotalFindings:  len(findings),
		ActivePolicies: policies,
	}

	// Enforce size budget on the rendered prompt string deterministically.
	if len(FormatCapsulePrompt(capsule)) > maxChars {
		capsule.Truncated = true
		// First trim policies if they blow the budget.
		for len(capsule.ActivePolicies) > 5 && len(FormatCapsulePrompt(capsule)) > maxChars {
			capsule.ActivePolicies = capsule.ActivePolicies[:len(capsule.ActivePolicies)-1]
		}
		// Binary search maximum number of findings that fits within maxChars.
		lo, hi := 0, len(findings)
		best := 0
		for lo <= hi {
			mid := (lo + hi) / 2
			capsule.Findings = findings[:mid]
			if len(FormatCapsulePrompt(capsule)) <= maxChars {
				best = mid
				lo = mid + 1
			} else {
				hi = mid - 1
			}
		}
		capsule.Findings = findings[:best]
		// If even 0 findings exceeds maxChars, strip tags and truncate question minimally.
		if best == 0 && len(FormatCapsulePrompt(capsule)) > maxChars {
			capsule.ActivePolicies = nil
		}
	}

	return capsule, red, nil
}

// FormatCapsulePrompt renders the exact byte-compatible prompt format documented
// in docs/ai-bridge-format.md.
func FormatCapsulePrompt(c *Capsule) string {
	ctxJSON, _ := json.MarshalIndent(c, "", "  ")
	var b strings.Builder
	b.WriteString("You are advising on a local CloudSlash infrastructure snapshot.\n")
	b.WriteString("Privacy note: identifiers in this capsule are pseudonymized unless unredacted by the user.\n\n")
	fmt.Fprintf(&b, "Capsule ID: %s\n", c.CapsuleID)
	fmt.Fprintf(&b, "Question: %s\n\n", c.Question)
	b.WriteString("Context JSON:\n")
	b.WriteString("```json\n")
	b.Write(ctxJSON)
	b.WriteString("\n```\n\n")
	b.WriteString("Reply with a brief explanation followed by EXACTLY ONE fenced ```cloudslash JSON block matching this schema:\n")
	b.WriteString("{\n")
	fmt.Fprintf(&b, "  \"capsule_id\": %q,\n", c.CapsuleID)
	b.WriteString("  \"type\": \"query\" | \"explain\" | \"propose_plan\",\n")
	b.WriteString("  \"explanation\": \"short summary (for explain)\",\n")
	b.WriteString("  \"query\": { \"provider\": \"\", \"region\": \"\", \"text\": \"\", \"waste_only\": true, \"min_cost\": 0, \"limit\": 25 },\n")
	b.WriteString("  \"plan\": {\n")
	b.WriteString("    \"items\": [\n")
	b.WriteString("      { \"resource\": \"res-1\", \"action\": \"quarantine\" | \"delete\" | \"resize\" | \"tag\", \"reason\": \"...\", \"est_monthly_savings\": 0 }\n")
	b.WriteString("    ]\n")
	b.WriteString("  }\n")
	b.WriteString("}\n")
	b.WriteString("Rules: include only fields relevant to \"type\", use exact resource aliases from Context JSON, and never invent resource IDs.")
	return b.String()
}
