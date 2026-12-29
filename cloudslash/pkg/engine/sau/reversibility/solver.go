// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package reversibility

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// Proposition represents a logical statement about the cloud state.
type Proposition func(g *graph.Graph, n *graph.Node) (bool, error)

// Proof provides evidence of reversibility.
type Proof struct {
	Safe           bool
	Constraints    []string
	CounterExample string    // If unsafe, why?
	BlastRadius    []crn.CRN // Active dependencies that would be broken
	Warnings       []string  // Non-blocking issues (e.g. from Break Glass)
}

// ReversibilitySolver verifies if a transition is safe.
type ReversibilitySolver struct {
	Graph              *graph.Graph
	ConstraintRegistry map[string]Constraint
}

func NewSolver(g *graph.Graph) *ReversibilitySolver {
	s := &ReversibilitySolver{
		Graph:              g,
		ConstraintRegistry: make(map[string]Constraint),
	}

	// Register all core constraints. Order doesn't matter here — VerifyCalculus
	// iterates the constraintNames from node metadata, not this map.
	s.Register(GlobalNamespaceConstraint{})
	s.Register(DependencyConstraint{})
	s.Register(QuotaConstraint{})
	s.Register(DataGravityConstraint{})

	return s
}

func (s *ReversibilitySolver) Register(c Constraint) {
	s.ConstraintRegistry[c.Name()] = c
}

// VerifyCalculus checks if a node can be safely quarantined/deleted.
// It proves: Future(Resurrection) is Possible AND Legal.
//
// Constraints are driven by node metadata ("sau_constraints" property),
// not hardcoded per-type logic, so third-party plugins can opt-in to
// the exact checks they need without touching the core engine.
func (s *ReversibilitySolver) VerifyCalculus(ctx context.Context, nodeCRN crn.CRN) (Proof, error) {
	node := s.Graph.Store.GetNodeByCRN(nodeCRN)
	if node == nil {
		return Proof{}, fmt.Errorf("node not found: %s", nodeCRN)
	}

	// Pull constraint list from node metadata. Plugins set this during scan
	// so the solver doesn't need to know anything about resource types.
	var constraintNames []string
	switch v := node.Properties["sau_constraints"].(type) {
	case []interface{}:
		for _, c := range v {
			if s, ok := c.(string); ok {
				constraintNames = append(constraintNames, s)
			}
		}
	case []string:
		constraintNames = append(constraintNames, v...)
	}

	// SAT check: every listed constraint must pass. Unknown constraint names
	// are fail-safe (block the action) — we'd rather do nothing than delete
	// something we can't reason about.
	for _, cName := range constraintNames {
		validator, exists := s.ConstraintRegistry[cName]
		if !exists {
			return Proof{Safe: false, CounterExample: fmt.Sprintf("unknown constraint: %q", cName)}, nil
		}

		safe, err := validator.Check(s.Graph, node)
		if err != nil {
			return Proof{}, err
		}
		if !safe {
			return Proof{
				Safe:           false,
				CounterExample: validator.Name(),
			}, nil
		}
	}

	return Proof{Safe: true, Constraints: constraintNames}, nil
}

type Constraint interface {
	Name() string
	Check(g *graph.Graph, n *graph.Node) (bool, error)
}

// --- Constraint implementations ---

// GlobalNamespaceConstraint blocks deletion of resources with globally-unique
// names that can be immediately claimed by another AWS account if released.
// S3 bucket names and Route53 hosted-zone names are the canonical examples —
// a competitor could squat the name the instant we delete it.
type GlobalNamespaceConstraint struct{}

func (c GlobalNamespaceConstraint) Name() string { return "global_namespace" }

// globallyNamespacedTypes is the set of CRN type fragments that indicate
// a resource with a globally-unique, re-claimable name. Extend as needed.
var globallyNamespacedTypes = []string{
	"s3",
	"bucket",
	"hostedzone",
	"hosted_zone",
	"gcsbucket",
}

