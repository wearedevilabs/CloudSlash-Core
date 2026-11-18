package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func fixture() Envelope {
	return Envelope{
		State:      Partial,
		Provenance: Provenance{PluginID: "fixture", PluginVersion: "1.0.0", Capability: "read"},
		Resources: []Resource{
			{CRN: "crn:devi:source-b::compute:instance::b", Properties: json.RawMessage(`{"state":"idle","cost":2}`), Evidence: []string{"ev-b"}},
			{CRN: "crn:devi:source-a:scope:compute:instance:acct:a", Properties: json.RawMessage(`{"cost":1,"state":"idle"}`), Evidence: []string{"ev-a"}},
		},
		Relationships: []Relationship{{SourceCRN: "crn:devi:source-a:scope:compute:instance:acct:a", TargetCRN: "crn:devi:source-b::compute:instance::b", Kind: "depends-on"}},
		Evidence:      []Evidence{{ID: "ev-b", Source: "plugin", Observation: json.RawMessage(`{"b":2,"a":1}`)}, {ID: "ev-a", Source: "plugin"}},
		Diagnostics:   []string{"partial scope"},
	}
}

func TestDeterministicReplay(t *testing.T) {
	input := fixture()
	first, err := Ingest(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	input.Resources[0], input.Resources[1] = input.Resources[1], input.Resources[0]
	input.Evidence[0], input.Evidence[1] = input.Evidence[1], input.Evidence[0]
	second, err := Ingest(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("snapshot replay changed: %s vs %s", first.Digest, second.Digest)
	}
	profile := Profile{ID: "default", Version: "1", Rules: []Rule{{ID: "idle", Version: "1", Property: "state", Equals: json.RawMessage(`"idle"`), Category: "waste", Severity: "medium", Title: "Idle resource", RequiresEvidence: true}}}
	a, err := Analyze(context.Background(), first, profile, map[string]string{"policy": "1"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := Analyze(context.Background(), second, profile, map[string]string{"policy": "1"})
	if err != nil {
		t.Fatal(err)
	}
	encodedA, _ := json.Marshal(a)
	encodedB, _ := json.Marshal(b)
	if !bytes.Equal(encodedA, encodedB) || len(a.Findings) != 2 || a.State != Partial {
		t.Fatalf("analysis replay changed: %s vs %s", encodedA, encodedB)
	}
}

func TestIngestRejectsBrokenGraph(t *testing.T) {
	input := fixture()
	input.Relationships[0].TargetCRN = "crn:devi:other::svc:type::missing"
	if _, err := Ingest(context.Background(), input); err == nil {
		t.Fatal("accepted dangling edge")
	}
	input = fixture()
	input.Resources[0].CRN += ":extra"
	if _, err := Ingest(context.Background(), input); err == nil {
		t.Fatal("accepted malformed CRN")
	}
	input = fixture()
	input.Resources[0].Evidence = []string{"unknown"}
	if _, err := Ingest(context.Background(), input); err == nil {
		t.Fatal("accepted missing evidence")
	}
	input = fixture()
	input.Resources[0].Properties = json.RawMessage(`null`)
	if _, err := Ingest(context.Background(), input); err == nil {
		t.Fatal("accepted non-object properties")
	}
	input = fixture()
	input.Resources[0].Properties = json.RawMessage(`{"api_key":"credential-value"}`)
	if _, err := Ingest(context.Background(), input); err == nil {
		t.Fatal("accepted a credential in resource properties")
	}
}

func TestCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Ingest(ctx, fixture()); !errors.Is(err, context.Canceled) {
		t.Fatalf("ingest: %v", err)
	}
	snapshot, err := Ingest(context.Background(), fixture())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Analyze(ctx, snapshot, Profile{}, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("analyze: %v", err)
	}
}

func TestCompareDoesNotClaimRemovalFromPartialScan(t *testing.T) {
	before, err := Ingest(context.Background(), fixture())
	if err != nil {
		t.Fatal(err)
	}
	partial := fixture()
	partial.Resources = partial.Resources[:1]
	partial.Relationships = nil
	after, err := Ingest(context.Background(), partial)
	if err != nil {
		t.Fatal(err)
	}
	comparison, err := Compare(context.Background(), before, after)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range comparison.Changes {
		if change.Kind == "removed" {
			t.Fatalf("partial scan claimed removal: %+v", change)
		}
	}
	partial.State = Complete
	complete, err := Ingest(context.Background(), partial)
	if err != nil {
		t.Fatal(err)
	}
	comparison, err = Compare(context.Background(), before, complete)
	if err != nil {
		t.Fatal(err)
	}
	removed := 0
	for _, change := range comparison.Changes {
		if change.Kind == "removed" {
			removed++
		}
	}
	if removed != 1 {
		t.Fatalf("removed = %d", removed)
	}
}

func TestPlanDerivesActionsFromFindings(t *testing.T) {
	input := fixture()
	input.State = Complete
	snapshot, err := Ingest(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	profile := Profile{ID: "reviewed", Version: "1", Rules: []Rule{{
		ID: "idle", Version: "1", Property: "state", Equals: json.RawMessage(`"idle"`),
		Category: "waste", Severity: "medium", Title: "Idle resource",
		Action: &CandidateAction{Kind: "quarantine", Precondition: "observed-state-unchanged", RollbackKind: "restore"},
	}}}
	analysis, err := Analyze(context.Background(), snapshot, profile, nil)
	if err != nil {
		t.Fatal(err)
	}
	selected := []string{analysis.Findings[1].ID, analysis.Findings[0].ID}
	plan, err := CompilePlan(context.Background(), "org-1", snapshot, analysis, selected)
	if err != nil {
		t.Fatal(err)
	}
	selected[0], selected[1] = selected[1], selected[0]
	replayed, err := CompilePlan(context.Background(), "org-1", snapshot, analysis, selected)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(plan, replayed) || len(plan.Actions) != 2 {
		t.Fatalf("unstable plan: %+v", plan)
	}
	if _, err := CompilePlan(context.Background(), "org-1", snapshot, analysis, []string{"browser-action"}); err == nil {
		t.Fatal("accepted browser-authored action")
	}
	partialInput := fixture()
	partialSnapshot, err := Ingest(context.Background(), partialInput)
	if err != nil {
		t.Fatal(err)
	}
	partialAnalysis, err := Analyze(context.Background(), partialSnapshot, profile, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CompilePlan(context.Background(), "org-1", partialSnapshot, partialAnalysis, []string{partialAnalysis.Findings[0].ID}); err == nil {
		t.Fatal("accepted an action from a partial scan")
	}
}

func TestPersistedInputsCannotBeModifiedBeforeAnalysisOrPlanning(t *testing.T) {
	input := fixture()
	input.State = Complete
	snapshot, err := Ingest(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	profile := Profile{ID: "verified", Version: "1", Rules: []Rule{{
		ID: "idle", Version: "1", Property: "state", Equals: json.RawMessage(`"idle"`),
		Category: "waste", Severity: "medium", Title: "Idle",
		Action: &CandidateAction{Kind: "quarantine", Precondition: "unchanged", RollbackKind: "restore"},
	}}}
	analysis, err := Analyze(context.Background(), snapshot, profile, nil)
	if err != nil {
		t.Fatal(err)
	}
	tamperedSnapshot := snapshot
	tamperedSnapshot.Resources = append([]Resource(nil), snapshot.Resources...)
	tamperedSnapshot.Resources[0].Properties = json.RawMessage(`{"state":"active"}`)
	if _, err := Analyze(context.Background(), tamperedSnapshot, profile, nil); err == nil {
		t.Fatal("analysis accepted a modified snapshot")
	}
	if _, err := Compare(context.Background(), snapshot, tamperedSnapshot); err == nil {
		t.Fatal("compare accepted a modified snapshot")
	}
	tamperedAnalysis := analysis
	tamperedAnalysis.Findings = append([]Finding(nil), analysis.Findings...)
	tamperedAnalysis.Findings[0].Action = &CandidateAction{Kind: "delete", Precondition: "unchanged", RollbackKind: "restore"}
	if _, err := CompilePlan(context.Background(), "org-1", snapshot, tamperedAnalysis, []string{analysis.Findings[0].ID}); err == nil {
		t.Fatal("plan accepted a modified action")
	}
	older := snapshot
	older.CoreVersion = "previous-core"
	older.Digest, err = digest(struct {
		SchemaVersion string
		CoreVersion   string
		State         State
		Provenance    Provenance
		Resources     []Resource
		Relationships []Relationship
		Evidence      []Evidence
		Diagnostics   []string
	}{older.SchemaVersion, older.CoreVersion, older.State, older.Provenance, older.Resources,
		older.Relationships, older.Evidence, older.Diagnostics})
	if err != nil || ValidateSnapshot(context.Background(), older) != nil {
		t.Fatalf("older version cannot be validated: %v", err)
	}
	query := Query{Snapshot: snapshot, Analysis: analysis}
	findings := query.FindingsFor(analysis.Findings[0].CRN)
	if len(findings) != 1 || findings[0].Action == nil {
		t.Fatal("query did not return finding")
	}
	findings[0].Action.Kind = "mutated"
	if analysis.Findings[0].Action.Kind == "mutated" {
		t.Fatal("query exposed mutable action")
	}
}
