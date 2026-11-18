package core

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"
)

func TestExecutablePlanBindsReviewedOperationAndSnapshotState(t *testing.T) {
	input := fixture()
	input.State = Complete
	snapshot, err := Ingest(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	profile := Profile{ID: "reviewed", Version: "2", Rules: []Rule{{
		ID: "idle", Version: "1", Property: "state", Equals: json.RawMessage(`"idle"`),
		Category: "waste", Severity: "medium", Title: "Idle",
		Action: &CandidateAction{Kind: "quarantine", Precondition: "unchanged", RollbackKind: "restore",
			Execution: &ExecutionContract{AdapterID: "lab-executor", Operation: "quarantine", Version: "v1",
				Parameters: json.RawMessage(`{"reason":"idle"}`), CompensationKind: "restore"}},
	}}}
	analysis, err := Analyze(context.Background(), snapshot, profile, nil)
	if err != nil {
		t.Fatal(err)
	}
	selected := []string{analysis.Findings[0].ID}
	v1, err := CompilePlan(context.Background(), "org-a", snapshot, analysis, selected)
	if err != nil || v1.SchemaVersion != SchemaVersion || v1.Actions[0].Execution != nil {
		t.Fatalf("review plan changed: %+v, %v", v1, err)
	}
	v2, err := CompileExecutablePlan(context.Background(), "org-a", snapshot, analysis, selected)
	if err != nil || v2.SchemaVersion != ExecutablePlanSchemaVersion || v2.Actions[0].Execution == nil {
		t.Fatalf("executable plan: %+v, %v", v2, err)
	}
	properties := map[string]json.RawMessage{}
	for _, resource := range snapshot.Resources {
		properties[resource.CRN] = resource.Properties
	}
	want, _ := digest(properties[v2.Actions[0].CRN])
	if v2.Actions[0].Execution.ObservationDigest != want || v2.Digest == v1.Digest {
		t.Fatalf("execution state not bound: %+v", v2.Actions[0].Execution)
	}
	if _, err := VerifyOutcome(context.Background(), v2, snapshot, analysis, snapshot, analysis); err != nil {
		t.Fatalf("v2 verification rejected: %v", err)
	}
	payload, _ := json.Marshal(v2)
	var value any
	_ = json.Unmarshal(payload, &value)
	canonical, _ := json.Marshal(value)
	now := time.Now().UTC().Truncate(time.Second)
	attestation := PlanAttestation{Schema: "cloudslash.plan/v2", OrganizationID: "org-a", PlanID: "plan-a",
		SnapshotID: "snapshot-a", SnapshotDigest: snapshot.Digest, AnalysisDigest: analysis.Digest,
		PlanDigest: v2.Digest, PlanPayloadDigest: sha256Digest(canonical), CoreVersion: v2.CoreVersion,
		ExpiresAt: now.Add(time.Hour)}
	pub, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	attestationJSON, _ := json.Marshal(attestation)
	raw, _ := json.Marshal(SignedPlan{Plan: payload, Attestation: attestation,
		Signature: hex.EncodeToString(ed25519.Sign(private, attestationJSON))})
	if verified, err := VerifySignedPlan(raw, pub, "org-a", "plan-a", now); err != nil || verified.Digest != v2.Digest {
		t.Fatalf("signed v2 rejected: %+v, %v", verified, err)
	}
	attestation.Schema = "cloudslash.plan/v1"
	attestationJSON, _ = json.Marshal(attestation)
	wrongSchema, _ := json.Marshal(SignedPlan{Plan: payload, Attestation: attestation,
		Signature: hex.EncodeToString(ed25519.Sign(private, attestationJSON))})
	if _, err := VerifySignedPlan(wrongSchema, pub, "org-a", "plan-a", now); err == nil {
		t.Fatal("v2 payload accepted under v1 attestation")
	}
}

func TestExecutablePlanRequiresContractOnEverySelectedFinding(t *testing.T) {
	input := fixture()
	input.State = Complete
	snapshot, err := Ingest(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	profile := Profile{ID: "reviewed", Version: "1", Rules: []Rule{{
		ID: "idle", Version: "1", Property: "state", Equals: json.RawMessage(`"idle"`),
		Category: "waste", Severity: "medium", Title: "Idle",
		Action: &CandidateAction{Kind: "quarantine", Precondition: "unchanged", RollbackKind: "restore"},
	}}}
	analysis, err := Analyze(context.Background(), snapshot, profile, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CompileExecutablePlan(context.Background(), "org-a", snapshot, analysis,
		[]string{analysis.Findings[0].ID}); err == nil {
		t.Fatal("text-only rollback was promoted to executable plan")
	}
	profile.Rules[0].Action.Execution = &ExecutionContract{AdapterID: "lab-executor", Operation: "quarantine", Version: "v1",
		Parameters: json.RawMessage(`"not an object"`), CompensationKind: "restore"}
	if _, err := Analyze(context.Background(), snapshot, profile, nil); err == nil {
		t.Fatal("invalid execution parameters accepted")
	}
}
