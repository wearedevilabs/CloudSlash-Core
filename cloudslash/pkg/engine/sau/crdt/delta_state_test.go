// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package crdt_test

import (
	"testing"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/crdt"
)

func TestCRDTMerge_ConflictFree(t *testing.T) {
	base := crdt.NewDeltaState("crn:devi:aws:us-east-1:ec2:instance:123:i-abc")
	stateA := base.Clone()
	stateB := base.Clone()

	stateA.Apply(crdt.Delta{Field: "status", Value: "quarantined", TS: 100})
	stateB.Apply(crdt.Delta{Field: "status", Value: "active", TS: 99}) // older; must lose

	merged := stateA.Merge(stateB) // LWW: stateA wins (higher TS)
	if merged.Get("status") != "quarantined" {
		t.Fatalf("CRDT merge conflict: expected quarantined, got %v", merged.Get("status"))
	}
}

func TestCRDTMerge_Idempotent(t *testing.T) {
	s := crdt.NewDeltaState("crn:devi:aws:us-east-1:ec2:instance:123:i-abc")
	s.Apply(crdt.Delta{Field: "status", Value: "active", TS: 50})
	// merge(A, merge(A, B)) == merge(A, B)
	merged1 := s.Merge(s)
	merged2 := merged1.Merge(s)
	if merged1.Get("status") != merged2.Get("status") {
		t.Fatalf("CRDT merge not idempotent")
	}
}

func TestCRDTMerge_Commutative(t *testing.T) {
	a := crdt.NewDeltaState("crn:devi:aws:us-east-1:ec2:instance:123:i-abc")
	b := crdt.NewDeltaState("crn:devi:aws:us-east-1:ec2:instance:123:i-abc")
	a.Apply(crdt.Delta{Field: "phase", Value: "quarantined", TS: 200})
	b.Apply(crdt.Delta{Field: "phase", Value: "active", TS: 100})

	ab := a.Merge(b)
	ba := b.Merge(a)
	if ab.Get("phase") != ba.Get("phase") {
		t.Fatalf("CRDT merge not commutative: ab=%v ba=%v", ab.Get("phase"), ba.Get("phase"))
	}
}

func TestApply_OlderTimestampRejected(t *testing.T) {
	s := crdt.NewDeltaState("crn:devi:aws:us-east-1:ec2:instance:123:i-abc")
	s.Apply(crdt.Delta{Field: "cost", Value: 100.0, TS: 500})
	s.Apply(crdt.Delta{Field: "cost", Value: 999.0, TS: 1}) // older; must be rejected
	if s.Get("cost") != 100.0 {
		t.Fatalf("older delta must not overwrite: got %v", s.Get("cost"))
	}
}

// Benchmarks for CRDT operations

func BenchmarkDeltaStateApply(b *testing.B) {
	s := crdt.NewDeltaState("crn:devi:aws:us-east-1:ec2:instance:123:i-abc")
	now := time.Now().UnixNano()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.Apply(crdt.Delta{
			Field: "test_field",
			Value: "test_value",
			TS:    now + int64(i),
		})
	}
}

func BenchmarkDeltaStateGet(b *testing.B) {
	s := crdt.NewDeltaState("crn:devi:aws:us-east-1:ec2:instance:123:i-abc")
	now := time.Now().UnixNano()
	s.Apply(crdt.Delta{
		Field: "test_field",
		Value: "test_value",
		TS:    now,
	})
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = s.Get("test_field")
	}
}

func BenchmarkDeltaStateMerge(b *testing.B) {
	now := time.Now().UnixNano()

	// Create baseline states
	baseA := crdt.NewDeltaState("crn:devi:aws:us-east-1:ec2:instance:123:i-abc")
	baseB := crdt.NewDeltaState("crn:devi:aws:us-east-1:ec2:instance:123:i-abc")

	// Add some data to both states
	for i := 0; i < 10; i++ {
		baseA.Apply(crdt.Delta{
			Field: "field_a_" + string(rune(i)),
			Value: "value_a_" + string(rune(i)),
			TS:    now + int64(i),
		})

		baseB.Apply(crdt.Delta{
			Field: "field_b_" + string(rune(i)),
			Value: "value_b_" + string(rune(i)),
			TS:    now + int64(i),
		})
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		// Clone states for each iteration to prevent interference
		stateA := baseA.Clone()
		stateB := baseB.Clone()
		_ = stateA.Merge(stateB)
	}
}

func BenchmarkDeltaStateClone(b *testing.B) {
	now := time.Now().UnixNano()
	s := crdt.NewDeltaState("crn:devi:aws:us-east-1:ec2:instance:123:i-abc")

	// Add some data to the state
	for i := 0; i < 10; i++ {
		s.Apply(crdt.Delta{
			Field: "field_" + string(rune(i)),
			Value: "value_" + string(rune(i)),
			TS:    now + int64(i),
		})
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = s.Clone()
	}
}
