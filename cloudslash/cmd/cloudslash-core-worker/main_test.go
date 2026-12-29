package main

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/v3"
	"github.com/DrSkyle/cloudslash/v2/pkg/core"
	"github.com/DrSkyle/cloudslash/v2/pkg/worker"
)

func TestPrivateProcessorRunsReadOnlyCoreScan(t *testing.T) {
	capability := v3.Capability{
		Name: "inventory", Version: "1", Role: v3.Source, Effect: v3.Read,
		Environments: []v3.Environment{v3.Hosted}, InputSchema: "scan.request/v1", OutputSchema: "scan.batch/v1",
		Limits:               v3.Limits{MaxBatchBytes: 4096, MaxOutputBytes: 8192, MaxResources: 10, MaxDurationMS: 10000, MaxConcurrency: 1},
		SupportsCancellation: true,
	}
	envelope := v3.Envelope{ProtocolVersion: v3.ProtocolVersion, JobID: "job-1", OrganizationNonce: "nonce",
		PluginDigest: "sha256:manifest", CapabilityName: "inventory", CapabilityVersion: "1",
		InputDigest: "sha256:input", ObservedAt: time.Now().UTC(), TraceID: "trace"}
	request := commandEnvelope{Command: "scan.analyze", Scan: &scanInput{
		Command: worker.ScanCommand{Environment: v3.Hosted, Capability: capability,
			ExpectedEnvelope: envelope, Profile: core.Profile{ID: "empty", Version: "1"},
			Provenance: core.Provenance{PluginID: "plugin", PluginVersion: "1", PluginDigest: "sha256:manifest",
				Capability: "inventory", CapabilityVersion: "1", ConnectionID: "connection-1"}},
		Batches: []v3.Batch{{Envelope: envelope, Resources: []v3.Resource{{CRN: "crn:devi:custom::svc:item::one", Properties: json.RawMessage(`{"state":"idle"}`)}}, Final: true, State: v3.ResultComplete}},
	}}
	encoded, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(encoded, []byte(`"expected_envelope"`)) {
		t.Fatal("scan command does not use the Horizon wire field name")
	}
	var output bytes.Buffer
	if err := run(context.Background(), bytes.NewReader(encoded), &output); err != nil {
		t.Fatal(err)
	}
	var result worker.ScanResult
	if err := json.Unmarshal(output.Bytes(), &result); err != nil || result.Snapshot.Digest == "" || len(result.Snapshot.Resources) != 1 {
		t.Fatalf("invalid processor output: %v, %s", err, output.String())
	}
}

func TestPrivateProcessorHasNoMutationCommand(t *testing.T) {
	for _, raw := range []string{
		`{"command":"remediate"}`,
		`{"command":"apply"}`,
		`{"command":"scan.analyze","plan":{}}`,
		`{"command":"scan.analyze","scan":{},"extra":true}`,
	} {
		var output bytes.Buffer
		if err := run(context.Background(), bytes.NewBufferString(raw), &output); err == nil || output.Len() != 0 {
			t.Fatalf("accepted invalid command: %s", raw)
		}
	}
}

