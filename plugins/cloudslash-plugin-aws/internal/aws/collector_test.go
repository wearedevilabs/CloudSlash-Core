// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package aws

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	pb "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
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

// Streamed CRNs must carry the real account so Remediate can match it against
// the caller identity.
func TestCollectorStreamsRealAccount(t *testing.T) {
	c := NewCollector()
	nat := toCRN("us-east-1", PlaceholderAccount, "ec2", "natgateway", "nat-1")
	vpc := toCRN("us-east-1", PlaceholderAccount, "ec2", "vpc", "vpc-1")
	c.AddNode(nat, map[string]interface{}{})
	c.AddNode(vpc, map[string]interface{}{})
	c.AddTypedEdge(nat, vpc, EdgeTypeContains, 1)
	c.SetAccount("123456789012")

	for _, n := range c.Nodes() {
		if _, _, _, account, _ := parseCRN(n.Crn); account != "123456789012" {
			t.Fatalf("node %s kept placeholder account", n.Crn)
		}
	}
	e := c.Edges()[0]
	if _, _, _, a, _ := parseCRN(e.SourceCrn); a != "123456789012" {
		t.Fatalf("edge source %s kept placeholder account", e.SourceCrn)
	}
	if _, _, _, a, _ := parseCRN(e.TargetCrn); a != "123456789012" {
		t.Fatalf("edge target %s kept placeholder account", e.TargetCrn)
	}
	// Internal lookups keep working with the placeholder form.
	if c.GetNode(nat) == nil {
		t.Fatal("internal lookup by scanner CRN must still work")
	}
}

func TestRemediateRejectsPlaceholderAccount(t *testing.T) {
	resp, err := Remediate(context.Background(), &pb.RemediateRequest{
		Crn:    toCRN("us-east-1", PlaceholderAccount, "ec2", "instance", "i-1"),
		Action: "stop",
	})
	if err != nil || resp.Success || !strings.Contains(resp.Error, "no account ID") {
		t.Fatalf("resp=%+v err=%v", resp, err)
	}
}
