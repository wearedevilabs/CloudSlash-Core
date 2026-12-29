// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package terraform

import (
	"strings"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

func TestAnalyze_ModuleAwareness(t *testing.T) {
	// 1. Setup Mock Zombies (from "Scan")
	zombies := []*graph.Node{
		{CRN: crn.CRN{ID: "i-zombie-1"}, IsWaste: true},   // Belongs to Module A
		{CRN: crn.CRN{ID: "i-zombie-2"}, IsWaste: true},   // Belongs to Module A
		{CRN: crn.CRN{ID: "vol-zombie-3"}, IsWaste: true}, // Belongs to Module B (Partial)
	}

	// Convert to Unused Map
	unusedMap := make(map[string]bool)
	for _, z := range zombies {
		unusedMap[z.CRN.ID] = true
	}

	// 2. Setup Mock Terraform State
	// Module A: "payments" (2 instances, both zombies) -> Should recommend module deletion
	// Module B: "shared" (2 instances, 1 zombie, 1 safe) -> Should recommend resource deletion
	mockStateJSON := `{
		"resources": [
			{
				"module": "module.payments",
				"type": "aws_instance",
				"name": "worker",
				"mode": "managed",
				"instances": [
					{"attributes": {"id": "i-zombie-1"}},
					{"attributes": {"id": "i-zombie-2"}}
				]
			},
			{
				"module": "module.shared",
				"type": "aws_ebs_volume",
				"name": "data",
				"mode": "managed",
				"instances": [
					{"attributes": {"id": "vol-zombie-3"}},
					{"attributes": {"id": "vol-safe-4"}}
				]
			}
		]
	}`

	reader := strings.NewReader(mockStateJSON)

	// 3. Run Analysis
	report, err := AnalyzeStream(reader, unusedMap)
	if err != nil {
		t.Fatalf("AnalyzeStream failed: %v", err)
	}

	// 4. Verify Verdict

	// Expect Module A to be in ModulesToDelete
	foundMod := false
	for _, m := range report.ModulesToDelete {
		if m == "module.payments" {
			foundMod = true
			break
		}
	}
	if !foundMod {
		t.Errorf("Expected 'module.payments' to be marked for full deletion, but it wasn't. Modules: %v", report.ModulesToDelete)
	}

	// Expect Module B resource to be in ResourcesToDelete
	foundRes := false
	expectedResAddr := "module.shared.aws_ebs_volume.data[0]"
	for _, r := range report.ResourcesToDelete {
		if r == expectedResAddr {
			foundRes = true
			break
		}
	}
	if !foundRes {
		t.Errorf("Expected '%s' to be marked for resource deletion, but it wasn't. Resources: %v", expectedResAddr, report.ResourcesToDelete)
	}

	// Ensure Module B itself is NOT deleted
	for _, m := range report.ModulesToDelete {
		if m == "module.shared" {
			t.Errorf("DANGER: 'module.shared' was marked for full deletion despite having safe resources!")
		}
	}

	// Check Total Zombies
	if report.TotalUnused != 3 {
		t.Errorf("Expected 3 zombies found, got %d", report.TotalUnused)
	}
}
