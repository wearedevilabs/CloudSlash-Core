package worker

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/DrSkyle/cloudslash/v2/pkg/core"
)

type planStoreFixture struct {
	snapshot core.Snapshot
	analysis core.Analysis
	orgID    string
	result   error
}

func (f planStoreFixture) LoadAnalysis(_ context.Context, orgID, _ string) (core.Snapshot, core.Analysis, error) {
	if f.result != nil || orgID != f.orgID {
		return core.Snapshot{}, core.Analysis{}, errors.New("secret database detail")
	}
	return f.snapshot, f.analysis, nil
}

func TestRunPlanBindsOrganizationAndPersistedDigests(t *testing.T) {
	id := "crn:devi:custom::svc:item::one"
	snapshot, err := core.Ingest(context.Background(), core.Envelope{
		State:      core.Complete,
		Provenance: core.Provenance{PluginID: "p", PluginVersion: "1", Capability: "inventory"},
		Resources:  []core.Resource{{CRN: id, Properties: json.RawMessage(`{"state":"idle"}`)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	analysis, err := core.Analyze(context.Background(), snapshot, core.Profile{
		ID: "reviewed", Version: "1", Rules: []core.Rule{{
			ID: "idle", Version: "1", Property: "state", Equals: json.RawMessage(`"idle"`),
			Category: "waste", Severity: "medium", Title: "Idle",
			Action: &core.CandidateAction{Kind: "quarantine", Precondition: "unchanged", RollbackKind: "restore"},
		}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	store := planStoreFixture{snapshot: snapshot, analysis: analysis, orgID: "org-a"}
	command := PlanCommand{OrganizationID: "org-a", SnapshotID: "snap-a", SnapshotDigest: snapshot.Digest,
		AnalysisDigest: analysis.Digest, FindingIDs: []string{analysis.Findings[0].ID}}
	plan, err := RunPlan(context.Background(), command, store)
	if err != nil || len(plan.Actions) != 1 || plan.OrganizationID != "org-a" {
		t.Fatalf("plan compilation: %+v, %v", plan, err)
	}
	command.OrganizationID = "org-b"
	if _, err := RunPlan(context.Background(), command, store); !errors.Is(err, ErrPlanSourceUnavailable) {
		t.Fatalf("cross-org source leaked: %v", err)
	}
	command.OrganizationID = "org-a"
	command.AnalysisDigest = "sha256:changed"
	if _, err := RunPlan(context.Background(), command, store); err == nil {
		t.Fatal("accepted changed analysis digest")
	}
	command.AnalysisDigest = analysis.Digest
	store.analysis.Findings[0].Action.Kind = "delete"
	if _, err := RunPlan(context.Background(), command, store); err == nil {
		t.Fatal("accepted modified persisted action")
	}
}
