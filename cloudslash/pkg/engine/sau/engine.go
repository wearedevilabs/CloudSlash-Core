// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package sau

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/agent/guardrail"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/iac"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/pattern"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/policy"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/quarantine"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/reversibility"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/state"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// Engine orchestrates the autonomous cleanup cycles.
type Engine struct {
	Graph      *graph.Graph
	TxManager  *state.TransactionManager
	Quarantine *quarantine.QuarantineManager
	Solver     *reversibility.ReversibilitySolver
	Hasher     *pattern.WLHasher
	Logger     *slog.Logger
	DryRun     bool
	// OnPolicyBlock is called when the CEL DAG Interceptor blocks a node.
	OnPolicyBlock func(crn, ruleID, message, enforcementMode string, triggerCount int64)

	// Guardrail evaluates blast radius before any isolate action.
	// Nil = no guardrail, all actions auto-execute (CI/testing only).
	Guardrail *guardrail.PolicyEvaluator

	// OnSkipped fires when Guardrail blocks an action requiring human approval.
	// Injected by the daemon to emit EventSAUIntervention to the TUI.
	OnSkipped func(crn, reason string)

	// DryRunRepo is the GitHub owner/repo for dry-run PRs (e.g. "DrSkyle/infra").
	// Must be explicitly configured; no fallback repository is used.
	DryRunRepo string
	// DryRunBranch is the base branch for dry-run PRs. Defaults to "main".
	DryRunBranch string
}

// NewEngine initializes SAU.
func NewEngine(g *graph.Graph, tm *state.TransactionManager, qm *quarantine.QuarantineManager, l *slog.Logger, dryRun bool) *Engine {
	// Ensure QM has hasher if not set (dependency injection fix)
	if qm != nil && qm.Hasher == nil {
		qm.Hasher = pattern.NewWLHasher(l)
	}

	return &Engine{
		Graph:      g,
		TxManager:  tm,
		Quarantine: qm,
		Solver:     reversibility.NewSolver(g),
		Hasher:     pattern.NewWLHasher(l),
		Logger:     l,
		DryRun:     dryRun,
	}
}

// RemediationResult tracks the outcome of a run.
type RemediationResult struct {
	Attempted int
	Succeeded int
	Failed    int
	Skipped   int // Due to Reversibility Checks
}

