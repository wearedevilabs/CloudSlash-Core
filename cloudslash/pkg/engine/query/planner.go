// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package query

import (
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/RoaringBitmap/roaring"
	"github.com/google/cel-go/common/operators"
	exprpb "google.golang.org/genproto/googleapis/api/expr/v1alpha1"
)

// Planner optimizes queries by pushing predicates down to the index.
type Planner struct {
	graph *graph.UniversalGraph
}

func NewPlanner(g *graph.UniversalGraph) *Planner {
	return &Planner{graph: g}
}

// PlanAndExecute analyzes the AST and returns a set of candidate nodes using the index.
// If no optimization is possible, it returns nil (fallback to full scan).
// Warning: This implementation currently handles simple AND/OR logic for indexed fields.
// It DOES NOT handle complex nested expressions or function calls yet.
func (p *Planner) PlanAndExecute(ast *exprpb.Expr) ([]*graph.Node, error) {
	// Attempt to derive a bitmap from the AST
	bitmap, optimized := p.walk(ast)
	if !optimized {
		return nil, nil // Fallback
	}

	// Convert bitmap to nodes
	// Using Iterator for better performance than ToArray on large sets
	var candidates []*graph.Node
	iter := bitmap.Iterator()
	for iter.HasNext() {
		id := iter.Next()
		node := p.graph.GetNode(int64(id)) // Cast back to int64 for Graph API
		if node != nil {
			candidates = append(candidates, node)
		}
	}

	return candidates, nil
}

// walk recursively traverses the AST to build a candidate bitmap.
// Returns (bitmap, true) if it successfully utilized the index.
// Returns (nil, false) if the expression branch simply cannot be optimized.
func (p *Planner) walk(node *exprpb.Expr) (*roaring.Bitmap, bool) {
	switch k := node.GetExprKind().(type) {
	case *exprpb.Expr_CallExpr:
		call := k.CallExpr
		switch call.Function {
		case operators.LogicalAnd:
			// Intersection
			left, lOk := p.walk(call.Args[0])
			right, rOk := p.walk(call.Args[1])

			if lOk && rOk {
				return roaring.And(left, right), true
			}
			if lOk {
				return left, true
			}
			if rOk {
				return right, true
			}
			return nil, false

		case operators.LogicalOr:
			// Union - requires BOTH sides to be optimized, otherwise we miss nodes!
			left, lOk := p.walk(call.Args[0])
			right, rOk := p.walk(call.Args[1])

			if lOk && rOk {
				return roaring.Or(left, right), true
			}
			// If one side is unoptimized, we can't restrict the set safely using just the other side.
			// (e.g., "indexed OR unindexed" -> must scan all)
			return nil, false

		case operators.Equals:
			// Ensure structure is: indexed_field == literal OR literal == indexed_field
			return p.handleComparison(call)
		}
	}
	return nil, false
}

func (p *Planner) handleComparison(call *exprpb.Expr_Call) (*roaring.Bitmap, bool) {
	if len(call.Args) != 2 {
		return nil, false
	}

	// Normalize: field is left, value is right
	field := p.extractField(call.Args[0])
	val := p.extractValue(call.Args[1])

	if field == "" || val == "" {
		// Try swap
		field = p.extractField(call.Args[1])
		val = p.extractValue(call.Args[0])
	}

	if field != "" && val != "" {
		// We have a match!
		// Supported fields: crn.provider, crn.service, crn.type, crn.region, crn.account
		// We map "crn.provider" -> "provider" for the indexer

		normalizedField := strings.TrimPrefix(field, "crn.")
		// Only optimize if it's one of our indexed fields
		switch normalizedField {
		case "provider", "service", "type", "region", "account":
			return p.graph.QueryIndex(normalizedField, val), true
		}
	}

	return nil, false
}

func (p *Planner) extractField(node *exprpb.Expr) string {
	// Looks for Select (map access) or Ident?
	// CEL "crn.provider" is often:
	// Call(Index, Ident("crn"), String("provider")) OR Select(Ident("crn"), "provider")

	// Simple Select handling
	if sel := node.GetSelectExpr(); sel != nil {
		if op := sel.Operand.GetIdentExpr(); op != nil && op.Name == "crn" {
			return "crn." + sel.Field
		}
	}

	// Handle Map Indexing: crn["provider"]
	if call := node.GetCallExpr(); call != nil && call.Function == operators.Index {
		if len(call.Args) == 2 {
			op := call.Args[0].GetIdentExpr()
			key := call.Args[1].GetConstExpr()
			if op != nil && op.Name == "crn" && key != nil {
				if s, ok := key.ConstantKind.(*exprpb.Constant_StringValue); ok {
					return "crn." + s.StringValue
				}
			}
		}
	}

	return ""
}

func (p *Planner) extractValue(node *exprpb.Expr) string {
	if c := node.GetConstExpr(); c != nil {
		if s, ok := c.ConstantKind.(*exprpb.Constant_StringValue); ok {
			return s.StringValue
		}
	}
	return ""
}
