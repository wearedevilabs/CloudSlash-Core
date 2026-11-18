package planexec

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/core"
)

type testAdapter struct {
	id             string
	state          map[string]string
	order          []string
	failApply      int
	failCompensate int
	applyCount     int
	compCount      int
	driftOn        int
	missingProof   bool
	observations   map[string]int
}

const (
	changedDigest = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	proofDigest   = "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	driftDigest   = "sha256:dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
)

func (a *testAdapter) ID() string {
	if a.id != "" {
		return a.id
	}
	return "test-adapter"
}

func newAdapter() *testAdapter {
	return &testAdapter{state: map[string]string{}, observations: map[string]int{}}
}

func (a *testAdapter) Observe(_ context.Context, action core.PlanAction) (Observation, error) {
	a.observations[action.FindingID]++
	if a.driftOn > 0 && a.observations[action.FindingID] == a.driftOn {
		return Observation{Digest: driftDigest}, nil
	}
	if a.state[action.FindingID] == "" {
		return Observation{Digest: action.Execution.ObservationDigest}, nil
	}
	return Observation{Digest: a.state[action.FindingID]}, nil
}

func (a *testAdapter) Prepare(_ context.Context, action core.PlanAction, observation Observation) (Prepared, error) {
	proof := proofDigest
	if a.missingProof {
		proof = ""
	}
	return Prepared{BaselineDigest: observation.Digest, CompensationRef: action.FindingID, ProofDigest: proof}, nil
}

func (a *testAdapter) Apply(_ context.Context, action core.PlanAction, _ Prepared) error {
	a.applyCount++
	a.order = append(a.order, "apply:"+action.FindingID)
	a.state[action.FindingID] = changedDigest
	if a.applyCount == a.failApply {
		return errors.New("partial external mutation")
	}
	return nil
}

func (a *testAdapter) VerifyApplied(_ context.Context, action core.PlanAction, _ Prepared) error {
	if a.state[action.FindingID] != changedDigest {
		return errors.New("not changed")
	}
	return nil
}

func (a *testAdapter) Compensate(_ context.Context, action core.PlanAction, _ Prepared) error {
	a.compCount++
	a.order = append(a.order, "compensate:"+action.FindingID)
	if a.compCount == a.failCompensate {
		return errors.New("restore failed")
	}
	a.state[action.FindingID] = action.Execution.ObservationDigest
	return nil
}

type testAuthorizer struct{ err error }

func (a testAuthorizer) Authorize(_ context.Context, _ core.Plan, prepared []Prepared) error {
	if len(prepared) != 2 {
		return errors.New("expected whole plan")
	}
	return a.err
}

func signedFixture(t *testing.T) ([]byte, ed25519.PublicKey, core.Plan, time.Time) {
	t.Helper()
	return signedFixtureAt(t, time.Now().UTC().Truncate(time.Second))
}

