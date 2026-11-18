package core

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
)

func outcomeFixture(t *testing.T, state State, resourceState string, source string) (Snapshot, Analysis) {
	t.Helper()
	resources := []Resource{}
	if resourceState != "" {
		properties, _ := json.Marshal(map[string]string{"state": resourceState})
		resources = append(resources, Resource{CRN: "crn:devi:custom::svc:item::one", Properties: properties})
	}
	snapshot, err := Ingest(context.Background(), Envelope{State: state,
		Provenance: Provenance{PluginID: source, PluginVersion: "1", Capability: "inventory", ConnectionID: "connection-a"},
		Resources:  resources})
	if err != nil {
		t.Fatal(err)
	}
	analysis, err := Analyze(context.Background(), snapshot, Profile{ID: "reviewed", Version: "1", Rules: []Rule{{
		ID: "idle", Version: "1", Property: "state", Equals: json.RawMessage(`"idle"`),
		Category: "waste", Severity: "medium", Title: "Idle resource",
		Action: &CandidateAction{Kind: "quarantine", Precondition: "unchanged", RollbackKind: "restore"},
	}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return snapshot, analysis
}

func TestVerifyOutcomeReportsObservedResolution(t *testing.T) {
	before, prior := outcomeFixture(t, Complete, "idle", "custom")
	after, current := outcomeFixture(t, Complete, "active", "custom")
	plan, err := CompilePlan(context.Background(), "org-a", before, prior, []string{prior.Findings[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	outcome, err := VerifyOutcome(context.Background(), plan, before, prior, after, current)
	if err != nil || outcome.State != OutcomeVerified || outcome.Findings == nil ||
		!reflect.DeepEqual(outcome.Findings.Resolved, []string{prior.Findings[0].ID}) ||
		len(outcome.Targets) != 1 || outcome.Targets[0].Change != "changed" || outcome.Digest == "" {
		t.Fatalf("unexpected verified outcome: %+v, %v", outcome, err)
	}
	replayed, err := VerifyOutcome(context.Background(), plan, before, prior, after, current)
	if err != nil || !reflect.DeepEqual(outcome, replayed) {
		t.Fatal("outcome replay changed")
	}
}

func TestVerifyOutcomeNeverClaimsRemovalFromPartialScan(t *testing.T) {
	before, prior := outcomeFixture(t, Complete, "idle", "custom")
	after, current := outcomeFixture(t, Partial, "", "custom")
	plan, err := CompilePlan(context.Background(), "org-a", before, prior, []string{prior.Findings[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	outcome, err := VerifyOutcome(context.Background(), plan, before, prior, after, current)
	if err != nil || outcome.State != OutcomeIncomplete || outcome.Findings != nil ||
		len(outcome.Targets) != 1 || outcome.Targets[0].Change != "unobserved" {
		t.Fatalf("partial scan overclaimed: %+v, %v", outcome, err)
	}
	for _, change := range outcome.Graph.Changes {
		if change.Kind == "removed" {
			t.Fatal("partial scan claimed removal")
		}
	}
}

func TestVerifyOutcomeRejectsUnboundPlanAndChangedSource(t *testing.T) {
	before, prior := outcomeFixture(t, Complete, "idle", "custom")
	after, current := outcomeFixture(t, Complete, "active", "different-source")
	plan, err := CompilePlan(context.Background(), "org-a", before, prior, []string{prior.Findings[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	outcome, err := VerifyOutcome(context.Background(), plan, before, prior, after, current)
	if err != nil || outcome.State != OutcomeIncomparable || outcome.Graph != nil || outcome.Findings != nil {
		t.Fatalf("changed source compared: %+v, %v", outcome, err)
	}
	comparison, err := Compare(context.Background(), before, after)
	if err != nil || comparison.State != Incomparable || comparison.Reason != "collection_scope_changed" ||
		len(comparison.Changes) != 0 || len(comparison.Relationships) != 0 {
		t.Fatalf("direct graph comparison did not mark changed source incomparable: %+v, %v", comparison, err)
	}
	plan.Actions[0].Kind = "delete"
	if _, err := VerifyOutcome(context.Background(), plan, before, prior, after, current); err == nil {
		t.Fatal("tampered plan accepted")
	}
}

func TestCompareSeparatesResourcePropertiesFromEvidenceAndTopology(t *testing.T) {
	provenance := Provenance{PluginID: "custom", PluginVersion: "1", Capability: "inventory"}
	left, right := "crn:devi:custom::svc:item::one", "crn:devi:custom::svc:item::two"
	input := Envelope{State: Complete, Provenance: provenance,
		Resources: []Resource{{CRN: left, Properties: json.RawMessage(`{"state":"active"}`), Evidence: []string{"old"}},
			{CRN: right, Properties: json.RawMessage(`{"state":"active"}`)}},
		Evidence:      []Evidence{{ID: "old", Source: "custom"}},
		Relationships: []Relationship{{SourceCRN: left, TargetCRN: right, Kind: "depends-on"}}}
	before, err := Ingest(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	input.Resources[0].Evidence = []string{"new"}
	input.Evidence = []Evidence{{ID: "new", Source: "custom"}}
	input.Relationships = nil
	after, err := Ingest(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	diff, err := Compare(context.Background(), before, after)
	if err != nil || diff.SchemaVersion != "2" || len(diff.Relationships) != 1 || diff.Relationships[0].Change != "removed" {
		t.Fatalf("topology diff: %+v, %v", diff, err)
	}
	for _, change := range diff.Changes {
		if change.Kind != "unchanged" || change.Before != change.After {
			t.Fatalf("evidence was reported as resource state change: %+v", change)
		}
	}
	input.State = Partial
	partial, err := Ingest(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	diff, err = Compare(context.Background(), before, partial)
	if err != nil || len(diff.Relationships) != 0 {
		t.Fatalf("partial verification claimed removed relationship: %+v, %v", diff, err)
	}
}

func TestVerifyOutcomeDoesNotClaimFindingResolutionAcrossProfiles(t *testing.T) {
	before, prior := outcomeFixture(t, Complete, "idle", "custom")
	after, _ := outcomeFixture(t, Complete, "active", "custom")
	otherProfile, err := Analyze(context.Background(), after, Profile{ID: "different-policy", Version: "1", Rules: []Rule{{
		ID: "active", Version: "1", Property: "state", Equals: json.RawMessage(`"active"`),
		Category: "risk", Severity: "low", Title: "Active resource",
	}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := CompilePlan(context.Background(), "org-a", before, prior, []string{prior.Findings[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	outcome, err := VerifyOutcome(context.Background(), plan, before, prior, after, otherProfile)
	if err != nil || outcome.State != OutcomeIncomparable || outcome.Reason != "analysis_profile_changed" ||
		outcome.Findings != nil || outcome.Graph == nil {
		t.Fatalf("profile change overclaimed findings: %+v, %v", outcome, err)
	}
}
