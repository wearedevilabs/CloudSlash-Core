// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package aws

import (
	"context"
	"encoding/json"
	"sync"

	pb "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/scankit"
)

// EdgeType is a normalized relationship between two resources. It mirrors the
// core graph's edge vocabulary so the engine can rebuild edges without the
// plugin importing any core graph package.
type EdgeType string

const (
	EdgeTypeAttachedTo EdgeType = "AttachedTo"
	EdgeTypeSecuredBy  EdgeType = "SecuredBy"
	EdgeTypeContains   EdgeType = "Contains"
	EdgeTypeRuns       EdgeType = "Runs"
	EdgeTypeFlowsTo    EdgeType = "FlowsTo"
	EdgeTypeGrants     EdgeType = "Grants"
	EdgeTypeUses       EdgeType = "Uses"
	EdgeTypeUnknown    EdgeType = "Unknown"
)

// Node is a normalized resource discovered by a scanner. It carries only a
// string CRN, generic properties, and an estimated monthly cost — no AWS types.
type Node struct {
	CRN        string
	Properties map[string]interface{}
	Cost       float64
}

// Edge links two normalized nodes by CRN with a relationship type.
type Edge struct {
	Source string
	Target string
	Type   EdgeType
}

// Collector accumulates normalized nodes and edges during a scan and converts
// them to the plugin SDK's wire types for streaming. It is deliberately small:
// the engine owns the real graph; the plugin only gathers data.
//
// A Collector is safe for concurrent use. Scanners start per-resource metric
// lookups with Go and write results with SetProperty; Wait must return before
// the nodes are read for streaming.
type Collector struct {
	mu    sync.RWMutex
	nodes []*Node
	edges []*Edge
	byCRN map[string]*Node
	bg    *scankit.Group
	// account replaces the placeholder account segment in every CRN that is
	// streamed out, so the engine and the remediator see the real account.
	account string
}

// NewCollector returns an empty collector.
func NewCollector() *Collector {
	return &Collector{byCRN: make(map[string]*Node), bg: scankit.NewGroup(scankit.DefaultLimit)}
}

// AddNode records a node with generic properties.
func (c *Collector) AddNode(crn string, props map[string]interface{}) {
	c.AddTypedNode(crn, props, nil)
}

// AddTypedNode records a node. typedData is accepted for API compatibility with
// the legacy scanner surface but is ignored: nodes are always normalized.
func (c *Collector) AddTypedNode(crn string, props map[string]interface{}, _ interface{}) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if n, ok := c.byCRN[crn]; ok {
		for k, v := range props {
			n.Properties[k] = v
		}
		return
	}
	n := &Node{CRN: crn, Properties: props}
	c.nodes = append(c.nodes, n)
	c.byCRN[crn] = n
}

// GetNode returns the node for a CRN, or nil if it has not been scanned.
func (c *Collector) GetNode(crn string) *Node {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.byCRN[crn]
}

// SetProperty sets one property on an existing node. It reports whether the
// node exists. Use it, not direct writes to Node.Properties, from background
// tasks.
func (c *Collector) SetProperty(crn, key string, value interface{}) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	n, ok := c.byCRN[crn]
	if !ok {
		return false
	}
	if n.Properties == nil {
		n.Properties = make(map[string]interface{})
	}
	n.Properties[key] = value
	return true
}

// SetAccount sets the AWS account ID written into streamed CRNs. Scanners build
// CRNs with the placeholder account "current" because they run before the
// account is known to them; the real ID is substituted when nodes and edges are
// converted for streaming.
func (c *Collector) SetAccount(id string) {
	c.mu.Lock()
	c.account = id
	c.mu.Unlock()
}

// outCRN returns raw with the placeholder account replaced by the real one.
// Callers hold c.mu.
func (c *Collector) outCRN(raw string) string {
	if c.account == "" {
		return raw
	}
	region, service, typ, account, id := parseCRN(raw)
	if id == "" || account != PlaceholderAccount {
		return raw
	}
	return toCRN(region, c.account, service, typ, id)
}

// Go runs fn in the background with bounded concurrency. Wait blocks until all
// such tasks have finished.
func (c *Collector) Go(ctx context.Context, name string, fn func(context.Context)) {
	c.bg.Go(ctx, name, func(ctx context.Context) error {
		fn(ctx)
		return nil
	})
}

// Wait blocks until every task started with Go has finished.
func (c *Collector) Wait() error { return c.bg.Wait() }

// AddEdge records an edge with an Unknown relationship (dependency).
func (c *Collector) AddEdge(src, dst string) {
	c.AddTypedEdge(src, dst, EdgeTypeUnknown, 1)
}

// AddTypedEdge records an edge with an explicit relationship type. weight is
// accepted for compatibility but is not required by the wire format.
func (c *Collector) AddTypedEdge(src, dst string, t EdgeType, _ int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.edges = append(c.edges, &Edge{Source: src, Target: dst, Type: t})
}

// Nodes converts the collected nodes to SDK wire nodes.
func (c *Collector) Nodes() []*pb.Node {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]*pb.Node, 0, len(c.nodes))
	for _, n := range c.nodes {
		props, _ := json.Marshal(n.Properties)
		out = append(out, &pb.Node{Crn: c.outCRN(n.CRN), Properties: props, Cost: n.Cost})
	}
	return out
}

// Edges converts the collected edges to SDK wire edges.
func (c *Collector) Edges() []*pb.Edge {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]*pb.Edge, 0, len(c.edges))
	for _, e := range c.edges {
		out = append(out, &pb.Edge{SourceCrn: c.outCRN(e.Source), TargetCrn: c.outCRN(e.Target), Relation: string(e.Type)})
	}
	return out
}
