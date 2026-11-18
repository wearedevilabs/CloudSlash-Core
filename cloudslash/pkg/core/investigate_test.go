package core

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func investigationFixture(t *testing.T) Query {
	t.Helper()
	input := fixture()
	third := "crn:devi:ci:local:pipeline:job:sample:deploy"
	input.Resources = append(input.Resources, Resource{CRN: third, Properties: json.RawMessage(`{"state":"idle"}`), Evidence: []string{"ev-a"}})
	input.Relationships = append(input.Relationships,
		Relationship{SourceCRN: input.Resources[0].CRN, TargetCRN: third, Kind: "deployed-by"},
		Relationship{SourceCRN: third, TargetCRN: input.Resources[1].CRN, Kind: "observes"})
	s, err := Ingest(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	a, err := Analyze(context.Background(), s, Profile{ID: "investigation", Version: "1", Rules: []Rule{{ID: "idle", Version: "1", Property: "state", Equals: json.RawMessage(`"idle"`), Category: "operational", Severity: "medium", Title: "Idle", RequiresEvidence: true}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return Query{Snapshot: s, Analysis: a}
}

func TestInvestigationRecordedGraphAndOwnedEvidence(t *testing.T) {
	q := investigationFixture(t)
	root := q.Snapshot.Resources[0].CRN
	view, err := q.Investigate(context.Background(), root, 2, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Resources) != 3 || len(view.Relationships) != 3 || len(view.Findings) != 3 || len(view.Evidence) != 2 || view.State != Partial || view.Boundary || view.LimitReached {
		t.Fatalf("unexpected graph: %+v", view)
	}
	replay, err := q.Investigate(context.Background(), root, 2, 100)
	if err != nil || !reflect.DeepEqual(view, replay) {
		t.Fatal("non-deterministic investigation")
	}
	view.Resources[0].Properties[0] = 'x'
	view.Findings[0].Evidence[0] = "mutated"
	view.Evidence[0].Source = "mutated"
	again, err := q.Investigate(context.Background(), root, 2, 100)
	if err != nil || !reflect.DeepEqual(replay, again) {
		t.Fatal("view mutated source")
	}
}

func TestInvestigationBoundsAndInvalidInputs(t *testing.T) {
	q := investigationFixture(t)
	root := q.Snapshot.Resources[0].CRN
	for _, tc := range []struct {
		hops, limit, count int
		boundary, limited  bool
	}{{0, 100, 1, true, false}, {2, 2, 2, true, true}, {4, 100, 3, false, false}} {
		got, err := q.Investigate(context.Background(), root, tc.hops, tc.limit)
		if err != nil || len(got.Resources) != tc.count || got.Boundary != tc.boundary || got.LimitReached != tc.limited {
			t.Fatalf("bounds %+v: %+v %v", tc, got, err)
		}
	}
	for _, tc := range []struct {
		root        string
		hops, limit int
	}{{root, -1, 1}, {root, 5, 1}, {root, 1, 0}, {root, 1, 501}, {"missing", 1, 100}} {
		if _, err := q.Investigate(context.Background(), tc.root, tc.hops, tc.limit); err == nil {
			t.Fatalf("accepted %+v", tc)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := q.Investigate(ctx, root, 1, 100); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
	q.Analysis.InputDigest = "wrong"
	if _, err := q.Investigate(context.Background(), root, 1, 100); err == nil {
		t.Fatal("accepted wrong analysis")
	}
}
