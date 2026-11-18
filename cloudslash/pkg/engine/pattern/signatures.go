// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package pattern

// Signature represents a known topological pattern (usually "bad" or "waste").
type Signature struct {
	Name        string
	Description string
	RootType    string // Optimisation: Only check nodes of this type
	Iterations  int    // The 'k' used to generate this hash
	Hash        string // The pre-computed WL hash
}

// KnownSignatures is a registry of patterns to detect.
var KnownSignatures = []Signature{
	// Example: This would be populated with real hashes after offline training/analysis.
	// For now, we will add signatures dynamically or use this for structure.
	/*
			{
				Name:        "Empty Load Balancer",
				Description: "A Load Balancer that points to Target Groups which have no healthy targets.",
				RootType:    "AWS::ElasticLoadBalancingV2::LoadBalancer",
		        Iterations:  2,
				Hash:        "e3b0c442...", // Placeholder
			},
	*/
}