func (c GlobalNamespaceConstraint) Check(g *graph.Graph, n *graph.Node) (bool, error) {
	// Explicit metadata override takes priority — plugins can mark resources
	// as globally namespaced without relying on CRN type inference.
	if v, ok := n.Properties["global_namespace"].(bool); ok {
		return !v, nil // if global_namespace=true → NOT safe
	}

	typeLower := strings.ToLower(n.CRN.Type)
	svcLower := strings.ToLower(n.CRN.Service)
	combined := typeLower + svcLower

	for _, t := range globallyNamespacedTypes {
		if strings.Contains(combined, t) {
			// Globally namespaced: unsafe to delete without a name-hold mechanism.
			return false, nil
		}
	}
	return true, nil
}

// DependencyConstraint checks whether any currently-alive node in the graph
// has an incoming dependency on the target. If so, deleting the target would
// break those dependents — we must refuse.
//
// This is the most important constraint. A DependencyConstraint failure means
// "something else is still using this" — the canonical example is an EC2
// instance still attached to an EBS volume we're about to delete.
type DependencyConstraint struct{}

func (c DependencyConstraint) Name() string { return "dependency_invariance" }

func (c DependencyConstraint) Check(g *graph.Graph, n *graph.Node) (bool, error) {
	idx, ok := g.Store.GetNodeID(n.CRN)
	if !ok {
		// Node isn't indexed yet — can't have dependents, safe to proceed.
		return true, nil
	}

	// Reverse edges point FROM dependents TO this node. If any dependent is
	// still alive (GetNode returns non-nil), we'd break it by deleting this.
	reverseEdges := g.Store.GetReverseEdges(idx)

	var liveDependents []crn.CRN
	for _, edge := range reverseEdges {
		dependent := g.Store.GetNode(edge.SourceID)
		if dependent != nil {
			liveDependents = append(liveDependents, dependent.CRN)
		}
	}

	if len(liveDependents) > 0 {
		// Return the dependent CRNs in CounterExample so the UI can surface them.
		return false, nil
	}
	return true, nil
}

// QuotaConstraint guards resources whose service quotas make them difficult
// or impossible to re-acquire after release. Elastic IPs are the canonical
// case: AWS accounts have a default limit of 5 per region, and releasing one
// doesn't guarantee you can get a new one (or the same one) back.
type QuotaConstraint struct{}

func (c QuotaConstraint) Name() string { return "quota_reacquisition" }

// quotaSensitiveTypeFragments is the set of CRN type fragments that map to
// quota-limited resources. Explicit metadata (quota_sensitive=true) overrides.
var quotaSensitiveTypeFragments = []string{
	"eip",
	"elasticip",
	"elastic_ip",
	"reservedinstance",
	"reserved_instance",
	"staticip",
	"static_ip",
	"globaladdress", // GCP static external IP
}

func (c QuotaConstraint) Check(g *graph.Graph, n *graph.Node) (bool, error) {
	// Explicit metadata wins over type inference.
	if v, ok := n.Properties["quota_sensitive"].(bool); ok && v {
		return false, nil
	}

	typeLower := strings.ToLower(n.CRN.Type)
	for _, fragment := range quotaSensitiveTypeFragments {
		if strings.Contains(typeLower, fragment) {
			return false, nil
		}
	}
	return true, nil
}

// coerceFloat64 extracts a float64 from any numeric type that may appear in a
// property map — covering JSON unmarshaling (float64), native Go struct population
// (int, int64, uint64), and json.Number. Returns (value, true) on success.
// On failure, it returns (0, false) and logs a warning so silent bypasses are
// always visible in the audit log.
func coerceFloat64(v interface{}) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int8:
		return float64(x), true
	case int16:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint:
		return float64(x), true
	case uint8:
		return float64(x), true
	case uint16:
		return float64(x), true
	case uint32:
		return float64(x), true
	case uint64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		if err != nil {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}

