package core

import (
	"context"
	"testing"
)

func TestIncompleteBaselineCannotProveAdditions(t *testing.T) {
	ctx := context.Background()
	input := fixture()
	input.State = Complete
	after, err := Ingest(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	input.State = Partial
	input.Resources = input.Resources[:1]
	input.Relationships = nil
	before, err := Ingest(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	comparison, err := Compare(ctx, before, after)
	if err != nil {
		t.Fatal(err)
	}
	if comparison.State != Partial || comparison.Reason != "baseline_incomplete" {
		t.Fatalf("lost incomplete baseline: %+v", comparison)
	}
	for _, item := range comparison.Changes {
		if item.Kind == "added" {
			t.Fatal("incomplete baseline proved addition")
		}
	}
	for _, item := range comparison.Relationships {
		if item.Change == "added" {
			t.Fatal("incomplete baseline proved relationship addition")
		}
	}
}
