// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package rosetta is the compiler frontend for the Universal Cloud Physics Engine.
// It transforms Terraform state into a Bi-directional Property Graph (AST) where
// nodes carry Mass (state size in bytes) and edges carry Friction (egress $/GB).
//
// Compilation pipeline:
//  1. Parse TF state JSON → ASTNode list (structural typing, no SDK required)
//  2. Infer edges from attribute cross-references (subnet_id, vpc_id, etc.)
//  3. HydratePhysics() — attach Friction to edges via the pricing engine
package rosetta

import (
	"sort"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
)

// ASTNode is a compiled cloud resource in the intermediate representation.
// It uses crn.CRN as the canonical identifier (the IR).
type ASTNode struct {
	CRN crn.CRN
	// Mass is the physical state size in bytes — drives migration cost.
	Mass       float64
	Properties map[string]interface{}
}

// PropertyEdge is a directed edge in the bi-directional property graph.
// Friction is zero until HydratePhysics() is called.
type PropertyEdge struct {
	Source crn.CRN
	Dest   crn.CRN
	// Friction is the egress cost in $/GB between Source and Dest,
	// assigned by HydratePhysics() based on AZ topology.
	Friction float64
	// RefAttr is the Terraform attribute that implied this edge (e.g. "subnet_id").
	RefAttr string
}

// PropertyGraph is the bi-directional AST output of the Rosetta compiler.
type PropertyGraph struct {
	nodes map[string]*ASTNode // keyed by CRN string
	edges []*PropertyEdge
}

// NewPropertyGraph creates an empty graph.
func NewPropertyGraph() *PropertyGraph {
	return &PropertyGraph{nodes: make(map[string]*ASTNode)}
}

// AddNode inserts or replaces a node. Safe for compiler-internal use.
func (g *PropertyGraph) AddNode(n *ASTNode) {
	g.nodes[n.CRN.String()] = n
}

// AddEdge appends an edge.
func (g *PropertyGraph) AddEdge(e *PropertyEdge) {
	g.edges = append(g.edges, e)
}

// Node returns the node for the given CRN, or nil.
func (g *PropertyGraph) Node(c crn.CRN) *ASTNode {
	return g.nodes[c.String()]
}

// Nodes returns all nodes as a slice.
func (g *PropertyGraph) Nodes() []*ASTNode {
	out := make([]*ASTNode, 0, len(g.nodes))
	for _, n := range g.nodes {
		out = append(out, n)
	}
	return out
}

// Edges returns all edges.
func (g *PropertyGraph) Edges() []*PropertyEdge {
	return g.edges
}

// Merge returns a new PropertyGraph containing all nodes and edges from both
// graphs. CRN keys are globally unique (provider is embedded), so there are
// no key collisions between AWS and GCP graphs.
//
// ⚠️  After Merge(), the graph is two disconnected islands — AWS on one side,
// GCP on the other. Call InjectTelemetryEdges() as a mandatory third pass to
// draw the cross-cloud FlowEdge connections; only then will Dinic's Min-Cut
// algorithm partition the multi-cloud topology correctly.
func (g *PropertyGraph) Merge(other *PropertyGraph) *PropertyGraph {
	merged := NewPropertyGraph()
	for k, n := range g.nodes {
		merged.nodes[k] = n
	}
	for k, n := range other.nodes {
		merged.nodes[k] = n
	}
	merged.edges = append(merged.edges, g.edges...)
	merged.edges = append(merged.edges, other.edges...)
	return merged
}

// InjectTelemetryEdges inserts synthetic cross-cloud PropertyEdges between
// boundary nodes of every pair of providers present in the graph.
//
// Without this step, Dinic's algorithm sees disconnected islands and returns $0
// egress — there are no edges crossing the cloud boundary in Terraform state.
//
// Logic:
//  1. Group nodes by provider.
//  2. For each provider, pick boundary nodes: gateway-like services first, then
//     the provider's first node as a synthetic fallback.
//  3. For every (providerA, providerB) pair with providerA < providerB,
//     inject directed edges in both directions with Friction = rate.
//
// Call this on the result of Merge() before running the MILP solver.
func (g *PropertyGraph) InjectTelemetryEdges(crossCloudEgressPerGB float64) {
	if crossCloudEgressPerGB <= 0 {
		// Default: public-cloud inter-cloud egress ≈ $0.09/GB.
		crossCloudEgressPerGB = 0.09
	}

	// boundaryServices lists Terraform service types that are likely network
	// boundaries for a provider. The map is intentionally open; unknown
	// providers fall back to the first node of each provider.
	boundaryServices := map[string][]string{
		"aws":    {"aws_internet_gateway", "aws_vpn_gateway", "aws_vpc"},
		"google": {"google_compute_router", "google_compute_vpn_gateway", "google_compute_network"},
		"azure":  {"azurerm_virtual_network_gateway", "azurerm_virtual_network"},
	}

	// Group nodes by provider.
	byProvider := make(map[string][]*ASTNode)
	for _, n := range g.nodes {
		byProvider[n.CRN.Provider] = append(byProvider[n.CRN.Provider], n)
	}

	// Build provider boundary node lists.
	boundaries := make(map[string][]*ASTNode)
	for provider, nodes := range byProvider {
		want := boundaryServices[provider]
		for _, n := range nodes {
			for _, svc := range want {
				if n.CRN.Service == svc {
					boundaries[provider] = append(boundaries[provider], n)
				}
			}
		}
		if len(boundaries[provider]) == 0 && len(nodes) > 0 {
			boundaries[provider] = []*ASTNode{nodes[0]}
		}
	}

	// Inject edges for every unordered provider pair.
	providers := make([]string, 0, len(boundaries))
	for p := range boundaries {
		providers = append(providers, p)
	}
	sort.Strings(providers)
	for i := 0; i < len(providers); i++ {
		for j := i + 1; j < len(providers); j++ {
			a, b := providers[i], providers[j]
			for _, src := range boundaries[a] {
				for _, dst := range boundaries[b] {
					g.edges = append(g.edges, &PropertyEdge{
						Source:   src.CRN,
						Dest:     dst.CRN,
						Friction: crossCloudEgressPerGB,
						RefAttr:  "telemetry:cross-cloud",
					})
					g.edges = append(g.edges, &PropertyEdge{
						Source:   dst.CRN,
						Dest:     src.CRN,
						Friction: crossCloudEgressPerGB,
						RefAttr:  "telemetry:cross-cloud",
					})
				}
			}
		}
	}
}
