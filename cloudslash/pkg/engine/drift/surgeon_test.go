// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package drift

import (
	"strings"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/stretchr/testify/assert"
)

func TestSurgeon_ReverseCompile_StateSync(t *testing.T) {
	// Setup Live Graph with drift node
	live := graph.NewGraph()
	code := graph.NewGraph() // Empty code graph

	nodeCRN := crn.CRN{
		Provider: "aws",
		Service:  "sqs",
		Type:     "queue",
		ID:       "prod-alerts-queue",
	}

	live.AddNode(nodeCRN, map[string]interface{}{
		"VisibilityTimeout": 60,
		"MessageRetention":  86400,
	})
	live.Sync()

	surgeon := NewSurgeon(live, code)

	// Detect
	drifts := surgeon.DetectDrift()
	assert.Len(t, drifts, 1, "Should detect 1 drifted node")

	// Compile
	hclOut, err := surgeon.ReverseCompile(drifts)
	assert.NoError(t, err)

	outStr := strings.TrimSpace(hclOut)

	// Validate Output containing Terraform Import block
	assert.Contains(t, outStr, `resource "aws_queue" "prod_alerts_queue"`)
	assert.Contains(t, outStr, `VisibilityTimeout = 60`)
	assert.Contains(t, outStr, `MessageRetention  = 86400`)

	// Validate State-Sync Directive (TF 1.5+)
	assert.Contains(t, outStr, `import {`)
	assert.Contains(t, outStr, `to = aws_queue.prod_alerts_queue`)
	assert.Contains(t, outStr, `id = "prod-alerts-queue"`)
}
