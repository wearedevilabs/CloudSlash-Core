// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package engine

import (
	"strings"
	"testing"

	"github.com/DrSkyle/cloudslash-plugin-sdk/shared/crn"
	pb "github.com/DrSkyle/cloudslash-plugin-sdk/shared/proto"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/DrSkyle/cloudslash/v2/pkg/resource"
)

func TestPluginFindingIngestionAndReporting(t *testing.T) {
	g := graph.NewGraph()

	rdsCRN, err := crn.Parse("crn:devi:aws:us-east-1:123456789012:rds:db-instance:prod-db")
	if err != nil {
		t.Fatal(err)
	}
	ebsCRN, err := crn.Parse("crn:devi:aws:us-east-1:123456789012:ec2:volume:vol-idle")
	if err != nil {
		t.Fatal(err)
	}

	g.Mu.Lock()
	g.Store.AddNode(&graph.Node{
		CRN:        rdsCRN,
		Cost:       240.0,
		Properties: map[string]interface{}{"name": "prod-db", "Traits": []interface{}{"trait:database"}},
		Traits:     extractTraitsFromProps(map[string]interface{}{"Traits": []interface{}{"trait:database"}}),
	})
	g.Store.AddNode(&graph.Node{
		CRN:        ebsCRN,
		Cost:       50.0,
		Properties: map[string]interface{}{"name": "vol-idle", "State": "available"},
		Traits:     extractTraitsFromProps(map[string]interface{}{"traits": []string{"trait:storage"}}),
	})
	g.Mu.Unlock()

	// Security finding (IsWaste == false) MUST NOT be dropped!
	applyPluginFinding(g, rdsCRN, &pb.Finding{
		Crn:             rdsCRN.String(),
		IsWaste:         false,
		RiskScore:       90,
		Reason:          "RDS database is marked PubliclyAccessible=true",
		SuggestedAction: "review",
	})

	// Waste finding (IsWaste == true) with savings & action
	applyPluginFinding(g, ebsCRN, &pb.Finding{
		Crn:                 ebsCRN.String(),
		IsWaste:             true,
		RiskScore:           80,
		Reason:              "Unattached gp2 EBS volume (500 GiB)",
		SuggestedAction:     "delete",
		ProjectedSavingsUsd: 50.0,
	})

	report := BuildReport(g, "us-east-1", "critical")
	if report.Summary.NodeCount != 2 {
		t.Fatalf("expected 2 nodes, got %d", report.Summary.NodeCount)
	}
	if report.Summary.WasteCount != 1 {
		t.Fatalf("expected 1 waste node, got %d", report.Summary.WasteCount)
	}
	if report.Summary.FindingCount != 2 {
		t.Fatalf("expected 2 findings (1 waste + 1 security), got %d", report.Summary.FindingCount)
	}
	if report.Summary.CriticalCount != 2 {
		t.Fatalf("expected 2 critical findings, got %d", report.Summary.CriticalCount)
	}
	if report.Summary.PassedGate {
		t.Fatalf("expected PassedGate=false when critical findings exist")
	}

	byCRN := map[string]Finding{}
	for _, f := range report.Findings {
		byCRN[f.CRN] = f
	}
	if byCRN[rdsCRN.String()].Category != "security" {
		t.Errorf("expected security category for RDS, got %q", byCRN[rdsCRN.String()].Category)
	}
	if !strings.Contains(byCRN[rdsCRN.String()].Message, "PubliclyAccessible") {
		t.Errorf("expected RDS finding message preserved, got %q", byCRN[rdsCRN.String()].Message)
	}
	if byCRN[ebsCRN.String()].SuggestedAction != "delete" {
		t.Errorf("expected suggested_action=delete for EBS, got %q", byCRN[ebsCRN.String()].SuggestedAction)
	}

	// Canonical CRN type resolution for formal verification
	if c, ok := resource.CanonicalType("aws", "ec2/internet-gateway"); !ok || c != resource.InternetGateway {
		t.Fatalf("expected canonical InternetGateway for ec2/internet-gateway, got %q (%v)", c, ok)
	}
	if c, ok := resource.CanonicalType("aws", "rds/db-instance"); !ok || c != resource.ManagedDatabase {
		t.Fatalf("expected canonical ManagedDatabase for rds/db-instance, got %q (%v)", c, ok)
	}
}
