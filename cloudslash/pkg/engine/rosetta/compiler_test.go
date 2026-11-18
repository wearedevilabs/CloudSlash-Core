// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package rosetta_test

import (
	"context"
	"testing"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/rosetta"
)

const unknownServiceFixture = `{
  "resources": [{
    "type": "aws_bedrock_agent",
    "name": "my_agent",
    "instances": [{"attributes": {"id": "agent-123", "arn": "arn:aws:bedrock:us-east-1:999999999999:agent/agent-123"}}]
  }]
}`

// TestCompilerMapsUnknownService verifies structural typing:
// a service we've never seen before still maps to a valid CRN node.
func TestCompilerMapsUnknownService(t *testing.T) {
	c := rosetta.NewCompiler()
	g, err := c.Compile([]byte(unknownServiceFixture))
	if err != nil {
		t.Fatalf("compile failed: %v", err)
	}
	nodes := g.Nodes()
	if len(nodes) != 1 {
		t.Fatalf("expected 1 node, got %d", len(nodes))
	}
	if nodes[0].CRN.Service != "aws_bedrock_agent" {
		t.Fatalf("structural typing failed: expected service=aws_bedrock_agent, got %s", nodes[0].CRN.Service)
	}
	if nodes[0].CRN.Account != "999999999999" {
		t.Fatalf("expected account from ARN, got %q", nodes[0].CRN.Account)
	}
}

const crossAZFixture = `{
  "resources": [
    {
      "type": "aws_instance",
      "name": "web",
      "instances": [{"attributes": {"id": "i-aaa", "availability_zone": "us-east-1a", "subnet_id": "subnet-bbb"}}]
    },
    {
      "type": "aws_subnet",
      "name": "private",
      "instances": [{"attributes": {"id": "subnet-bbb", "availability_zone": "us-east-1b"}}]
    }
  ]
}`

// TestHydratePhysics_CrossAZFriction verifies that an edge between two different-AZ
// nodes gets Friction = $0.01/GB in offline mode (nil client).
func TestHydratePhysics_CrossAZFriction(t *testing.T) {
	c := rosetta.NewCompiler()
	g, err := c.Compile([]byte(crossAZFixture))
	if err != nil {
		t.Fatalf("compile failed: %v", err)
	}

	if err := c.HydratePhysics(context.Background(), g, nil); err != nil {
		t.Fatalf("hydrate failed: %v", err)
	}

	edges := g.Edges()
	if len(edges) == 0 {
		t.Fatal("expected at least one inferred edge (subnet_id reference)")
	}
	for _, e := range edges {
		if e.Friction != 0.01 {
			t.Fatalf("expected cross-AZ friction $0.01/GB, got %f", e.Friction)
		}
	}
}
