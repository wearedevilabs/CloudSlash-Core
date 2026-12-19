// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package aws

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

// Background metric lookups must finish, and be visible in the streamed
// nodes, once Wait returns. Run with -race: concurrent writers share the
// collector.
func TestCollectorWaitCompletesBackgroundEnrichment(t *testing.T) {
	c := NewCollector()
	const n = 40
	for i := 0; i < n; i++ {
		c.AddNode(fmt.Sprintf("crn:devi:aws:us-east-1:ec2:natgateway:current:nat-%d", i), map[string]interface{}{"Service": "NATGateway"})
	}
	for i := 0; i < n; i++ {
		crn := fmt.Sprintf("crn:devi:aws:us-east-1:ec2:natgateway:current:nat-%d", i)
		c.Go(context.Background(), "traffic", func(context.Context) {
			time.Sleep(2 * time.Millisecond)
			c.SetProperty(crn, "SumConnections7d", 0.0)
		})
		c.Go(context.Background(), "rooms", func(context.Context) {
			c.SetProperty(crn, "ActiveUserENIs", 0)
		})
	}
	if err := c.Wait(); err != nil {
		t.Fatal(err)
	}
	for _, node := range c.Nodes() {
		var props map[string]interface{}
		if err := json.Unmarshal(node.Properties, &props); err != nil {
			t.Fatal(err)
		}
		if _, ok := props["SumConnections7d"]; !ok {
			t.Fatalf("%s streamed without its connection metric", node.Crn)
		}
		if _, ok := props["ActiveUserENIs"]; !ok {
			t.Fatalf("%s streamed without ActiveUserENIs", node.Crn)
		}
	}
}

func TestCollectorSetPropertyUnknownNode(t *testing.T) {
	if NewCollector().SetProperty("crn:missing", "k", 1) {
		t.Fatal("SetProperty must report a missing node")
	}
}
