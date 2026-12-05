// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package remediation

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/google/uuid"
)

// Action is a single cloud mutation in a remediation plan. This is the wire
// shape shared with the SaaS: managers author plans server-side, the CLI/TUI/MCP
// fetch or generate them locally, and all flow through the same Core executor.
type Action struct {
	CRN               string  `json:"crn"`
	ResourceType      string  `json:"resource_type"`
	Action            string  `json:"action"` // e.g. "stop", "delete", "shrink", "release", "set-retention"
	EstCostSavingsUSD float64 `json:"est_cost_savings_usd"`
	Reason            string  `json:"reason"`
}

// Plan is a remediation plan. Signature is populated by Horizon Ed25519 signing;
// local plans leave it empty.
type Plan struct {
	PlanID    string   `json:"plan_id"`
	CreatedAt string   `json:"created_at"`
	CreatedBy string   `json:"created_by"`
	Actions   []Action `json:"actions"`
	Signature string   `json:"signature"`
}

// Candidate is a provider-agnostic node projection used by thin frontends (TUI,
// HTTP APIs, snapshot viewers) to compile plans using Core's authoritative rules
// without duplicating safety checks or action-verb resolution.
type Candidate struct {
	CRN          string
	ResourceType string
	Cost         float64
	IsWaste      bool
	Reason       string
	Props        map[string]any
}

// IsBlocked reports whether Core safety/policy guardrails prohibit autonomous
// mutation of this resource (PII classification or policy BLOCK verdict).
func IsBlocked(props map[string]any) bool {
	if props == nil {
		return false
	}
	if b, _ := props["policy_blocked"].(bool); b {
		return true
	}
	if pv, _ := props["policy_verdict"].(string); strings.EqualFold(strings.TrimSpace(pv), "BLOCK") {
		return true
	}
	if dc, _ := props["data_classification"].(string); strings.EqualFold(strings.TrimSpace(dc), "PII") {
		return true
	}
	return false
}

// ResolveActionVerb is Core's single provider-agnostic authority for mapping a
// resource + its plugin-emitted properties to an executable remediation verb.
// Returns "" when the resource is blocked or flagged as a read-only "review"
// advisory (must never be auto-mutated).
func ResolveActionVerb(resourceType string, props map[string]any) string {
	if IsBlocked(props) {
		return ""
	}
	if props != nil {
		if sa, ok := props["suggested_action"].(string); ok {
			sa = strings.ToLower(strings.TrimSpace(sa))
			switch sa {
			case "review", "investigate", "rotate", "audit", "ignore":
				return ""
			case "delete", "stop", "release", "shrink", "set-retention", "terminate", "migrate-gp3", "quarantine":
				return sa
			}
		}
	}
	typ := strings.ToLower(resourceType)
	if idx := strings.LastIndex(typ, "/"); idx >= 0 {
		typ = typ[idx+1:]
	}
	return defaultAction("", typ)
}

// ActionForCandidate evaluates one candidate through Core's safety & action
// rules. Returns (action, true) if remediable, or (zero, false) if blocked or
// read-only.
func ActionForCandidate(c Candidate) (Action, bool) {
	if c.CRN == "" || IsBlocked(c.Props) {
		return Action{}, false
	}
	verb := ResolveActionVerb(c.ResourceType, c.Props)
	if verb == "" {
		return Action{}, false
	}
	savings := c.Cost
	if c.Props != nil {
		if ps, ok := c.Props["projected_savings_usd"].(float64); ok && ps > savings {
			savings = ps
		}
	}
	reason := strings.TrimSpace(c.Reason)
	if reason == "" && c.Props != nil {
		if r, _ := c.Props["Reason"].(string); r != "" {
			reason = r
		} else if r, _ := c.Props["reason"].(string); r != "" {
			reason = r
		} else if r, _ := c.Props["waste_reason"].(string); r != "" {
			reason = r
		}
	}
	return Action{
		CRN:               c.CRN,
		ResourceType:      c.ResourceType,
		Action:            verb,
		EstCostSavingsUSD: savings,
		Reason:            reason,
	}, true
}

// BuildPlanFromCandidates compiles a sorted remediation plan from explicit
// candidates using Core's safety & verb rules (skipping non-waste, blocked,
// and read-only advisory items).
func BuildPlanFromCandidates(candidates []Candidate, createdBy string) *Plan {
	var actions []Action
	for _, c := range candidates {
		if !c.IsWaste {
			continue
		}
		if act, ok := ActionForCandidate(c); ok {
			actions = append(actions, act)
		}
	}
	sort.Slice(actions, func(i, j int) bool {
		if actions[i].EstCostSavingsUSD != actions[j].EstCostSavingsUSD {
			return actions[i].EstCostSavingsUSD > actions[j].EstCostSavingsUSD
		}
		return actions[i].CRN < actions[j].CRN
	})
	return &Plan{
		PlanID:    "local-" + uuid.NewString(),
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
		CreatedBy: createdBy,
		Actions:   actions,
	}
}

// BuildPlan derives a remediation plan from the waste nodes in a graph, ordered
// by descending projected monthly savings. It is 100% provider-agnostic and is
// the single source of truth for CLI (`cs plan`), MCP (`cloudslash_compile_plan`),
// and TUI (`cs tui`).
func BuildPlan(g *graph.Graph, createdBy string) *Plan {
	var candidates []Candidate

	g.Mu.RLock()
	for n := range g.GetNodes() {
		if !n.IsWaste {
			continue
		}
		reason := n.WasteReason
		if reason == "" && n.Properties != nil {
			reason, _ = n.Properties["Reason"].(string)
		}
		candidates = append(candidates, Candidate{
			CRN:          n.IDStr(),
			ResourceType: n.CRN.Service + "/" + n.CRN.Type,
			Cost:         n.Cost,
			IsWaste:      n.IsWaste,
			Reason:       reason,
			Props:        n.Properties,
		})
	}
	g.Mu.RUnlock()

	return BuildPlanFromCandidates(candidates, createdBy)
}

// defaultAction maps a generic resource type to a conservative remediation
// verb. Resources with a running/stopped state are stopped first (reversible);
// everything else is deleted.
func defaultAction(service, typ string) string {
	switch typ {
	case "instance", "db-instance", "cluster", "service":
		return "stop"
	default:
		return "delete"
	}
}

// VerifySignature checks that plan.Signature is a valid Ed25519 signature over
// the canonical JSON representation of plan.Actions.
func (p *Plan) VerifySignature(pubKey ed25519.PublicKey) error {
	if p.Signature == "" {
		return errors.New("plan signature is empty")
	}
	sigBytes, err := hex.DecodeString(p.Signature)
	if err != nil {
		return fmt.Errorf("malformed signature hex: %w", err)
	}
	actionsBytes, err := json.Marshal(p.Actions)
	if err != nil {
		return fmt.Errorf("marshaling actions for verification: %w", err)
	}
	if !ed25519.Verify(pubKey, actionsBytes, sigBytes) {
		return errors.New("cryptographic signature verification failed: plan may have been tampered with")
	}
	return nil
}
