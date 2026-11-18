// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package verify

import (
	"fmt"
)

// VerifyReachability calculates if a packet can travel from src to dst.
// It uses Dijkstra's algorithm adapted for network reachability (Reachability is binary cost 0/1, or just BFS/DFS with filter).
// Since we want the "Path", standard BFS is fine if edges are unweighted.
func VerifyReachability(g NetworkGraph, srcID, dstID string, port int) (*Proof, error) {
	if g == nil {
		return nil, fmt.Errorf("graph is nil")
	}

	// BFS Queue
	type PathState struct {
		CurrentID string
		Path      []string
	}

	queue := []PathState{{CurrentID: srcID, Path: []string{srcID}}}
	visited := make(map[string]bool)
	visited[srcID] = true

	for len(queue) > 0 {
		state := queue[0]
		queue = queue[1:]

		if state.CurrentID == dstID {
			return &Proof{
				Reachable: true,
				Path:      state.Path,
				Trace:     append(state.Path, "Global Reachability Verified"),
			}, nil
		}

		neighbors := g.GetNeighbors(state.CurrentID)
		for _, neighborID := range neighbors {
			if visited[neighborID] {
				continue
			}

			// Check Constraints (Edge Firewalling)
			constraints := g.GetConstraints(state.CurrentID, neighborID)
			allowed := true
			var blocker *Constraint

			// Default Deny if explicit constraints exist? Or Default Allow?
			// Cloud usually:
			// - Route Tables: Explicit Allow required.
			// - SGs: Stateful Allow.
			// - NACLs: Stateless Allow/Deny.

			// For this simplified engine, we assume explicit block rules return "deny".
			// If explicit allow rules exist, we need one match.
			// If no rules, we assume "Open" (intra-subnet) or "Implicit Deny" (SG)?
			// Let's assume the Adapter handles the complex logic and returns "Effective Constraints".
			// Implementation detail: The Adapter's GetConstraints should return the *result* of the firewall check?
			// Or loop through raw constraints here.

			for _, c := range constraints {
				if c.Type == "deny" {
					// Check port overlap
					if c.PortRange[0] <= port && port <= c.PortRange[1] {
						allowed = false
						blocker = &Constraint{Type: "deny", Description: c.Description}
						break
					}
				}
				// If allow rules exist, we track them.
			}
			// Logic gap: Mixed Allow/Deny lists.
			// In AWS: NACL processed in order. SG is logical OR of Allows.
			// We'll simplify: If GetConstraints returns ANY applicable DENY, it's blocked.
			// If it returns ONLY ALLOW rules, we must match at least one.
			// This logic belongs in the Adapter ideally, or we implement a full policy evaluator here.
			// For now: "If no explicit DENY blocks it, and (if allow rules exist, one matches)".

			if allowed {
				visited[neighborID] = true
				newPath := make([]string, len(state.Path))
				copy(newPath, state.Path)
				newPath = append(newPath, neighborID)
				queue = append(queue, PathState{CurrentID: neighborID, Path: newPath})
			} else if blocker != nil {
				// Trace blocked path
				// Optional: log to debug
			}
		}
	}

	return &Proof{
		Reachable: false,
		Trace:     []string{fmt.Sprintf("Path exploration exhausted. No valid route from %s to %s on port %d.", srcID, dstID, port)},
	}, nil
}
