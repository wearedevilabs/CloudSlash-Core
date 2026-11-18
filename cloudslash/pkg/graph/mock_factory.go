// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package graph

import (
	"fmt"
	"math/rand"
	"time"

	"github.com/DrSkyle/cloudslash-plugin-sdk/shared/crn"
)

// GenerateChaosGraph seeds g with a massive multi-cloud disaster designed to
// trigger every single advanced engine (Rosetta, Oracle, Sovereign CEL, Dinic, Tetris).
// The graph is intentionally "poisoned" with metadata that the real mathematical
// engines will autonomously discover and remediate.
//
// Rule: we NEVER fake engine logic. We feed real engines beautifully engineered garbage.
//
// Payloads injected:
//
//	[Rosetta / P]    tf_address on every waste node → real IaC diffs on [P]
//	[CEL / M]        data_classification:PII in us-east-1 → illegal trans-Atlantic flow
//	[Dinic]          500 TB S3 buckets → MaxFlow anchor, $40k egress tax exposed
//	[Oracle HMM]     high api_error_rate on Spot instances → 85% termination risk
//	[Tetris]         10 EKS nodes at 15% CPU → math packs them into 2
//	[Cross-cloud]    overlapping breadcrumb CIDRs → cross-cloud edges drawn automatically
func GenerateChaosGraph(g *Graph, nodeCount int) {
	// #nosec G404 -- synthetic test data only, never security tokens or secrets.
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))

	// ── 0. Cross-cloud breadcrumbs ─────────────────────────────────────────────
	// We plant overlapping CIDRs across clouds. The core linker.go will
	// autonomously discover these and weave the Multi-Cloud Universal Graph.
	// We NEVER draw edges manually — that defeats the point.
	crossCloudCIDRs := []string{
		"10.99.0.0/16",   // The "Data Pipeline" CIDR
		"10.88.0.0/16",   // The "Legacy On-Prem" CIDR
		"172.16.42.0/24", // The "K8s Overlay" CIDR
	}

	// ── 1. Rosetta + Sovereign CEL Poison: Zombie RDS Databases ──────────────
	// These carry tf_address (real IaC compiler reads this on [P] press) and
	// data_classification:PII in us-east-1 (CEL engine flags trans-Atlantic
	// data flow the instant the Sovereign Policy Mesh is activated).
	wastedAuthors := []string{
		"justin.mason@company.com",
		"alex.rivera@company.com",
		"sam.chen@company.com",
	}
	for i := 0; i < 50; i++ {
		cidr := crossCloudCIDRs[i%len(crossCloudCIDRs)]
		id := crn.CRN{
			Provider: "aws", Service: "rds", Region: "us-east-1",
			Account: "000000000", Type: "db-instance",
			ID: fmt.Sprintf("db-legacy-%04d", i),
		}
		g.AddNode(id, map[string]interface{}{
			"provider":      "AWS",
			"region":        "us-east-1",
			"resource_type": "rds_instance",
			"cost":          float64(rng.Intn(600) + 400),
			"is_waste":      true,
			"risk_reason":   "Zero connections for 90 days — cold standby burning cash",

			// cross-cloud breadcrumb CIDR
			"breadcrumb_cidr": cidr,

			// Sovereign CEL / Phase 6 poison
			"data_classification": "PII",
			"compliance":          "GDPR",

			// Rosetta AST / GitOps Terraform poison
			"tf_address":        fmt.Sprintf("aws_db_instance.legacy_db_%d", i),
			"git_blame_author":  wastedAuthors[i%len(wastedAuthors)],
			"git_blame_commit":  fmt.Sprintf("a1b2c3d%d", i),
			"git_blame_message": "Emergency hotfix: spun up read-replica (forgot to delete)",
		})
	}

	// ── 2. Dinic MaxFlow Anchor: Petabyte S3 Data Lakes ──────────────────────
	// 500 TB buckets untouched for 140 days. The Heuristics engine flags them for
	// Glacier Deep Archive. The Dinic solver uses them as massive negative-weight
	// anchors that prevent cloud migration and expose the AWS Egress Tax.
	for i := 0; i < 20; i++ {
		id := crn.CRN{
			Provider: "aws", Service: "s3", Region: "eu-central-1",
			Account: "000000000", Type: "bucket",
			ID: fmt.Sprintf("data-lake-archive-%03d", i),
		}
		g.AddNode(id, map[string]interface{}{
			"provider":           "AWS",
			"region":             "eu-central-1",
			"resource_type":      "s3_bucket",
			"size_gb":            500000, // 500 TB — egress tax is $40,000
			"last_accessed_days": 140,
			"cost":               11500.0, // Monthly S3 Standard bill
			"is_waste":           true,
			"risk_reason":        "500TB of cold data in S3 Standard. Ready for Glacier downgrade.",
			"tf_address":         fmt.Sprintf("aws_s3_bucket.data_lake_%d", i),
		})
	}

	// ── 3. Oracle HMM Poison: High-Volatility Spot Instances ─────────────────
	// Simulated latency turbulence injected as properties. The Bayesian Oracle
	// (HMM Viterbi) ingests latency_p99_ms and api_error_rate to calculate
	// an 85%+ Spot termination risk. No engine code changes — pure data poison.
	for i := 0; i < 100; i++ {
		id := crn.CRN{
			Provider: "aws", Service: "ec2", Region: "us-west-2",
			Account: "000000000", Type: "instance",
			ID: fmt.Sprintf("spot-worker-%05d", i),
		}
		g.AddNode(id, map[string]interface{}{
			"provider":       "AWS",
			"region":         "us-west-2",
			"resource_type":  "ec2_instance",
			"lifecycle":      "spot",
			"cost":           45.0,
			"latency_p99_ms": float64(rng.Intn(400) + 200), // Turbulence
			"api_error_rate": 0.15,                         // 15% error → HMM fires
		})
	}

	// ── 4. Quick Win Payload: Orphaned EBS Zombie Disks ──────────────────────
	// 500 detached volumes. The IaC compiler reads tf_address and generates
	// instant Terraform deletion diffs. The CTO sees $15,000 eliminated from
	// the bill within 30 seconds of pressing [P].
	for i := 0; i < 500; i++ {
		id := crn.CRN{
			Provider: "aws", Service: "ec2", Region: "us-east-1",
			Account: "000000000", Type: "volume",
			ID: fmt.Sprintf("vol-%06d", i),
		}
		g.AddNode(id, map[string]interface{}{
			"provider":      "AWS",
			"region":        "us-east-1",
			"resource_type": "ebs_volume",
			"State":         "available", // Detached — confirmed zombie
			"cost":          float64(rng.Intn(80) + 20),
			"is_waste":      true,
			"risk_reason":   "Unattached EBS volume (Zombie Disk)",
			"tf_address":    fmt.Sprintf("aws_ebs_volume.zombie_disk_%d", i),
		})
	}

	// ── 5. Tetris K8s Poison: Fragmented Pod Packing ─────────────────────────
	// 10 EKS nodes at 15% CPU utilization, each hosting 5 tiny pods.
	// Tetris.Pack() will compress them into 2 nodes and generate
	// deletion manifests for the other 8 — $1,920/month saved.
	k8sHostNodes := 10
	k8sPodsPerNode := 5
	for host := 0; host < k8sHostNodes; host++ {
		hostID := crn.CRN{
			Provider: "aws", Service: "eks", Region: "us-east-1",
			Account: "000000000", Type: "node",
			ID: fmt.Sprintf("eks-node-%02d", host),
		}
		g.AddNode(hostID, map[string]interface{}{
			"provider":        "AWS",
			"resource_type":   "eks_node",
			"cpu_capacity":    8.0,
			"cpu_used":        1.2, // 15% — severely underutilized
			"cost":            240.0,
			"k8s_host":        true,
			"breadcrumb_cidr": crossCloudCIDRs[2],
		})

		for pod := 0; pod < k8sPodsPerNode; pod++ {
			podID := crn.CRN{
				Provider: "aws", Service: "eks", Region: "us-east-1",
				Account: "000000000", Type: "pod",
				ID: fmt.Sprintf("pod-h%02d-%04d", host, pod),
			}
			g.AddNode(podID, map[string]interface{}{
				"provider":      "AWS",
				"resource_type": "k8s_pod",
				"cpu_request":   0.20, // Tiny — Tetris bins these perfectly
				"k8s_node_host": hostID.String(),
				"cost":          0.0,
			})
		}
	}

	// ── 6. Scale Filler (Multi-Cloud Background Noise) ───────────────────────
	// Fill the graph to nodeCount with multi-cloud compute nodes from three
	// regions to give the WebGPU topology graph visual density.
	currentNodes := g.Store.NodeCount()
	remaining := nodeCount - currentNodes

	regions := []string{"us-east-1", "europe-west3", "asia-northeast1"}
	providers := []string{"AWS", "GCP", "Azure"}

	for i := 0; i < remaining; i++ {
		prov := providers[rng.Intn(len(providers))]
		reg := regions[rng.Intn(len(regions))]
		id := crn.CRN{
			Provider: prov, Service: "compute", Region: reg,
			Account: "000000000", Type: "instance",
			ID: fmt.Sprintf("filler-%s-%08d", prov, i),
		}
		g.AddNode(id, map[string]interface{}{
			"provider":      prov,
			"region":        reg,
			"resource_type": "compute_instance",
			"cost":          float64(rng.Intn(100) + 10),
		})
	}

	fmt.Printf("[Chaos] Flight Simulator initialized: %d multi-cloud nodes loaded.\n", g.Store.NodeCount())
	fmt.Printf("[Chaos] Lethal payloads injected (Sovereign PII, Terraform ASTs, HMM Spot Risk).\n")
}