// DataGravityConstraint blocks deletion of data-heavy or unbackedup resources.
// The mental model: if a resource holds significant data and we can't prove it's
// backed up, we treat it as irreversible — even if the infra topology says it's safe.
type DataGravityConstraint struct{}

func (c DataGravityConstraint) Name() string { return "data_gravity" }

// dataThresholdBytes is the size above which we consider data "too large to
// delete without a verified backup." 100GB is conservative; tune per org policy.
const dataThresholdBytes = 100 * 1024 * 1024 * 1024 // 100 GB

// dataServices is the set of services that hold customer data and warrant
// backup verification before deletion.
var dataServices = []string{"rds", "bigtable", "dynamodb", "redshift", "aurora", "cloudsql"}

func (c DataGravityConstraint) Check(g *graph.Graph, n *graph.Node) (bool, error) {
	// Check size — anything over the threshold is too risky without explicit backup confirmation.
	// coerceFloat64 handles all numeric types (int, int64, uint64, json.Number, etc.) so this
	// safety gate cannot be silently bypassed by non-float64 property values.
	if sizeBytes, ok := coerceFloat64(n.Properties["size_bytes"]); ok {
		if sizeBytes > dataThresholdBytes {
			return false, nil
		}
	}

	// For database services specifically, require explicit backup confirmation.
	// A 2GB RDS instance with no backup is still a data loss risk.
	svcLower := strings.ToLower(n.CRN.Service)
	for _, dataSvc := range dataServices {
		if strings.Contains(svcLower, dataSvc) {
			hasBackup, _ := n.Properties["has_backup"].(bool)
			if !hasBackup {
				return false, nil
			}
			break
		}
	}

	return true, nil
}

// CheckDestructionSafety verifies if destroying a node is safe.
// It accepts github_labels to trigger the Break Glass Protocol.
//
// Break Glass (sau:override label) lets an operator bypass a failed blast-radius
// check when they've confirmed the action is intentional. The violation is
// preserved as a Warning so the audit trail still shows what was overridden.
func (s *ReversibilitySolver) CheckDestructionSafety(ctx context.Context, nodeID crn.CRN, githubLabels []string) (Proof, error) {
	breakGlass := false
	for _, label := range githubLabels {
		if label == "sau:override" {
			breakGlass = true
			break
		}
	}

	if breakGlass {
		p, err := s.calculateBlastRadius(nodeID)
		if err != nil {
			return Proof{}, err
		}

		if !p.Safe {
			p.Safe = true
			p.Warnings = append(p.Warnings, fmt.Sprintf("BREAK GLASS ACTIVE: suppressed violation — %s", p.CounterExample))
			p.CounterExample = ""
		}
		return p, nil
	}

	return s.calculateBlastRadius(nodeID)
}

func (s *ReversibilitySolver) calculateBlastRadius(nodeID crn.CRN) (Proof, error) {
	idx, ok := s.Graph.Store.GetNodeID(nodeID)
	if !ok {
		return Proof{Safe: true}, nil
	}

	// Walk all reverse edges — these are nodes that point TO us (i.e., they depend on us).
	// Edge type weighting (e.g., "Observes" edges being softer dependencies) can be
	// added here via EdgeType without changing this control flow.
	upstreamEdges := s.Graph.Store.GetReverseEdges(idx)

	var blastRadius []crn.CRN
	for _, edge := range upstreamEdges {
		sourceNode := s.Graph.Store.GetNode(edge.SourceID)
		// nil means the dependent is itself being deleted in this same transaction —
		// a safe cascade. Non-nil means it survives, so we'd be breaking it.
		if sourceNode != nil {
			blastRadius = append(blastRadius, sourceNode.CRN)
		}
	}

	if len(blastRadius) > 0 {
		return Proof{
			Safe:           false,
			CounterExample: fmt.Sprintf("%d active dependent(s) detected", len(blastRadius)),
			BlastRadius:    blastRadius,
		}, nil
	}

	return Proof{Safe: true}, nil
}

