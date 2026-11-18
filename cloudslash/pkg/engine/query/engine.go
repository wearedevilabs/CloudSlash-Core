// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package query

import (
	"fmt"
	"runtime"
	"sort"
	"sync"

	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/google/cel-go/cel"
)

type Engine struct {
	env   *cel.Env
	graph *graph.Graph
}

func NewEngine(g *graph.Graph) (*Engine, error) {
	// Define the environment options
	env, err := cel.NewEnv(
		// Use Maps to support lowercase field names (crn.provider, edges.incoming)
		cel.Variable("crn", cel.MapType(cel.StringType, cel.StringType)),
		cel.Variable("edges", cel.MapType(cel.StringType, cel.IntType)),
		cel.Variable("cost", cel.DoubleType),
		cel.Variable("tags", cel.MapType(cel.StringType, cel.StringType)),
		cel.Variable("is_waste", cel.BoolType),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create CEL env: %w", err)
	}

	return &Engine{env: env, graph: g}, nil
}

func (e *Engine) Execute(expression string) ([]*graph.Node, error) {
	ast, issues := e.env.Compile(expression)
	if issues != nil && issues.Err() != nil {
		return nil, fmt.Errorf("compilation error: %w", issues.Err())
	}

	prg, err := e.env.Program(ast)
	if err != nil {
		return nil, fmt.Errorf("program creation error: %w", err)
	}

	// Attempt Query Optimization
	// we need to access the underlying UniversalGraph from the Graph.Store
	var nodes []*graph.Node
	if ug, ok := e.graph.Store.(*graph.UniversalGraph); ok {
		planner := NewPlanner(ug)
		parsed, parseErr := cel.AstToParsedExpr(ast)
		if parseErr != nil {
			return nil, fmt.Errorf("cel parse error: %w", parseErr)
		}
		candidates, _ := planner.PlanAndExecute(parsed.GetExpr())
		if candidates != nil {
			nodes = candidates
		} else {
			for n := range e.graph.GetNodes() {
				nodes = append(nodes, n)
			}
		}
	} else {
		for n := range e.graph.GetNodes() {
			nodes = append(nodes, n)
		}
	}

	results := make(chan *graph.Node, len(nodes))

	// Parallel Execution
	workers := runtime.NumCPU()
	if len(nodes) < workers {
		workers = len(nodes)
	}
	if workers == 0 {
		workers = 1
	} // Safety

	batchSize := (len(nodes) + workers - 1) / workers
	var wg sync.WaitGroup

	for i := 0; i < workers; i++ {
		start := i * batchSize
		end := start + batchSize
		if start >= len(nodes) {
			break
		}
		if end > len(nodes) {
			end = len(nodes)
		}

		wg.Add(1)
		go func(chunk []*graph.Node) {
			defer wg.Done()
			for _, n := range chunk {
				// Locking not strictly needed if we don't modify graph, but GetNodes returned a slice from lock.
				// We access graph edges which requires lock if strictly following graph.go logic?
				// GetEdges uses RLock inside.

				outgoing := len(e.graph.GetEdges(n.GraphID))
				incoming := len(e.graph.GetReverseEdges(n.GraphID))

				vars := map[string]interface{}{
					"crn": map[string]string{
						"id":       n.CRN.String(),
						"provider": n.CRN.Provider,
						"source":   n.CRN.SourceName(),
						"service":  n.CRN.Service,
						"type":     n.CRN.Type,
						"account":  n.CRN.Account,
						"region":   n.CRN.Region,
						"scope":    n.CRN.Scope(),
					},
					"edges": map[string]int{
						"incoming": incoming,
						"outgoing": outgoing,
					},
					"cost":     n.Cost,
					"is_waste": n.IsWaste,
					"tags":     n.Properties["Tags"],
				}

				// Handle Tags nil safety / normalization
				if vars["tags"] == nil {
					vars["tags"] = map[string]string{}
				} else if _, ok := vars["tags"].(map[string]string); !ok {
					// Try conversion if it's generic map
					newTags := make(map[string]string)
					if m, ok := n.Properties["Tags"].(map[string]interface{}); ok {
						for k, v := range m {
							if s, ok := v.(string); ok {
								newTags[k] = s
							}
						}
					}
					if m, ok := n.Properties["tags"].(map[string]interface{}); ok {
						for k, v := range m {
							if s, ok := v.(string); ok {
								newTags[k] = s
							}
						}
					}
					vars["tags"] = newTags
				}

				out, _, err := prg.Eval(vars)
				if err == nil {
					if match, ok := out.Value().(bool); ok && match {
						results <- n
					}
				}
			}
		}(nodes[start:end])
	}

	wg.Wait()
	close(results)

	var matchedNodes []*graph.Node
	for n := range results {
		matchedNodes = append(matchedNodes, n)
	}

	// Deterministic Output
	sort.Slice(matchedNodes, func(i, j int) bool {
		return matchedNodes[i].IDStr() < matchedNodes[j].IDStr()
	})

	return matchedNodes, nil
}
