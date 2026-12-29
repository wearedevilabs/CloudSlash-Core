// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package graph

import (
	"fmt"

	"gonum.org/v1/gonum/graph"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/sys/intern"
)

type SauPhase string

const (
	PhaseActive      SauPhase = "ACTIVE"
	PhaseQuarantined SauPhase = "QUARANTINED"
	PhasePurged      SauPhase = "PURGED" // Was TOMBSTONED
)

type ReachabilityState string

const (
	ReachabilityUnknown    ReachabilityState = "Unknown"
	ReachabilityReachable  ReachabilityState = "Reachable"
	ReachabilityDarkMatter ReachabilityState = "DarkMatter"
)

// MetricDimension represents an arbitrary quantitative or qualitative signal
// attached to a resource by a plugin (cost, carbon, memory, wattage, CVE score).
type MetricDimension struct {
	Key      string  `json:"key"`
	Value    float64 `json:"value"`
	Unit     string  `json:"unit"`
	Category string  `json:"category"` // "financial", "environmental", "security", "operational"
	IsWaste  bool    `json:"is_waste"`
}

// Node wraps resource data for Gonum.
// It implements the gonum/graph.Node interface.
type Node struct {
	GraphID int64 // The internal gonum ID

	// Original Node data
	CRN        crn.CRN
	ResourceID uint32
	Type       uint32
	Properties map[string]interface{}
	TypedData  interface{} // Underlying resource struct.

	// Multi-dimensional metrics (Cost, Carbon, Wattage, IOPS, CVEs)
	Metrics map[string]MetricDimension

	// S.A.U. Lifecycle
	Phase     SauPhase
	Traits    []string
	SAULockID string

	WasteReason   string
	IsWaste       bool
	Justified     bool
	Justification string
	Ignored       bool
	RiskScore     int
	Cost          float64
	// Mass is the physical state size in bytes — heavier nodes have higher migration cost.
	Mass           float64
	SourceLocation string
	Reachability   ReachabilityState

	// Temporal Fields
	ValidFrom int64
	ValidTo   int64

	// ConsoleURL is the cloud-provider-specific deep link to this resource's
	// management console page. Set by the plugin at discovery time — the core
	// TUI never generates URLs. Empty string = hide the [O] hotkey entirely.
	ConsoleURL string
}

// SetMetric registers or updates a metric dimension on this node.
func (n *Node) SetMetric(key string, val float64, unit, category string, isWaste bool) {
	if n.Metrics == nil {
		n.Metrics = make(map[string]MetricDimension)
	}
	n.Metrics[key] = MetricDimension{
		Key:      key,
		Value:    val,
		Unit:     unit,
		Category: category,
		IsWaste:  isWaste,
	}
}

// GetMetric returns a specific metric dimension if registered.
func (n *Node) GetMetric(key string) (MetricDimension, bool) {
	if n.Metrics == nil {
		return MetricDimension{}, false
	}
	m, ok := n.Metrics[key]
	return m, ok
}

// HasTrait checks if the node possesses a specific trait.
func (n *Node) HasTrait(t string) bool {
	for _, trait := range n.Traits {
		if trait == t {
			return true
		}
	}
	return false
}

// ID satisfies the gonum/graph.Node interface.
func (n *Node) ID() int64 {
	return n.GraphID
}

// IDStr returns the string representation of the Node ID.
func (n *Node) IDStr() string {
	return n.CRN.String()
}

// TypeStr returns the string representation of the Node Type.
func (n *Node) TypeStr() string {
	return intern.GetStr(n.Type)
}

// String returns a string representation of the node for debugging.
func (n *Node) String() string {
	return fmt.Sprintf("Node(ID: %d, Type: %d)", n.ResourceID, n.Type)
}

// PhaseRemediated marks a resource that has been successfully remediated.
const PhaseRemediated SauPhase = "REMEDIATED"

// Ensure Node implements graph.Node
var _ graph.Node = (*Node)(nil)