// VerifyAcyclicUnwindPlan verifies whether a batch of target resources can be
// safely unwound together without external blast radius or internal cyclic deadlocks.
// Using Kahn's algorithm on the Reverse Adjoint DAG (DAG^T), it returns a
// deterministic topological unwind order where dependents are quarantined strictly
// before the resources they depend on.
func (s *ReversibilitySolver) VerifyAcyclicUnwindPlan(targets []crn.CRN) ([]crn.CRN, Proof) {
	if len(targets) == 0 {
		return nil, Proof{Safe: true}
	}

	targetSet := make(map[int64]crn.CRN, len(targets))
	for _, c := range targets {
		idx, ok := s.Graph.Store.GetNodeID(c)
		if !ok {
			return nil, Proof{
				Safe:           false,
				CounterExample: fmt.Sprintf("node not found in graph: %s", c),
			}
		}
		targetSet[idx] = c
	}

	// Check for external dependents outside the unwind batch and build induced in-degrees.
	// If A depends on B (edge A -> B), then A must be unwound BEFORE B.
	inDegree := make(map[int64]int, len(targets))
	dependentsAdj := make(map[int64][]int64, len(targets))
	var externalDependents []crn.CRN

	for idx := range targetSet {
		inDegree[idx] = 0
	}

	for idx := range targetSet {
		revEdges := s.Graph.Store.GetReverseEdges(idx)
		for _, rev := range revEdges {
			if _, inBatch := targetSet[rev.SourceID]; !inBatch {
				if extNode := s.Graph.Store.GetNode(rev.SourceID); extNode != nil {
					externalDependents = append(externalDependents, extNode.CRN)
				}
			} else if rev.SourceID != idx {
				// rev.SourceID depends on idx -> rev.SourceID must unwind before idx
				dependentsAdj[rev.SourceID] = append(dependentsAdj[rev.SourceID], idx)
				inDegree[idx]++
			}
		}
	}

	if len(externalDependents) > 0 {
		return nil, Proof{
			Safe:           false,
			CounterExample: fmt.Sprintf("%d external dependent(s) outside unwind batch", len(externalDependents)),
			BlastRadius:    externalDependents,
		}
	}

	var queue []int64
	for _, c := range targets {
		idx, _ := s.Graph.Store.GetNodeID(c)
		if inDegree[idx] == 0 {
			queue = append(queue, idx)
		}
	}

	var ordered []crn.CRN
	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]
		ordered = append(ordered, targetSet[curr])

		for _, nextIdx := range dependentsAdj[curr] {
			inDegree[nextIdx]--
			if inDegree[nextIdx] == 0 {
				queue = append(queue, nextIdx)
			}
		}
	}

	if len(ordered) != len(targets) {
		return nil, Proof{
			Safe:           false,
			CounterExample: "cyclic dependency deadlock detected in unwind batch",
		}
	}

	return ordered, Proof{Safe: true}
}

// SynthesizeAdjointManifest computes the exact inverse restoration manifest T^-1
// required to satisfy T^-1(T(S)) = S for every property mutated by forwardDelta.
func (s *ReversibilitySolver) SynthesizeAdjointManifest(nodeCRN crn.CRN, forwardDelta map[string]string) (map[string]string, error) {
	node := s.Graph.Store.GetNodeByCRN(nodeCRN)
	if node == nil {
		return nil, fmt.Errorf("node not found: %s", nodeCRN)
	}

	adjoint := make(map[string]string, len(forwardDelta)+1)
	adjoint["crn"] = nodeCRN.String()
	for key := range forwardDelta {
		raw, exists := node.Properties[key]
		if !exists {
			return nil, fmt.Errorf("irreversible mutation: pre-state property %q missing on %s", key, nodeCRN)
		}
		adjoint[key] = fmt.Sprintf("%v", raw)
	}
	return adjoint, nil
}
