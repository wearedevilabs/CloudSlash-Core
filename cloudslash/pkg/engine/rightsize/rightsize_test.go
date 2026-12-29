// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package rightsize

import (
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

func TestAnalyze_EC2Downgrade(t *testing.T) {
	g := graph.NewGraph()
	c := crn.New("aws", "us-east-1", "ec2", "instance", "current", "i-oversize")
	_ = g.AddNode(c, map[string]interface{}{
		"Provider":     "aws",
		"InstanceType": "m5.2xlarge",
		"AvgCPU14d":    10.0,
	})
	g.CloseAndWait()
	if n := g.GetNode(c); n != nil {
		n.Cost = 100.0
		n.IsWaste = true
	}

	recs := Analyze(g)
	if len(recs) == 0 {
		t.Fatal("Expected at least 1 right-sizing recommendation for m5.2xlarge at 10% CPU")
	}
	if recs[0].CurrentSpec == recs[0].SuggestedSpec {
		t.Error("Recommended type should differ from current type")
	}
}

func TestAnalyze_HealthyNode(t *testing.T) {
	g := graph.NewGraph()
	c := crn.New("aws", "us-east-1", "ec2", "instance", "current", "i-healthy")
	_ = g.AddNode(c, map[string]interface{}{
		"Provider":     "aws",
		"InstanceType": "t3.micro",
		"CPUUtilAvg":   75.0,
	})
	g.CloseAndWait()
	if n := g.GetNode(c); n != nil {
		n.Cost = 10.0
	}

	recs := Analyze(g)
	if len(recs) != 0 {
		t.Errorf("Expected 0 recommendations for healthy node at 75%% CPU, got %d", len(recs))
	}
}

func TestAnalyze_EmptyGraph(t *testing.T) {
	g := graph.NewGraph()
	g.CloseAndWait()
	recs := Analyze(g)
	if len(recs) != 0 {
		t.Errorf("Expected 0 recommendations for empty graph, got %d", len(recs))
	}
}
