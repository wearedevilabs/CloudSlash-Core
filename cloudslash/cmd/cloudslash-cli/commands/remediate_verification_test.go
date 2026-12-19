package commands

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/auth"
	"github.com/DrSkyle/cloudslash/v2/pkg/core"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/remediation"
)

func TestFetchPlanVerificationKeyAndVerifyPlan(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/keys/signing" {
			t.Errorf("unexpected key path %q", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]string{
			"algorithm": "ed25519", "public_key": hex.EncodeToString(pub),
		})
	}))
	defer server.Close()
	t.Setenv("CLOUDSLASH_PLAN_PUBLIC_KEY", "")
	key, err := fetchPlanVerificationKey(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	plan := remediation.Plan{Actions: []remediation.Action{{CRN: "crn:devi:aws:us-east-1:ec2:instance:123:i-1", Action: "stop"}}}
	actions, err := json.Marshal(plan.Actions)
	if err != nil {
		t.Fatal(err)
	}
	plan.Signature = hex.EncodeToString(ed25519.Sign(priv, actions))
	if err := plan.VerifySignature(key); err != nil {
		t.Fatal(err)
	}
	plan.Actions[0].Action = "delete"
	if err := plan.VerifySignature(key); err == nil {
		t.Fatal("tampered remediation action was accepted")
	}
}

func TestCLIReviewsSignedCorePlanAndKeepsExecutionClosed(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	if err := auth.SaveToken(auth.AuthToken{AccessToken: "test", OrgID: "org-a", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLOUDSLASH_PLAN_PUBLIC_KEY", hex.EncodeToString(pub))
	snapshot, err := core.Ingest(t.Context(), core.Envelope{
		State: core.Complete, Provenance: core.Provenance{PluginID: "custom", PluginVersion: "1", Capability: "read"},
		Resources: []core.Resource{{CRN: "crn:devi:custom::svc:item::one", Properties: json.RawMessage(`{"state":"idle"}`)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	analysis, err := core.Analyze(t.Context(), snapshot, core.Profile{ID: "reviewed", Version: "1", Rules: []core.Rule{{
		ID: "idle", Version: "1", Property: "state", Equals: json.RawMessage(`"idle"`),
		Category: "waste", Severity: "medium", Title: "Idle",
		Action: &core.CandidateAction{Kind: "quarantine", Precondition: "unchanged", RollbackKind: "restore"},
	}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := core.CompilePlan(t.Context(), "org-a", snapshot, analysis, []string{analysis.Findings[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	planJSON, _ := json.Marshal(plan)
	var value any
	_ = json.Unmarshal(planJSON, &value)
	canonical, _ := json.Marshal(value)
	sum := sha256.Sum256(canonical)
	a := core.PlanAttestation{Schema: "cloudslash.plan/v1", OrganizationID: "org-a", PlanID: "plan-a",
		SnapshotID: "snapshot-a", SnapshotDigest: snapshot.Digest, AnalysisDigest: analysis.Digest,
		PlanDigest: plan.Digest, PlanPayloadDigest: "sha256:" + hex.EncodeToString(sum[:]), CoreVersion: plan.CoreVersion,
		ExpiresAt: time.Now().UTC().Add(time.Hour).Truncate(time.Second)}
	attestationJSON, _ := json.Marshal(a)
	envelope, _ := json.Marshal(core.SignedPlan{Plan: planJSON, Attestation: a,
		Signature: hex.EncodeToString(ed25519.Sign(key, attestationJSON))})
	path := filepath.Join(t.TempDir(), "plan.json")
	if err := os.WriteFile(path, envelope, 0o600); err != nil {
		t.Fatal(err)
	}
	oldFile, oldPlanID, oldDryRun, oldAuto := remediateFile, remediatePlanID, remediateDryRun, remediateAuto
	t.Cleanup(func() {
		remediateFile, remediatePlanID, remediateDryRun, remediateAuto = oldFile, oldPlanID, oldDryRun, oldAuto
	})
	remediateFile, remediatePlanID, remediateDryRun, remediateAuto = path, "", true, false
	if err := runRemediate(nil, nil); err != nil {
		t.Fatalf("signed plan review: %v", err)
	}
	remediateDryRun = false
	if err := runRemediate(nil, nil); err == nil || !strings.Contains(err.Error(), "S.A.U.") {
		t.Fatalf("signed plan execution was not closed: %v", err)
	}
}

func TestFetchPlanVerificationKeyRejectsUntrustedHTTP(t *testing.T) {
	t.Setenv("CLOUDSLASH_PLAN_PUBLIC_KEY", "")
	if _, err := fetchPlanVerificationKey("http://api.example.com"); err == nil {
		t.Fatal("remote plaintext HTTP was accepted for plan key retrieval")
	}
}

func TestPostRemediateAuditReportsRejection(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/plans/plan-1/audit" {
			t.Errorf("unexpected audit path %q", r.URL.Path)
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	err := postRemediateAudit(server.URL, "plan-1", remediation.Action{CRN: "crn:devi:aws:us-east-1:ec2:instance:123:i-1", Action: "stop"}, "test")
	if err == nil || !strings.Contains(err.Error(), "HTTP 401") {
		t.Fatalf("expected audit rejection, got %v", err)
	}
}
