// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package rosetta_test

import (
	"testing"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/rosetta"
)

func TestSSAVersioning(t *testing.T) {
	r := rosetta.NewSSAResource("aws_instance.web", 1024.0)
	r.RecordCostMutation(50.0, "added_ebs_volume")
	r.RecordCostMutation(25.0, "resized_instance")

	if len(r.Versions) != 3 { // v0 + 2 mutations
		t.Fatalf("expected 3 SSA versions, got %d", len(r.Versions))
	}
	if r.CurrentCost() != 1099.0 { // 1024 + 50 + 25
		t.Fatalf("expected cost 1099.0, got %f", r.CurrentCost())
	}
}

func TestSSA_Immutability(t *testing.T) {
	r := rosetta.NewSSAResource("aws_rds.main", 200.0)
	before := r.CurrentCost()
	r.RecordCostMutation(-50.0, "downscaled")
	after := r.CurrentCost()

	if before == after {
		t.Fatal("cost must change after mutation")
	}
	// v0 must remain unchanged
	if r.Versions[0].Delta != 200.0 {
		t.Fatalf("v0 must be immutable, got delta=%f", r.Versions[0].Delta)
	}
}