// Run executes the autonomous remediation cycle.
func (e *Engine) Run(ctx context.Context, riskThreshold int) (RemediationResult, error) {
	res := RemediationResult{}

	// 1. Identification: Scan Graph for Waste > RiskThreshold
	// We lock the graph for reading candidates.
	e.Graph.Mu.RLock()
	var candidates []*graph.Node
	for n := range e.Graph.GetNodes() {
		// Only fully-scanned active nodes are eligible for remediation.
		if n.Phase == graph.PhaseActive && n.RiskScore >= riskThreshold {
			candidates = append(candidates, n)
		}
	}
	e.Graph.Mu.RUnlock()

	e.Logger.Info("sau: scan complete", "candidates", len(candidates))

	// 2. Execution Loop
	for _, node := range candidates {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		res.Attempted++

		// 0. Hardening: Re-verify Node State (Concurrency Check)
		// Another process might have deleted or mutated the node while we were unlocked.
		// --- TOCTOU Concurrency Guard ---
		e.Graph.Mu.RLock()
		latestNode := e.Graph.GetNode(node.CRN)
		e.Graph.Mu.RUnlock()

		if latestNode == nil {
			e.Logger.Warn("sau: node vanished during processing", "crn", node.CRN)
			continue
		}
		if latestNode.Phase != graph.PhaseActive {
			e.Logger.Info("sau: node state mutated prior to execution, skipping", "crn", node.CRN, "phase", latestNode.Phase)
			res.Skipped++
			continue
		}

		// A. Reversibility Calculus (Formal Verification)
		proof, err := e.Solver.VerifyCalculus(ctx, node.CRN)
		if err != nil {
			e.Logger.Error("sau: solver error", "crn", node.CRN, "error", err)
			res.Failed++
			continue
		}

		if !proof.Safe {
			e.Logger.Warn("sau: action aborted by safety lock", "crn", node.CRN, "reason", proof.CounterExample)
			res.Skipped++
			continue
		}

		// --- CEL DAG INTERCEPTOR ---
		nodeTags := make(map[string]string)
		if rawTags, ok := node.Properties["tags"].(map[string]string); ok {
			nodeTags = rawTags
		}
		evalCtx := policy.EvaluationContext{
			ID:             node.CRN.String(),
			Kind:           node.CRN.Service + ":" + node.CRN.Type,
			Cost:           node.Cost,
			Tags:           nodeTags,
			Traits:         node.Traits,
			Intent:         "DELETE",
			TargetLocation: node.CRN.Region,
			Resource:       node.Properties,
		}
		matches, err := policy.GetGlobalEngine().Evaluate(ctx, evalCtx)
		if err == nil && len(matches) > 0 {
			var blocked bool
			for _, m := range matches {
				if m.Action == "block" && m.EnforcementMode == "enforcing" {
					e.Logger.Warn("sau: action blocked by policy", "crn", node.CRN, "rule", m.ID, "message", m.Message)
					blocked = true

					// Push a structured JSON event to the TUI Audit Ledger.
					if e.OnPolicyBlock != nil {
						var tc int64
						if m.TriggerCount != nil {
							tc = atomic.LoadInt64(m.TriggerCount)
						}
						e.OnPolicyBlock(node.CRN.String(), m.ID, m.Message, m.EnforcementMode, tc)
					} else {
						// Fallback: log as JSON to structured logger for non-daemon use.
						payload, _ := json.Marshal(map[string]interface{}{
							"event":            "policy_block",
							"crn":              node.CRN.String(),
							"rule_id":          m.ID,
							"message":          m.Message,
							"enforcement_mode": m.EnforcementMode,
						})
						e.Logger.Warn("sau: policy block", "payload", string(payload))
					}
					break
				}
			}
			if blocked {
				res.Failed++
				continue
			}
		}

		// B. Dry-Run GitOps (PR-First Paradigm) or Quarantine
		if e.DryRun {
			e.Logger.Info("sau: [DRY-RUN] generating quarantine review proposal", "crn", node.CRN)

			// Resolve ownership attribution via tiered provenance chain.
			// Missing attribution remains absent rather than inventing an owner.
			author := ""
			if user, ok := node.Properties["Owner"].(string); ok && user != "" {
				author = user
			}

			if e.DryRunRepo == "" {
				e.Logger.Warn("sau: review proposal requires an explicit GitHub repository", "crn", node.CRN)
				res.Failed++
				continue
			}
			// Preserve the actual solver result as evidence. A discovered cloud
			// resource is not a Terraform address; never invent executable HCL.
			evidence, evidenceErr := json.Marshal(proof)
			if evidenceErr != nil {
				e.Logger.Warn("sau: encode review evidence", "crn", node.CRN, "error", evidenceErr)
				res.Failed++
				continue
			}

			prURL, prErr := iac.OpenDryRunPR(iac.PROptions{
				Context:        ctx,
				Repo:           e.DryRunRepo,
				BaseBranch:     e.DryRunBranch,
				ReviewAction:   "quarantine",
				ResourceCRN:    node.CRN.String(),
				GitBlameAuthor: author,
				OracleProof:    string(evidence),
				Logger:         e.Logger,
			})
			if prErr != nil {
				e.Logger.Warn("sau: PR generation failed", "crn", node.CRN, "error", prErr)
				res.Failed++
				continue
			} else {
				e.Logger.Info("sau: PR successfully opened", "url", prURL)
			}

			res.Succeeded++
			continue
		}

		// --- Blast Radius Guardrail ---
		if e.Guardrail != nil {
			intent := guardrail.ActionIntention{
				TargetCRN:        node.CRN,
				Action:           "DELETE",
				BlastRadiusScore: node.RiskScore,
			}
			decision := e.Guardrail.Evaluate(intent)
			if decision == guardrail.RequiresApproval {
				e.Logger.Info("sau: action blocked by Guardrail — requires human approval",
					"crn", node.CRN, "decision", decision)
				res.Skipped++
				if e.OnSkipped != nil {
					e.OnSkipped(node.CRN.String(), "blast radius exceeds auto-execute threshold")
				}
				continue
			}
		}

		e.Logger.Info("sau: engaging protocols", "crn", node.CRN)
		if err := e.Quarantine.Isolate(ctx, node); err != nil {
			e.Logger.Error("sau: quarantine failed", "crn", node.CRN, "error", err)
			res.Failed++
			continue
		}

		// C. State Surgery (Optional Future Step: Purge)
		// For now, we only Quarantine. Purge is a separate lifecycle called on "PhaseQuarantined" nodes older than X days.

		res.Succeeded++
	}

	return res, nil
}

