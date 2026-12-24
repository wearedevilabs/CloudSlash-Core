// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package aibridge

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// ResponseType enumerates allowed top-level response types in a ```cloudslash block.
const (
	TypeQuery       = "query"
	TypeExplain     = "explain"
	TypeProposePlan = "propose_plan"
)

// Allowed plan item actions.
const (
	ActionQuarantine = "quarantine"
	ActionDelete     = "delete"
	ActionResize     = "resize"
	ActionTag        = "tag"
)

var allowedActions = map[string]bool{
	ActionQuarantine: true,
	ActionDelete:     true,
	ActionResize:     true,
	ActionTag:        true,
}

// Response is the strict parsed representation of a single ```cloudslash JSON block.
type Response struct {
	CapsuleID   string         `json:"capsule_id"`
	Type        string         `json:"type"`
	Explanation string         `json:"explanation,omitempty"`
	Query       *QuerySpec     `json:"query,omitempty"`
	Plan        *ProposedPlan  `json:"plan,omitempty"`
}

// QuerySpec describes a read-only local snapshot query requested by an AI response.
type QuerySpec struct {
	Provider  string  `json:"provider,omitempty"`
	Region    string  `json:"region,omitempty"`
	Text      string  `json:"text,omitempty"`
	WasteOnly bool    `json:"waste_only,omitempty"`
	MinCost   float64 `json:"min_cost,omitempty"`
	Limit     int     `json:"limit,omitempty"`
}

// ProposedPlan wraps proposed remediation items.
type ProposedPlan struct {
	Items []ProposedAction `json:"items"`
}

// ProposedAction represents one AI-proposed remediation item using capsule pseudonyms.
type ProposedAction struct {
	Resource          string  `json:"resource"`
	Action            string  `json:"action"`
	Reason            string  `json:"reason"`
	EstMonthlySavings float64 `json:"est_monthly_savings"`
}

// ResolvedPlanItem is a ProposedAction mapped back to a real CRN via a capsule mapping.
type ResolvedPlanItem struct {
	Alias             string
	CRN               string
	Action            string
	Reason            string
	EstMonthlySavings float64
}

type fencedBlock struct {
	header string
	body   string
}

func extractFencedBlocks(raw, fenceTag string) []fencedBlock {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	prefix := "```" + fenceTag
	var blocks []fencedBlock

	inBlock := false
	header := ""
	var body []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !inBlock {
			if trimmed == prefix || (strings.HasPrefix(trimmed, prefix) && len(trimmed) > len(prefix) && (trimmed[len(prefix)] == ' ' || trimmed[len(prefix)] == '\t')) {
				inBlock = true
				header = strings.TrimSpace(trimmed[len(prefix):])
				body = nil
			}
			continue
		}
		if trimmed == "```" {
			blocks = append(blocks, fencedBlock{
				header: header,
				body:   strings.Join(body, "\n"),
			})
			inBlock = false
			header = ""
			body = nil
			continue
		}
		body = append(body, line)
	}
	return blocks
}

// ExtractCloudSlashBlock finds and returns the payload of EXACTLY ONE fenced
// ```cloudslash block inside arbitrary AI prose.
func ExtractCloudSlashBlock(raw string) (string, error) {
	blocks := extractFencedBlocks(raw, "cloudslash")
	if len(blocks) == 0 {
		return "", errors.New("no ```cloudslash fenced JSON block found in input")
	}
	if len(blocks) > 1 {
		return "", fmt.Errorf("expected exactly 1 ```cloudslash block, found %d", len(blocks))
	}
	return strings.TrimSpace(blocks[0].body), nil
}

// ParseResponse extracts, strictly decodes (rejecting unknown fields), and
// validates a ```cloudslash JSON response block.
func ParseResponse(raw string) (*Response, error) {
	body, err := ExtractCloudSlashBlock(raw)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewBufferString(body))
	dec.DisallowUnknownFields()

	var resp Response
	if err := dec.Decode(&resp); err != nil {
		return nil, fmt.Errorf("invalid ```cloudslash JSON: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, errors.New("unexpected trailing data after JSON object in ```cloudslash block")
	}
	if err := resp.Validate(); err != nil {
		return nil, err
	}
	return &resp, nil
}

// Validate checks required fields and enum constraints on a parsed Response.
func (r *Response) Validate() error {
	if r == nil {
		return errors.New("response is nil")
	}
	if err := ValidateCapsuleID(strings.TrimSpace(r.CapsuleID)); err != nil {
		return fmt.Errorf("missing or invalid capsule_id: %w", err)
	}
	r.CapsuleID = strings.TrimSpace(r.CapsuleID)
	r.Type = strings.ToLower(strings.TrimSpace(r.Type))

	switch r.Type {
	case TypeExplain:
		if strings.TrimSpace(r.Explanation) == "" {
			return errors.New("explain response requires non-empty 'explanation'")
		}
	case TypeQuery:
		if r.Query == nil {
			return errors.New("query response requires 'query' object")
		}
		if r.Query.Limit < 0 || r.Query.Limit > 100 {
			return fmt.Errorf("query.limit must be between 0 and 100 (got %d)", r.Query.Limit)
		}
	case TypeProposePlan:
		if r.Plan == nil || len(r.Plan.Items) == 0 {
			return errors.New("propose_plan response requires non-empty 'plan.items'")
		}
		for i, item := range r.Plan.Items {
			if strings.TrimSpace(item.Resource) == "" {
				return fmt.Errorf("plan.items[%d].resource is required", i)
			}
			act := strings.ToLower(strings.TrimSpace(item.Action))
			if !allowedActions[act] {
				return fmt.Errorf("plan.items[%d].action %q is not allowed (must be one of: quarantine, delete, resize, tag)", i, item.Action)
			}
			if item.EstMonthlySavings < 0 {
				return fmt.Errorf("plan.items[%d].est_monthly_savings must be non-negative", i)
			}
			r.Plan.Items[i].Action = act
			r.Plan.Items[i].Resource = strings.TrimSpace(item.Resource)
		}
	default:
		return fmt.Errorf("unknown response type %q (must be one of: query, explain, propose_plan)", r.Type)
	}
	return nil
}

// ResolvePlanItems de-pseudonymizes a propose_plan Response against m.
// Unknown resource references are dropped and returned as human-readable warnings.
func ResolvePlanItems(resp *Response, m *Mapping) (resolved []ResolvedPlanItem, warnings []string, err error) {
	if resp == nil || resp.Plan == nil {
		return nil, nil, errors.New("response has no plan")
	}
	if m == nil {
		return nil, nil, errors.New("capsule mapping is nil")
	}
	if resp.CapsuleID != m.CapsuleID {
		return nil, nil, fmt.Errorf("capsule_id mismatch: response has %q, mapping is %q", resp.CapsuleID, m.CapsuleID)
	}
	for i, item := range resp.Plan.Items {
		realCRN, ok := m.ResolveResource(item.Resource)
		if !ok {
			warnings = append(warnings, fmt.Sprintf("dropped plan.items[%d]: unknown resource reference %q (not in capsule %s)", i, item.Resource, m.CapsuleID))
			continue
		}
		resolved = append(resolved, ResolvedPlanItem{
			Alias:             item.Resource,
			CRN:               realCRN,
			Action:            item.Action,
			Reason:            item.Reason,
			EstMonthlySavings: item.EstMonthlySavings,
		})
	}
	return resolved, warnings, nil
}