func signedFixtureAt(t *testing.T, now time.Time) ([]byte, ed25519.PublicKey, core.Plan, time.Time) {
	t.Helper()
	input := core.Envelope{State: core.Complete, Provenance: core.Provenance{PluginID: "lab", PluginVersion: "1", Capability: "read"},
		Resources: []core.Resource{
			{CRN: "crn:devi:lab::records:item::one", Properties: json.RawMessage(`{"state":"idle"}`)},
			{CRN: "crn:devi:lab::records:item::two", Properties: json.RawMessage(`{"state":"idle"}`)},
		}}
	snapshot, err := core.Ingest(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	analysis, err := core.Analyze(context.Background(), snapshot, core.Profile{ID: "reviewed", Version: "1", Rules: []core.Rule{{
		ID: "idle", Version: "1", Property: "state", Equals: json.RawMessage(`"idle"`), Category: "waste", Severity: "medium", Title: "Idle",
		Action: &core.CandidateAction{Kind: "quarantine", Precondition: "unchanged", RollbackKind: "restore",
			Execution: &core.ExecutionContract{AdapterID: "test-adapter", Operation: "quarantine", Version: "v1",
				Parameters: json.RawMessage(`{}`), CompensationKind: "restore"}},
	}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := core.CompileExecutablePlan(context.Background(), "org-a", snapshot, analysis,
		[]string{analysis.Findings[0].ID, analysis.Findings[1].ID})
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(plan)
	var decoded any
	_ = json.Unmarshal(payload, &decoded)
	canonical, _ := json.Marshal(decoded)
	sum := sha256.Sum256(canonical)
	attestation := core.PlanAttestation{Schema: "cloudslash.plan/v2", OrganizationID: "org-a", PlanID: "plan-a",
		SnapshotID: "snapshot-a", SnapshotDigest: snapshot.Digest, AnalysisDigest: analysis.Digest,
		PlanDigest: plan.Digest, PlanPayloadDigest: "sha256:" + hex.EncodeToString(sum[:]), CoreVersion: plan.CoreVersion,
		ExpiresAt: now.Add(time.Hour)}
	pub, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	attestationJSON, _ := json.Marshal(attestation)
	raw, _ := json.Marshal(core.SignedPlan{Plan: payload, Attestation: attestation,
		Signature: hex.EncodeToString(ed25519.Sign(private, attestationJSON))})
	return raw, pub, plan, now
}

func TestRunSignedSuccessAndNoReplay(t *testing.T) {
	raw, key, plan, now := signedFixture(t)
	adapter := newAdapter()
	store := &FileStore{Dir: filepath.Join(t.TempDir(), "journal")}
	result, err := RunSigned(context.Background(), raw, key, "org-a", "plan-a", now, adapter, testAuthorizer{}, store)
	if err != nil || result.State != Succeeded || result.Applied != 2 {
		t.Fatalf("result: %+v, %v", result, err)
	}
	events, err := store.Read(plan.Digest)
	if err != nil || events[len(events)-1].Type != "succeeded" {
		t.Fatalf("journal: %+v, %v", events, err)
	}
	if _, err := RunSigned(context.Background(), raw, key, "org-a", "plan-a", now, newAdapter(), testAuthorizer{}, store); !errors.Is(err, ErrAlreadyStarted) {
		t.Fatalf("repeated plan was not blocked: %v", err)
	}
	if _, err := RunSigned(context.Background(), raw, key, "org-b", "plan-a", now, newAdapter(), testAuthorizer{}, &FileStore{Dir: filepath.Join(t.TempDir(), "other")}); err == nil {
		t.Fatal("wrong organization authorized")
	}
}

func TestLaterActionFailureCompensatesCurrentAndPrior(t *testing.T) {
	raw, key, plan, now := signedFixture(t)
	adapter := newAdapter()
	adapter.failApply = 2
	store := &FileStore{Dir: filepath.Join(t.TempDir(), "journal")}
	result, err := RunSigned(context.Background(), raw, key, "org-a", "plan-a", now, adapter, testAuthorizer{}, store)
	if err == nil || result.State != RolledBack || result.Applied != 1 || result.Compensated != 2 {
		t.Fatalf("result: %+v, %v", result, err)
	}
	want := []string{"apply:" + plan.Actions[0].FindingID, "apply:" + plan.Actions[1].FindingID,
		"compensate:" + plan.Actions[1].FindingID, "compensate:" + plan.Actions[0].FindingID}
	if !reflect.DeepEqual(adapter.order, want) {
		t.Fatalf("wrong compensation order: %v", adapter.order)
	}
	for _, action := range plan.Actions {
		if adapter.state[action.FindingID] != action.Execution.ObservationDigest {
			t.Fatalf("external state not restored: %v", adapter.state)
		}
	}
	events, err := store.Read(plan.Digest)
	if err != nil || events[len(events)-1].Type != "rolled_back" {
		t.Fatalf("rollback journal: %+v, %v", events, err)
	}
}

func TestPreflightAndAuthorizationFailBeforeMutation(t *testing.T) {
	raw, key, _, now := signedFixture(t)
	for _, tc := range []struct {
		name         string
		drift        int
		missingProof bool
		wrongAdapter bool
		approval     error
	}{
		{name: "preflight drift", drift: 2},
		{name: "compensation unavailable", missingProof: true},
		{name: "wrong adapter", wrongAdapter: true},
		{name: "authorization denied", approval: errors.New("denied")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			adapter := newAdapter()
			adapter.driftOn = tc.drift
			adapter.missingProof = tc.missingProof
			if tc.wrongAdapter {
				adapter.id = "other-adapter"
			}
			store := &FileStore{Dir: filepath.Join(t.TempDir(), "journal")}
			_, err := RunSigned(context.Background(), raw, key, "org-a", "plan-a", now, adapter, testAuthorizer{err: tc.approval}, store)
			if err == nil || adapter.applyCount != 0 {
				t.Fatalf("mutation before approval: %d, %v", adapter.applyCount, err)
			}
		})
	}
}

func TestCompensationFailureDoesNotSkipEarlierAction(t *testing.T) {
	raw, key, _, now := signedFixture(t)
	adapter := newAdapter()
	adapter.failApply = 2
	adapter.failCompensate = 1
	result, err := RunSigned(context.Background(), raw, key, "org-a", "plan-a", now, adapter,
		testAuthorizer{}, &FileStore{Dir: filepath.Join(t.TempDir(), "journal")})
	if err == nil || result.State != RollbackFailed || adapter.compCount != 2 || result.Compensated != 1 {
		t.Fatalf("partial rollback: %+v, %v, calls=%v", result, err, adapter.order)
	}
}

func TestJournalDetectsTampering(t *testing.T) {
	raw, key, plan, now := signedFixture(t)
	store := &FileStore{Dir: filepath.Join(t.TempDir(), "journal")}
	if _, err := RunSigned(context.Background(), raw, key, "org-a", "plan-a", now, newAdapter(), testAuthorizer{}, store); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(store.Dir, plan.Digest[7:]+".jsonl")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data[20] = 'x'
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Read(plan.Digest); err == nil {
		t.Fatal("tampered journal accepted")
	}
}

func TestInterruptedSessionNeverReplaysMutation(t *testing.T) {
	raw, key, plan, now := signedFixture(t)
	store := &FileStore{Dir: filepath.Join(t.TempDir(), "journal")}
	journal, err := store.Begin(plan.Digest)
	if err != nil {
		t.Fatal(err)
	}
	if err := journal.Append(Event{Type: "apply_started", ActionIndex: 0, FindingID: plan.Actions[0].FindingID}); err != nil {
		t.Fatal(err)
	}
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
	adapter := newAdapter()
	result, err := RunSigned(context.Background(), raw, key, "org-a", "plan-a", now, adapter, testAuthorizer{}, store)
	if !errors.Is(err, ErrAlreadyStarted) || result.Applied != 0 || adapter.applyCount != 0 {
		t.Fatalf("interrupted run replayed: %+v, %v", result, err)
	}
}

func TestExecutionShapeRequiresOneActionPerTargetAndBoundedPlan(t *testing.T) {
	plan := core.Plan{Actions: []core.PlanAction{{CRN: "a"}, {CRN: "a"}}}
	if err := validateShape(plan); err == nil {
		t.Fatal("duplicate target accepted without dependency ordering")
	}
	plan.Actions = make([]core.PlanAction, 101)
	if err := validateShape(plan); err == nil {
		t.Fatal("unbounded blast radius accepted")
	}
}

func TestV1SignedPlanRemainsReviewOnly(t *testing.T) {
	ctx := context.Background()
	snapshot, err := core.Ingest(ctx, core.Envelope{State: core.Complete,
		Provenance: core.Provenance{PluginID: "lab", PluginVersion: "1", Capability: "read"},
		Resources:  []core.Resource{{CRN: "crn:devi:lab::records:item::one", Properties: json.RawMessage(`{"state":"idle"}`)}}})
	if err != nil {
		t.Fatal(err)
	}
	analysis, err := core.Analyze(ctx, snapshot, core.Profile{ID: "reviewed", Version: "1", Rules: []core.Rule{{
		ID: "idle", Version: "1", Property: "state", Equals: json.RawMessage(`"idle"`), Category: "waste",
		Severity: "medium", Title: "Idle", Action: &core.CandidateAction{Kind: "quarantine", Precondition: "unchanged", RollbackKind: "restore"},
	}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := core.CompilePlan(ctx, "org-a", snapshot, analysis, []string{analysis.Findings[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(plan)
	var decoded any
	_ = json.Unmarshal(payload, &decoded)
	canonical, _ := json.Marshal(decoded)
	sum := sha256.Sum256(canonical)
	now := time.Now().UTC().Truncate(time.Second)
	attestation := core.PlanAttestation{Schema: "cloudslash.plan/v1", OrganizationID: "org-a", PlanID: "plan-a",
		SnapshotID: "snapshot-a", SnapshotDigest: snapshot.Digest, AnalysisDigest: analysis.Digest,
		PlanDigest: plan.Digest, PlanPayloadDigest: "sha256:" + hex.EncodeToString(sum[:]), CoreVersion: plan.CoreVersion,
		ExpiresAt: now.Add(time.Hour)}
	pub, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	attestationJSON, _ := json.Marshal(attestation)
	raw, _ := json.Marshal(core.SignedPlan{Plan: payload, Attestation: attestation,
		Signature: hex.EncodeToString(ed25519.Sign(private, attestationJSON))})
	if _, err := core.VerifySignedPlan(raw, pub, "org-a", "plan-a", now); err != nil {
		t.Fatalf("v1 review broke: %v", err)
	}
	adapter := newAdapter()
	if _, err := RunSigned(ctx, raw, pub, "org-a", "plan-a", now, adapter, testAuthorizer{},
		&FileStore{Dir: filepath.Join(t.TempDir(), "journal")}); err == nil || adapter.applyCount != 0 {
		t.Fatalf("v1 plan was executed: %v", err)
	}
}
