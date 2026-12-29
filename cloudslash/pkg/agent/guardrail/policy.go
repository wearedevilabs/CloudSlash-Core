// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package guardrail

import (
	"fmt"
	"strings"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/verify"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

type Decision string

const (
	AutoExecute      Decision = "AUTO_EXECUTE"
	RequiresApproval Decision = "REQUIRES_APPROVAL"
	Blocked          Decision = "BLOCKED"
)

// ActionIntention represents a proposed infrastructure change to evaluate for safety.
type ActionIntention struct {
	TargetCRN        crn.CRN
	Action           string // "DELETE", "MODIFY", "REVERT"
	BlastRadiusScore int    // 0-100 indicating impact severity
}

type PolicyEvaluator struct {
	g *graph.Graph
}

func NewPolicyEvaluator(g *graph.Graph) *PolicyEvaluator {
	return &PolicyEvaluator{g: g}
}

// SimulatedGraph is a wrapper around the Verify GraphAdapter that hides a deleted node
// to allow Before vs. After reachability checks without mutating the real graph.
type SimulatedGraph struct {
	base        verify.NetworkGraph
	deletedNode string
}

func (s *SimulatedGraph) GetNode(id string) *verify.NetworkNode {
	if id == s.deletedNode {
		return nil
	}
	return s.base.GetNode(id)
}

func (s *SimulatedGraph) GetNeighbors(id string) []string {
	if id == s.deletedNode {
		return nil
	}
	neighbors := s.base.GetNeighbors(id)
	var filtered []string
	for _, n := range neighbors {
		if n != s.deletedNode {
			filtered = append(filtered, n)
		}
	}
	return filtered
}

func (s *SimulatedGraph) GetConstraints(fromID, toID string) []verify.Constraint {
	if fromID == s.deletedNode || toID == s.deletedNode {
		return []verify.Constraint{}
	}
	return s.base.GetConstraints(fromID, toID)
}

// Evaluate applies safety guardrails to an AI proposed intention.
// It enforces Network-Aware Safety via VerifyReachability logic.
func (p *PolicyEvaluator) Evaluate(intent ActionIntention) Decision {
	// Baseline Heuristic for Enterprise:
	// 1. If blast radius is > 50, it strictly requires human approval
	if intent.BlastRadiusScore >= 50 {
		return RequiresApproval
	}

	targetID := intent.TargetCRN.String()

	// 2. Network-Aware Safety (Before vs After)
	// Find all production nodes and all internet gateways to check reachability.
	var prodNodes []string
	var internetGateways []string

	var foundTargetInProd bool
	p.g.Mu.RLock()
	for n := range p.g.GetNodes() {
		if isProd, ok := n.Properties["is_production"].(bool); ok && isProd {
			// Even a low blast radius operation on a production resource directly requires approval
			if n.CRN.String() == targetID {
				foundTargetInProd = true
			}
			prodNodes = append(prodNodes, n.CRN.String())
		}
		if strings.Contains(strings.ToLower(n.CRN.Type), "gateway") {
			internetGateways = append(internetGateways, n.CRN.String())
		}
	}
	p.g.Mu.RUnlock()

	if foundTargetInProd {
		return RequiresApproval
	}

	// 3. If this is a deletion, do a Before vs After Reachability Check
	if intent.Action == "DELETE" {
		adapter := &verify.GraphAdapter{G: p.g}
		simAdapter := &SimulatedGraph{base: adapter, deletedNode: targetID}

		for _, pNode := range prodNodes {
			for _, igw := range internetGateways {
				// Check reachability from production node to internet gateway
				beforeProof, err := verify.VerifyReachability(adapter, pNode, igw, 443)
				if err == nil {
					if beforeProof.Reachable {
						afterProof, err := verify.VerifyReachability(simAdapter, pNode, igw, 443)
						if err != nil || !afterProof.Reachable {
							return RequiresApproval
						}
					}
				}
			}
		}
	}

	return AutoExecute
}

// Violation represents a single guardrail violation
type Violation struct {
	Type        string // "blast_radius", "production", "reachability"
	Message     string // Human-readable description
	ResourceCRN string
}

// EvaluateWithViolations evaluates the policy and returns a list of violations
// It modifies the behavior to return detailed violations instead of just decisions
func (p *PolicyEvaluator) EvaluateWithViolations(intent ActionIntention) (Decision, []Violation) {
	var violations []Violation

	// Baseline Heuristic for Enterprise:
	// 1. If blast radius is > 50, it strictly requires human approval
	if intent.BlastRadiusScore >= 50 {
		violations = append(violations, Violation{
			Type:        "blast_radius",
			Message:     fmt.Sprintf("High blast radius (%d) requires approval", intent.BlastRadiusScore),
			ResourceCRN: intent.TargetCRN.String(),
		})
		return RequiresApproval, violations
	}

	targetID := intent.TargetCRN.String()

	// 2. Network-Aware Safety (Before vs After)
	// Find all production nodes and all internet gateways to check reachability.
	var prodNodes []string
	var internetGateways []string

	var foundTargetInProd bool
	p.g.Mu.RLock()
	for n := range p.g.GetNodes() {
		if isProd, ok := n.Properties["is_production"].(bool); ok && isProd {
			// Even a low blast radius operation on a production resource directly requires approval
			if n.CRN.String() == targetID {
				foundTargetInProd = true
			}
			prodNodes = append(prodNodes, n.CRN.String())
		}
		if strings.Contains(strings.ToLower(n.CRN.Type), "gateway") {
			internetGateways = append(internetGateways, n.CRN.String())
		}
	}
	p.g.Mu.RUnlock()

	if foundTargetInProd {
		violations = append(violations, Violation{
			Type:        "production",
			Message:     "Target is a production resource",
			ResourceCRN: targetID,
		})
		return RequiresApproval, violations
	}

	// 3. If this is a deletion, do a Before vs After Reachability Check
	if intent.Action == "DELETE" {
		adapter := &verify.GraphAdapter{G: p.g}
		simAdapter := &SimulatedGraph{base: adapter, deletedNode: targetID}

		for _, pNode := range prodNodes {
			for _, igw := range internetGateways {
				// Before Reachability (Baseline)
				beforeProof, err := verify.VerifyReachability(adapter, pNode, igw, 443)
				if err != nil {
					continue
				}

				// If it was reachable before, check if it's reachable after
				if beforeProof.Reachable {
					afterProof, err := verify.VerifyReachability(simAdapter, pNode, igw, 443)
					if err != nil || !afterProof.Reachable {
						return RequiresApproval, []Violation{{Type: "reachability", Message: fmt.Sprintf("Deleting this resource would break reachability from %s to %s", pNode, igw), ResourceCRN: targetID}}
					}
				}
			}
		}
	}

	return AutoExecute, violations
}

// GetPlanViolations evaluates all nodes in a remediation plan and returns violations
// Used by CLI to show warnings for batch operations
func (p *PolicyEvaluator) GetPlanViolations(nodes []*graph.Node) map[string][]Violation {
	violationsByCRN := make(map[string][]Violation)

	for _, node := range nodes {
		// Skip if this is not a remediation node
		if node == nil || node.Properties == nil {
			continue
		}

		intent := nodeToActionIntention(*node)
		if intent.Action == "DISABLE" || intent.Action == "REVERT" {
			continue // Non-destructive actions don't need approval
		}

		dec, ver := p.EvaluateWithViolations(*intent)
		if dec != AutoExecute {
			crnStr := node.CRN.String()
			violationsByCRN[crnStr] = ver
		}
	}

	return violationsByCRN
}

// nodeToActionIntention converts a graph.Node to an ActionIntention
func nodeToActionIntention(node graph.Node) *ActionIntention {
	return &ActionIntention{
		TargetCRN:        node.CRN,
		Action:           "DELETE", // Default, overridden in caller
		BlastRadiusScore: 0,
	}
}
