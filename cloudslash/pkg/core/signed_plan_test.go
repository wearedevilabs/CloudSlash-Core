package core

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestVerifySignedPlanBindsOrganizationPayloadAndExpiry(t *testing.T) {
	input := fixture()
	input.State = Complete
	snapshot, err := Ingest(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	analysis, err := Analyze(context.Background(), snapshot, Profile{ID: "reviewed", Version: "1", Rules: []Rule{{
		ID: "idle", Version: "1", Property: "state", Equals: json.RawMessage(`"idle"`),
		Category: "waste", Severity: "medium", Title: "Idle",
		Action: &CandidateAction{Kind: "quarantine", Precondition: "unchanged", RollbackKind: "restore"},
	}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := CompilePlan(context.Background(), "org-a", snapshot, analysis, []string{analysis.Findings[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	planJSON, _ := json.Marshal(plan)
	var value any
	_ = json.Unmarshal(planJSON, &value)
	canonical, _ := json.Marshal(value)
	now := time.Now().UTC().Truncate(time.Second)
	a := PlanAttestation{Schema: "cloudslash.plan/v1", OrganizationID: "org-a", PlanID: "plan-a",
		SnapshotID: "snapshot-a", SnapshotDigest: snapshot.Digest, AnalysisDigest: analysis.Digest,
		PlanDigest: plan.Digest, PlanPayloadDigest: sha256Digest(canonical), CoreVersion: plan.CoreVersion,
		ExpiresAt: now.Add(time.Hour)}
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	attestationJSON, _ := json.Marshal(a)
	envelope := SignedPlan{Plan: planJSON, Attestation: a,
		Signature: hex.EncodeToString(ed25519.Sign(key, attestationJSON))}
	raw, _ := json.Marshal(envelope)
	verified, err := VerifySignedPlan(raw, pub, "org-a", "plan-a", now)
	if err != nil || verified.Digest != plan.Digest {
		t.Fatalf("valid signed plan: %v", err)
	}
	if _, err := VerifySignedPlan(raw, pub, "org-b", "plan-a", now); err == nil {
		t.Fatal("accepted another organization")
	}
	if _, err := VerifySignedPlan(raw, pub, "org-a", "plan-b", now); err == nil {
		t.Fatal("accepted another plan ID")
	}
	if _, err := VerifySignedPlan(raw, pub, "org-a", "plan-a", now.Add(2*time.Hour)); err == nil {
		t.Fatal("accepted expired plan")
	}
	tampered := strings.Replace(string(raw), "quarantine", "delete", 1)
	if _, err := VerifySignedPlan([]byte(tampered), pub, "org-a", "plan-a", now); err == nil {
		t.Fatal("accepted modified action")
	}
}

func TestSignCompiledPlanRequiresReproducibleSource(t *testing.T) {
	input := fixture()
	input.State = Complete
	snapshot, err := Ingest(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	analysis, err := Analyze(context.Background(), snapshot, Profile{ID: "local", Version: "1", Rules: []Rule{{
		ID: "idle", Version: "1", Property: "state", Equals: json.RawMessage(`"idle"`),
		Category: "waste", Severity: "medium", Title: "Idle",
		Action: &CandidateAction{Kind: "quarantine", Precondition: "unchanged", RollbackKind: "restore"},
	}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := CompilePlan(context.Background(), "local-test", snapshot, analysis, []string{analysis.Findings[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	pub, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	raw, err := SignCompiledPlan(context.Background(), plan, snapshot, analysis, "plan-a", snapshot.Digest,
		now, now.Add(time.Hour), private)
	if err != nil {
		t.Fatal(err)
	}
	if verified, err := VerifySignedPlan(raw, pub, "local-test", "plan-a", now); err != nil || verified.Digest != plan.Digest {
		t.Fatalf("signed local plan failed verification: %+v, %v", verified, err)
	}
	plan.Actions[0].Kind = "delete"
	if _, err := SignCompiledPlan(context.Background(), plan, snapshot, analysis, "plan-a", snapshot.Digest,
		now, now.Add(time.Hour), private); err == nil {
		t.Fatal("signed a plan modified after compilation")
	}
}
