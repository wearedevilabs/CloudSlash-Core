// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package rightsize

import (
	"fmt"
	"strings"
	"sync"

	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// Recommendation describes a right-sizing suggestion for a single resource.
type Recommendation struct {
	CRN            string
	Cloud          string
	ResourceType   string
	Region         string
	CurrentSpec    string
	SuggestedSpec  string
	MonthlySavings float64
	Rationale      string
	Confidence     string // "high", "medium", "low"
}

// Ladder is a provider-specific downsize map: current SKU -> smaller SKU.
// Providers register ladders via RegisterLadder; the core stays neutral.
type Ladder struct {
	Provider     string
	ResourceKind string // e.g. "compute/instance"
	Steps        map[string]string
	SavingsFrac  float64
}

var (
	laddersMu sync.RWMutex
	ladders   = map[string]Ladder{} // key: provider+"/"+kind
)

// RegisterLadder adds or replaces a provider SKU ladder. Safe for init()-time
// registration by plugins. Passing a nil or empty Steps map is a no-op.
func RegisterLadder(l Ladder) {
	if len(l.Steps) == 0 {
		return
	}
	if l.SavingsFrac <= 0 {
		l.SavingsFrac = 0.45
	}
	laddersMu.Lock()
	defer laddersMu.Unlock()
	ladders[l.Provider+"/"+l.ResourceKind] = l
}

// ladderFor returns the registered ladder for provider+kind, or (nil, false).
func ladderFor(provider, kind string) (*Ladder, bool) {
	laddersMu.RLock()
	defer laddersMu.RUnlock()
	l, ok := ladders[provider+"/"+kind]
	if !ok {
		return nil, false
	}
	return &l, true
}

func init() {
	// AWS compute ladder
	RegisterLadder(Ladder{
		Provider:     "aws",
		ResourceKind: "compute/instance",
		Steps: map[string]string{
			"m5.xlarge":   "m5.large",
			"m5.2xlarge":  "m5.xlarge",
			"m5.4xlarge":  "m5.2xlarge",
			"m5.8xlarge":  "m5.4xlarge",
			"m5.12xlarge": "m5.8xlarge",
			"m5.16xlarge": "m5.12xlarge",
			"m5.24xlarge": "m5.16xlarge",
			"m6i.xlarge":  "m6i.large",
			"m6i.2xlarge": "m6i.xlarge",
			"m6i.4xlarge": "m6i.2xlarge",
			"m6i.8xlarge": "m6i.4xlarge",
			"c5.xlarge":   "c5.large",
			"c5.2xlarge":  "c5.xlarge",
			"c5.4xlarge":  "c5.2xlarge",
			"c5.9xlarge":  "c5.4xlarge",
			"r5.xlarge":   "r5.large",
			"r5.2xlarge":  "r5.xlarge",
			"r5.4xlarge":  "r5.2xlarge",
			"r5.8xlarge":  "r5.4xlarge",
			"t3.medium":   "t3.small",
			"t3.large":    "t3.medium",
			"t3.xlarge":   "t3.large",
			"t3.2xlarge":  "t3.xlarge",
		},
		SavingsFrac: 0.45,
	})
	// Azure compute ladder
	RegisterLadder(Ladder{
		Provider:     "azure",
		ResourceKind: "compute/instance",
		Steps: map[string]string{
			"Standard_D4s_v3":  "Standard_D2s_v3",
			"Standard_D8s_v3":  "Standard_D4s_v3",
			"Standard_D16s_v3": "Standard_D8s_v3",
			"Standard_D32s_v3": "Standard_D16s_v3",
			"Standard_D4_v3":   "Standard_D2_v3",
			"Standard_D8_v3":   "Standard_D4_v3",
			"Standard_E4s_v3":  "Standard_E2s_v3",
			"Standard_E8s_v3":  "Standard_E4s_v3",
		},
		SavingsFrac: 0.45,
	})
	// GCP compute ladder
	RegisterLadder(Ladder{
		Provider:     "gcp",
		ResourceKind: "compute/instance",
		Steps: map[string]string{
			"n1-standard-4":  "n1-standard-2",
			"n1-standard-8":  "n1-standard-4",
			"n1-standard-16": "n1-standard-8",
			"n1-standard-32": "n1-standard-16",
			"n2-standard-4":  "n2-standard-2",
			"n2-standard-8":  "n2-standard-4",
			"n2-standard-16": "n2-standard-8",
			"e2-standard-4":  "e2-standard-2",
			"e2-standard-8":  "e2-standard-4",
			"e2-standard-16": "e2-standard-8",
		},
		SavingsFrac: 0.45,
	})
}

// Analyze scans all graph nodes and generates right-sizing recommendations.
// It applies heuristics based on CPU/memory utilization stored in node Properties.
func Analyze(g *graph.Graph) []Recommendation {
	var recs []Recommendation

	for n := range g.GetNodes() {
		provider, _ := n.Properties["Provider"].(string)
		provider = strings.ToLower(provider)

		// Map Terraform/aws-native type strings to the canonical compute kind.
		// For providers that don't use "instance" as the type string, plugins can
		// set a "Kind" property or we fall back to provider-specific heuristics.
		kind := "compute/instance"
		if k, ok := n.Properties["Kind"].(string); ok && k != "" {
			kind = k
		} else if strings.Contains(strings.ToLower(n.TypeStr()), "virtual-machine") {
			kind = "compute/instance"
		}

		if recs = append(recs, analyzeCompute(n, provider, kind)...); true {
		}
		// NoSQL tables (e.g. DynamoDB) carry their own right-sizing profile;
		// any provider emitting the "table" type with billing-mode properties
		// is analyzed by the same rules.
		if n.TypeStr() == "table" {
			recs = append(recs, analyzeDynamoDB(n)...)
		}
	}

	return recs
}

// analyzeCompute generates a right-sizing recommendation using the registered
// provider ladder. Unknown providers or SKUs return no recommendation.
func analyzeCompute(n *graph.Node, provider, kind string) []Recommendation {
	avgCPU, _ := floatProp(n, "AvgCPU14d")
	if avgCPU <= 0 || avgCPU >= 40 {
		return nil
	}

	// Discover the SKU field used by this provider.
	sku := ""
	for _, key := range []string{"InstanceType", "VMSize", "MachineType"} {
		if v, ok := n.Properties[key].(string); ok && v != "" {
			sku = v
			break
		}
	}
	if sku == "" {
		return nil
	}

	l, ok := ladderFor(provider, kind)
	if !ok {
		return nil
	}
	suggested, ok := l.Steps[sku]
	if !ok {
		return nil
	}

	savings := n.Cost * l.SavingsFrac
	if avgCPU > 20 {
		savings = n.Cost * 0.2
	}

	confidence := "medium"
	if avgCPU < 10 {
		confidence = "high"
	}

	return []Recommendation{{
		CRN:            n.IDStr(),
		Cloud:          provider,
		ResourceType:   kind,
		Region:         n.CRN.Region,
		CurrentSpec:    sku,
		SuggestedSpec:  suggested,
		MonthlySavings: savings,
		Rationale:      fmt.Sprintf("%.1f%% avg CPU over 14 days — resource is significantly over-provisioned", avgCPU),
		Confidence:     confidence,
	}}
}

// analyzeDynamoDB generates right-sizing for DynamoDB (provisioned → on-demand).
func analyzeDynamoDB(n *graph.Node) []Recommendation {
	if n.TypeStr() != "table" {
		return nil
	}
	billing, _ := n.Properties["BillingMode"].(string)
	if !strings.EqualFold(billing, "PROVISIONED") {
		return nil
	}

	wcuUtil, _ := floatProp(n, "WCUUtilizationPct")
	rcuUtil, _ := floatProp(n, "RCUUtilizationPct")
	if wcuUtil >= 30 || rcuUtil >= 30 {
		return nil // reasonable utilization
	}

	tableName, _ := n.Properties["TableName"].(string)
	savings := n.Cost * 0.4 // On-demand typically saves 40%+ for low-traffic tables

	return []Recommendation{{
		CRN:            n.IDStr(),
		Cloud:          "aws",
		ResourceType:   "database/nosql-table",
		Region:         n.CRN.Region,
		CurrentSpec:    "PROVISIONED",
		SuggestedSpec:  "PAY_PER_REQUEST (on-demand)",
		MonthlySavings: savings,
		Rationale:      fmt.Sprintf("Table %q: WCU %.1f%% / RCU %.1f%% utilization — on-demand saves ~40%% for low-traffic workloads", tableName, wcuUtil, rcuUtil),
		Confidence:     "high",
	}}
}

// floatProp safely extracts a float64 property from a graph node.
func floatProp(n *graph.Node, key string) (float64, bool) {
	v, ok := n.Properties[key]
	if !ok {
		return 0, false
	}
	switch val := v.(type) {
	case float64:
		return val, true
	case float32:
		return float64(val), true
	case int:
		return float64(val), true
	case int64:
		return float64(val), true
	}
	return 0, false
}

// PrintRecommendations prints a formatted right-sizing report to stdout.
func PrintRecommendations(recs []Recommendation) {
	if len(recs) == 0 {
		return
	}

	totalSavings := 0.0
	for _, r := range recs {
		totalSavings += r.MonthlySavings
	}

	fmt.Printf("\n💡 Right-Sizing Recommendations (%d items, $%.0f/mo potential savings)\n\n", len(recs), totalSavings)
	fmt.Printf("  %-12s %-20s %-20s %-10s %s\n", "CLOUD", "CURRENT", "SUGGESTED", "SAVINGS/MO", "RATIONALE")
	fmt.Printf("  %s\n", strings.Repeat("─", 90))

	for _, r := range recs {
		rationale := r.Rationale
		if len(rationale) > 55 {
			rationale = rationale[:52] + "..."
		}
		fmt.Printf("  %-12s %-20s %-20s $%-9.0f %s\n",
			r.Cloud, r.CurrentSpec, r.SuggestedSpec, r.MonthlySavings, rationale)
	}
	fmt.Println()
}
