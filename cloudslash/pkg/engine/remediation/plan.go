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
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/google/uuid"
)

// Action is a single cloud mutation in a remediation plan. This is the wire
// shape shared with the SaaS: managers author plans server-side, the CLI/TUI
// fetch or generate them locally, and both flow through the same executor.
type Action struct {
	CRN               string  `json:"crn"`
	ResourceType      string  `json:"resource_type"`
	Action            string  `json:"action"` // "stop" | "delete" | "start"
	EstCostSavingsUSD float64 `json:"est_cost_savings_usd"`
	Reason            string  `json:"reason"`
}

// Plan is a remediation plan. Signature is populated by the SaaS HMAC; local
// plans leave it empty.
type Plan struct {
	PlanID    string   `json:"plan_id"`
	CreatedAt string   `json:"created_at"`
	CreatedBy string   `json:"created_by"`
	Actions   []Action `json:"actions"`
	Signature string   `json:"signature"`
}

// BuildPlan derives a remediation plan from the waste nodes in a graph, ordered
// by descending projected monthly savings. It is provider-agnostic: the
// resource type and action verb come from the CRN's generic service/type.
func BuildPlan(g *graph.Graph, createdBy string) *Plan {
	var actions []Action

	g.Mu.RLock()
	for n := range g.GetNodes() {
		if !n.IsWaste {
			continue
		}
		reason, _ := n.Properties["Reason"].(string)
		actions = append(actions, Action{
			CRN:               n.IDStr(),
			ResourceType:      n.CRN.Service + "/" + n.CRN.Type,
			Action:            defaultAction(n.CRN.Service, n.CRN.Type),
			EstCostSavingsUSD: n.Cost,
			Reason:            reason,
		})
	}
	g.Mu.RUnlock()

	sort.Slice(actions, func(i, j int) bool {
		return actions[i].EstCostSavingsUSD > actions[j].EstCostSavingsUSD
	})

	return &Plan{
		PlanID:    "local-" + uuid.NewString(),
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
		CreatedBy: createdBy,
		Actions:   actions,
	}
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