// PurgeResult tracks the outcome of a purge sweep.
type PurgeResult struct {
	Examined int
	Purged   int
	Skipped  int // Still within grace period or calculus says unsafe
	Failed   int
}

// Purge executes the final deletion for nodes that have safely aged out of quarantine.
func (e *Engine) Purge(ctx context.Context, minAge time.Duration, maxBlastRadius int) (PurgeResult, error) {
	res := PurgeResult{}

	e.Graph.Mu.RLock()
	var candidates []*graph.Node
	now := time.Now()
	for n := range e.Graph.GetNodes() {
		if n.Phase != graph.PhaseQuarantined {
			continue
		}
		// Check age gate: only purge nodes quarantined long enough.
		// QuarantineDate is stored in the sau_manifest property by QuarantineManager.Isolate.
		if minAge > 0 {
			manifest, ok := n.Properties["sau_manifest"]
			if !ok {
				continue // No manifest — skip, can't verify quarantine date
			}
			if m, ok := manifest.(quarantine.Manifest); ok {
				if now.Sub(m.QuarantineDate) < minAge {
					res.Skipped++
					continue
				}
			}
		}
		// Blast radius gate: skip high-risk nodes from auto-purge.
		if n.RiskScore >= maxBlastRadius {
			res.Skipped++
			continue
		}
		candidates = append(candidates, n)
	}
	e.Graph.Mu.RUnlock()

	e.Logger.Info("sau purge: sweep complete", "candidates", len(candidates))

	for _, node := range candidates {
		res.Examined++

		// Re-verify safety — graph edges may have changed since quarantine.
		proof, err := e.Solver.VerifyCalculus(ctx, node.CRN)
		if err != nil {
			e.Logger.Error("sau purge: solver error", "crn", node.CRN, "error", err)
			res.Failed++
			continue
		}
		if !proof.Safe {
			e.Logger.Warn("sau purge: skipping — calculus unsafe post-quarantine",
				"crn", node.CRN, "reason", proof.CounterExample)
			res.Skipped++
			continue
		}

		// Delegate permanent deletion to the plugin (same gRPC call as isolate,
		// plugin checks the node is already PhaseQuarantined and performs delete).
		if err := e.Quarantine.Isolate(ctx, node); err != nil {
			e.Logger.Error("sau purge: plugin delete failed", "crn", node.CRN, "error", err)
			res.Failed++
			continue
		}

		// Transition to PhasePurged.
		e.Graph.Mu.Lock()
		e.Graph.Store.UpdateNode(node.GraphID, func(n *graph.Node) {
			n.Phase = graph.PhasePurged
		})
		e.Graph.Mu.Unlock()

		e.Logger.Info("sau purge: resource permanently decommissioned",
			"crn", node.CRN,
			"risk_score", node.RiskScore,
		)
		res.Purged++
	}

	return res, nil
}

// PreserveSubgraph calculates the canonical Merkle root for the given CRN.
func (e *Engine) PreserveSubgraph(ctx context.Context, id crn.CRN) (string, error) {
	e.Logger.Info("sau: preserving subgraph state", "crn", id)

	// Use injected WL Hasher
	hash, err := e.Hasher.ComputeSubgraphHash(e.Graph, id)
	if err != nil {
		return "", fmt.Errorf("failed to compute subgraph hash: %w", err)
	}

	e.Logger.Info("sau: subgraph preserved", "crn", id, "merkle_root", hash)
	return hash, nil
}