func TestPrivateProcessorCompilesPlanFromVerifiedCoreFinding(t *testing.T) {
	snapshot, err := core.Ingest(context.Background(), core.Envelope{
		State:      core.Complete,
		Provenance: core.Provenance{PluginID: "custom-source", PluginVersion: "1", Capability: "inventory"},
		Resources:  []core.Resource{{CRN: "crn:devi:custom::svc:item::one", Properties: json.RawMessage(`{"state":"idle"}`)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	analysis, err := core.Analyze(context.Background(), snapshot, core.Profile{ID: "reviewed", Version: "1", Rules: []core.Rule{{
		ID: "idle", Version: "1", Property: "state", Equals: json.RawMessage(`"idle"`),
		Category: "waste", Severity: "medium", Title: "Idle resource",
		Action: &core.CandidateAction{Kind: "quarantine", Precondition: "unchanged", RollbackKind: "restore"},
	}}}, nil)
	if err != nil || len(analysis.Findings) != 1 {
		t.Fatalf("analysis: %v, %+v", err, analysis)
	}
	request := commandEnvelope{Command: "plan.generate", Plan: &planInput{
		Command: worker.PlanCommand{OrganizationID: "org-a", SnapshotID: "snapshot-a",
			SnapshotDigest: snapshot.Digest, AnalysisDigest: analysis.Digest, FindingIDs: []string{analysis.Findings[0].ID}},
		Snapshot: snapshot, Analysis: analysis,
	}}
	encoded, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := run(context.Background(), bytes.NewReader(encoded), &output); err != nil {
		t.Fatal(err)
	}
	var plan core.Plan
	if err := json.Unmarshal(output.Bytes(), &plan); err != nil || plan.Digest == "" || len(plan.Actions) != 1 ||
		plan.Actions[0].Kind != "quarantine" || plan.Actions[0].FindingID != analysis.Findings[0].ID {
		t.Fatalf("invalid core plan: %v, %s", err, output.String())
	}

	// The processor recomputes the source digests, so a modified finding or
	// browser-authored action cannot enter a signed plan.
	request.Plan.Analysis.Findings[0].Action.Kind = "delete"
	modified, _ := json.Marshal(request)
	output.Reset()
	if err := run(context.Background(), bytes.NewReader(modified), &output); err == nil || output.Len() != 0 {
		t.Fatal("accepted a modified core finding")
	}
}

func TestPrivateProcessorVerifiesOutcomeWithoutMutation(t *testing.T) {
	provenance := core.Provenance{PluginID: "custom-source", PluginVersion: "1", Capability: "inventory"}
	before, err := core.Ingest(context.Background(), core.Envelope{State: core.Complete, Provenance: provenance,
		Resources: []core.Resource{{CRN: "crn:devi:custom::svc:item::one", Properties: json.RawMessage(`{"state":"idle"}`)}}})
	if err != nil {
		t.Fatal(err)
	}
	after, err := core.Ingest(context.Background(), core.Envelope{State: core.Complete, Provenance: provenance,
		Resources: []core.Resource{{CRN: "crn:devi:custom::svc:item::one", Properties: json.RawMessage(`{"state":"active"}`)}}})
	if err != nil {
		t.Fatal(err)
	}
	profile := core.Profile{ID: "reviewed", Version: "1", Rules: []core.Rule{{ID: "idle", Version: "1",
		Property: "state", Equals: json.RawMessage(`"idle"`), Category: "waste", Severity: "medium", Title: "Idle",
		Action: &core.CandidateAction{Kind: "quarantine", Precondition: "unchanged", RollbackKind: "restore"}}}}
	prior, err := core.Analyze(context.Background(), before, profile, nil)
	if err != nil {
		t.Fatal(err)
	}
	current, err := core.Analyze(context.Background(), after, profile, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := core.CompilePlan(context.Background(), "org-a", before, prior, []string{prior.Findings[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	input, err := json.Marshal(commandEnvelope{Command: "outcome.verify", Outcome: &outcomeInput{
		Plan: plan, Before: before, BeforeAnalysis: prior, After: after, AfterAnalysis: current}})
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := run(context.Background(), bytes.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	var verified core.Outcome
	if err := json.Unmarshal(output.Bytes(), &verified); err != nil || verified.State != core.OutcomeVerified ||
		verified.Findings == nil || len(verified.Findings.Resolved) != 1 {
		t.Fatalf("invalid outcome: %v, %s", err, output.String())
	}
	var invalid bytes.Buffer
	if err := run(context.Background(), bytes.NewBufferString(`{"command":"outcome.verify","outcome":{},"scan":{}}`), &invalid); err == nil || invalid.Len() != 0 {
		t.Fatal("outcome command accepted a second operation")
	}
}

func TestPrivateProcessorComparesSnapshotsWithoutPlan(t *testing.T) {
	provenance := core.Provenance{PluginID: "custom-source", PluginVersion: "1", Capability: "inventory"}
	before, err := core.Ingest(context.Background(), core.Envelope{State: core.Complete, Provenance: provenance,
		Resources: []core.Resource{{CRN: "crn:devi:custom::svc:item::one", Properties: json.RawMessage(`{"state":"idle"}`)}}})
	if err != nil {
		t.Fatal(err)
	}
	after, err := core.Ingest(context.Background(), core.Envelope{State: core.Complete, Provenance: provenance,
		Resources: []core.Resource{{CRN: "crn:devi:custom::svc:item::one", Properties: json.RawMessage(`{"state":"active"}`)}}})
	if err != nil {
		t.Fatal(err)
	}
	input, err := json.Marshal(commandEnvelope{Command: "snapshot.compare", Comparison: &comparisonInput{Before: before, After: after}})
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := run(context.Background(), bytes.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	var comparison core.Comparison
	if err := json.Unmarshal(output.Bytes(), &comparison); err != nil || len(comparison.Changes) != 1 ||
		comparison.Changes[0].Kind != "changed" || comparison.Digest == "" {
		t.Fatalf("invalid comparison: %v, %s", err, output.String())
	}
	input, _ = json.Marshal(commandEnvelope{Command: "snapshot.compare", Comparison: &comparisonInput{Before: before, After: after}, Outcome: &outcomeInput{}})
	output.Reset()
	if err := run(context.Background(), bytes.NewReader(input), &output); err == nil || output.Len() != 0 {
		t.Fatal("comparison accepted a second operation")
	}
}

func TestPrivateProcessorAnalyzesCanonicalSnapshot(t *testing.T) {
	snapshot, err := core.Ingest(context.Background(), core.Envelope{State: core.Partial, Provenance: core.Provenance{PluginID: "local-v2-compat", PluginVersion: "2", Capability: "scan"}})
	if err != nil {
		t.Fatal(err)
	}
	request := commandEnvelope{Command: "snapshot.analyze", Snapshot: &worker.SnapshotCommand{Snapshot: snapshot, Profile: core.Profile{ID: "review", Version: "1"}}}
	raw, _ := json.Marshal(request)
	var output bytes.Buffer
	if err := run(context.Background(), bytes.NewReader(raw), &output); err != nil {
		t.Fatal(err)
	}
	var result worker.ScanResult
	if err := json.Unmarshal(output.Bytes(), &result); err != nil || result.Snapshot.Digest != snapshot.Digest || result.Analysis.InputDigest != snapshot.Digest {
		t.Fatalf("snapshot identity lost: %v", err)
	}
	request.Scan = &scanInput{}
	raw, _ = json.Marshal(request)
	output.Reset()
	if err := run(context.Background(), bytes.NewReader(raw), &output); err == nil || output.Len() != 0 {
		t.Fatal("ambiguous command accepted")
	}
}
