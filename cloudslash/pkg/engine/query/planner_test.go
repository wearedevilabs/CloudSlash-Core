// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package query

import (
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/google/cel-go/cel"

	exprpb "google.golang.org/genproto/googleapis/api/expr/v1alpha1"
	"github.com/stretchr/testify/assert"
)

func setupTestGraph() *graph.UniversalGraph {
	g := graph.NewUniversalGraph()

	// Add AWS EC2 Instance
	fields1 := map[string]interface{}{"cost": 10.0}
	g.AddNode(&graph.Node{
		CRN:        crn.New("aws", "us-east-1", "ec2", "instance", "123", "i-1"),
		Properties: fields1,
	})

	// Add AWS S3 Bucket
	fields2 := map[string]interface{}{"cost": 5.0}
	g.AddNode(&graph.Node{
		CRN:        crn.New("aws", "us-east-1", "s3", "bucket", "123", "b-1"),
		Properties: fields2,
	})

	// Add GCP Instance
	fields3 := map[string]interface{}{"cost": 20.0}
	g.AddNode(&graph.Node{
		CRN:        crn.New("gcp", "us-central1", "compute", "instance", "456", "d-1"),
		Properties: fields3,
	})

	return g
}

func parseAST(t *testing.T, expr string) *exprpb.Expr {
	env, _ := cel.NewEnv(
		cel.Variable("crn", cel.MapType(cel.StringType, cel.StringType)),
		cel.Variable("cost", cel.DoubleType),
	)
	ast, issues := env.Compile(expr)
	if issues != nil && issues.Err() != nil {
		t.Fatalf("Failed to compile %s: %v", expr, issues.Err())
	}
	parsed, err := cel.AstToParsedExpr(ast)
	if err != nil {
		t.Fatalf("Failed to parse %s: %v", expr, err)
	}
	return parsed.GetExpr()
}

func TestPlanner_SimpleEquality(t *testing.T) {
	g := setupTestGraph()
	p := NewPlanner(g)

	nodes, err := p.PlanAndExecute(parseAST(t, `crn.provider == "aws"`))

	assert.NoError(t, err)
	assert.NotNil(t, nodes)
	assert.Len(t, nodes, 2) // i-1 and b-1
}

func TestPlanner_RefinedEquality(t *testing.T) {
	g := setupTestGraph()
	p := NewPlanner(g)

	nodes, err := p.PlanAndExecute(parseAST(t, `crn.provider == "aws" && crn.service == "s3"`))

	assert.NoError(t, err)
	assert.NotNil(t, nodes)
	assert.Len(t, nodes, 1) // b-1
	assert.Equal(t, "b-1", nodes[0].CRN.ID)
}

func TestPlanner_OrCondition(t *testing.T) {
	g := setupTestGraph()
	p := NewPlanner(g)

	// Optimized OR
	nodes, err := p.PlanAndExecute(parseAST(t, `crn.service == "ec2" || crn.service == "compute"`))

	assert.NoError(t, err)
	assert.NotNil(t, nodes)
	assert.Len(t, nodes, 2) // i-1 (ec2) and d-1 (compute)
}

func TestPlanner_PartialOptimization(t *testing.T) {
	g := setupTestGraph()
	p := NewPlanner(g)

	// Indexed AND Unindexed -> Should return indexed set
	nodes, err := p.PlanAndExecute(parseAST(t, `crn.provider == "aws" && cost > 100.0`))

	assert.NoError(t, err)
	assert.NotNil(t, nodes)
	// Should return candidates matching "aws" (2 nodes)
	// The engine itself handles the filtering of cost > 100.0
	// Planner's job is candidate generation.
	assert.Len(t, nodes, 2)
}

func TestPlanner_UnoptimizedOr(t *testing.T) {
	g := setupTestGraph()
	p := NewPlanner(g)

	// Indexed OR Unindexed -> Can't optimize
	nodes, err := p.PlanAndExecute(parseAST(t, `crn.provider == "aws" || cost > 100.0`))

	assert.NoError(t, err)
	assert.Nil(t, nodes) // Should return nil to trigger full scan
}
