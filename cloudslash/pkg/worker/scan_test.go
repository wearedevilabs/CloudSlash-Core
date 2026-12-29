package worker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"testing"
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/v3"
	"github.com/DrSkyle/cloudslash/v2/pkg/core"
)

type sliceSource struct {
	batches []v3.Batch
	index   int
}

type failingSource struct{}

func (failingSource) Next(context.Context) (v3.Batch, error) {
	return v3.Batch{}, errors.New("secret-token-must-not-escape")
}

func (s *sliceSource) Next(ctx context.Context) (v3.Batch, error) {
	if err := ctx.Err(); err != nil {
		return v3.Batch{}, err
	}
	if s.index >= len(s.batches) {
		return v3.Batch{}, io.EOF
	}
	batch := s.batches[s.index]
	s.index++
	return batch, nil
}

func testCommand() ScanCommand {
	capability := v3.Capability{
		Name: "inventory.read", Version: "1", Role: v3.Source, Effect: v3.Read,
		Environments: []v3.Environment{v3.Hosted},
		InputSchema:  "scan.request/v1", OutputSchema: "scan.batch/v1",
		Limits:               v3.Limits{MaxBatchBytes: 4096, MaxOutputBytes: 8192, MaxResources: 10, MaxDurationMS: 10000, MaxConcurrency: 1},
		SupportsCancellation: true, SupportsPartial: true,
	}
	return ScanCommand{
		Environment: v3.Hosted, Capability: capability,
		ExpectedEnvelope: v3.Envelope{
			ProtocolVersion: v3.ProtocolVersion, JobID: "job", OrganizationNonce: "nonce",
			PluginDigest: "sha256:manifest", CapabilityName: capability.Name,
			CapabilityVersion: capability.Version, InputDigest: "sha256:input",
		},
		Profile: core.Profile{ID: "neutral", Version: "1", Rules: []core.Rule{{
			ID: "idle", Version: "1", Property: "state", Equals: json.RawMessage(`"idle"`),
			Category: "waste", Severity: "medium", Title: "Idle resource", RequiresEvidence: true,
		}}},
		Provenance: core.Provenance{
			PluginID: "noncloud-source", PluginVersion: "1", PluginDigest: "sha256:manifest",
			Capability: capability.Name, CapabilityVersion: capability.Version, ConnectionID: "conn-1",
		},
	}
}

func TestRunScanUsesSharedCoreForUnknownSource(t *testing.T) {
	command := testCommand()
	id := crn.New("noncloud-source", "", "records", "item", "", "alpha").String()
	batch := v3.Batch{
		Envelope:  command.ExpectedEnvelope,
		Resources: []v3.Resource{{CRN: id, Properties: json.RawMessage(`{"state":"idle"}`), EvidenceIDs: []string{"e1"}}},
		Evidence:  []v3.Evidence{{ID: "e1", Source: "plugin", Observation: json.RawMessage(`{"observed":true}`)}},
		Signals:   []v3.Signal{{CRN: id, Kind: "candidate", Observation: json.RawMessage(`{"hint":"idle"}`), EvidenceIDs: []string{"e1"}}},
		Final:     true, State: v3.ResultComplete,
	}
	batch.Envelope.ObservedAt = time.Now().UTC()
	batch.Envelope.TraceID = "trace"
	result, err := RunScan(context.Background(), command, &sliceSource{batches: []v3.Batch{batch}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Snapshot.Digest == "" || result.Analysis.InputDigest != result.Snapshot.Digest ||
		len(result.Analysis.Findings) != 1 || len(result.Signals) != 1 {
		t.Fatalf("incomplete core result: %+v", result)
	}
	// The plugin signal did not become a finding by itself.
	if result.Analysis.Findings[0].RuleID != "idle" {
		t.Fatal("plugin signal was treated as a core rule")
	}
}

func TestRunLocalScanUsesSameValidationWithoutHostedAuthority(t *testing.T) {
	command := testCommand()
	command.Environment = v3.Local
	command.Capability.Environments = []v3.Environment{v3.Local}
	id := crn.New("ci", "local", "pipeline", "job", "sample", "build").String()
	batch := v3.Batch{Envelope: command.ExpectedEnvelope,
		Resources: []v3.Resource{{CRN: id, Properties: json.RawMessage(`{"state":"idle"}`), EvidenceIDs: []string{"e1"}}},
		Evidence:  []v3.Evidence{{ID: "e1", Source: "local", Observation: json.RawMessage(`{"observed":true}`)}},
		Final:     true, State: v3.ResultComplete}
	batch.Envelope.ObservedAt = time.Now().UTC()
	batch.Envelope.TraceID = "local"
	result, err := RunLocalScan(context.Background(), command, &sliceSource{batches: []v3.Batch{batch}})
	if err != nil || len(result.Analysis.Findings) != 1 || result.Snapshot.Digest == "" {
		t.Fatalf("local scan result: %+v, %v", result, err)
	}
	if _, err := RunScan(context.Background(), command, &sliceSource{batches: []v3.Batch{batch}}); err == nil {
		t.Fatal("background scan accepted local environment")
	}
	command.Environment = v3.Hosted
	if _, err := RunLocalScan(context.Background(), command, &sliceSource{batches: []v3.Batch{batch}}); err == nil {
		t.Fatal("local scan accepted hosted environment")
	}
}

func TestRunScanEvaluatesNumericProfileForNonCloudSource(t *testing.T) {
	command := testCommand()
	command.Profile.Rules = []core.Rule{{ID: "spend", Version: "1", Property: "cost_usd_mo",
		Equals: json.RawMessage(`150.25`), Operator: "gte", Category: "spend", Severity: "high",
		Title: "High monthly spend"}}
	id := crn.New("noncloud-source", "", "records", "item", "", "alpha").String()
	batch := v3.Batch{Envelope: command.ExpectedEnvelope,
		Resources: []v3.Resource{{CRN: id, Properties: json.RawMessage(`{"cost_usd_mo":200}`)}},
		Final:     true, State: v3.ResultComplete}
	batch.Envelope.ObservedAt = time.Now().UTC()
	batch.Envelope.TraceID = "numeric"
	result, err := RunScan(context.Background(), command, &sliceSource{batches: []v3.Batch{batch}})
	if err != nil || len(result.Analysis.Findings) != 1 || result.Analysis.Findings[0].Action != nil {
		t.Fatalf("numeric hosted scan: %+v, %v", result, err)
	}
}

func TestRunScanRejectsActionInOrganizationProfile(t *testing.T) {
	command := testCommand()
	command.Profile.Rules[0].Action = &core.CandidateAction{Kind: "delete", Precondition: "unchanged", RollbackKind: "restore"}
	if _, err := RunScan(context.Background(), command, &sliceSource{}); err == nil {
		t.Fatal("hosted scan accepted action from organization profile")
	}
}

func TestRunScanRejectsV2AndMalformedInput(t *testing.T) {
	command := testCommand()
	command.Capability.Environments = []v3.Environment{v3.Local}
	if _, err := RunScan(context.Background(), command, &sliceSource{}); err == nil {
		t.Fatal("local-only v2 adapter ran hosted")
	}
	command = testCommand()
	batch := v3.Batch{Envelope: command.ExpectedEnvelope, Resources: []v3.Resource{{CRN: "bad"}}, Final: true, State: v3.ResultComplete}
	batch.Envelope.ObservedAt = time.Now().UTC()
	batch.Envelope.TraceID = "trace"
	if _, err := RunScan(context.Background(), command, &sliceSource{batches: []v3.Batch{batch}}); err == nil {
		t.Fatal("malformed CRN accepted")
	} else if !errors.Is(err, ErrInvalidPluginOutput) {
		t.Fatalf("unredacted validation error: %v", err)
	}
	if _, err := RunScan(context.Background(), command, failingSource{}); !errors.Is(err, ErrSourceUnavailable) || err.Error() == "secret-token-must-not-escape" {
		t.Fatalf("source error was not redacted: %v", err)
	}
}

func TestRunScanUsesSharedCRNConformanceFixture(t *testing.T) {
	raw, err := os.ReadFile("../../sdk/shared/crn/testdata/v2.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Valid []struct {
			Raw string `json:"raw"`
		} `json:"valid"`
		Invalid []string `json:"invalid"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	for _, item := range fixture.Valid {
		command := testCommand()
		batch := v3.Batch{Envelope: command.ExpectedEnvelope, Resources: []v3.Resource{{CRN: item.Raw}}, Final: true, State: v3.ResultComplete}
		batch.Envelope.ObservedAt = time.Now().UTC()
		batch.Envelope.TraceID = "fixture"
		if _, err := RunScan(context.Background(), command, &sliceSource{batches: []v3.Batch{batch}}); err != nil {
			t.Errorf("valid CRN rejected: %v", err)
		}
	}
	for _, rawID := range fixture.Invalid {
		command := testCommand()
		batch := v3.Batch{Envelope: command.ExpectedEnvelope, Resources: []v3.Resource{{CRN: rawID}}, Final: true, State: v3.ResultComplete}
		batch.Envelope.ObservedAt = time.Now().UTC()
		batch.Envelope.TraceID = "fixture"
		if _, err := RunScan(context.Background(), command, &sliceSource{batches: []v3.Batch{batch}}); !errors.Is(err, ErrInvalidPluginOutput) {
			t.Errorf("invalid CRN accepted or unredacted: %v", err)
		}
	}
}

type waitingSource struct{}

func (waitingSource) Next(ctx context.Context) (v3.Batch, error) {
	select {
	case <-ctx.Done():
		return v3.Batch{}, ctx.Err()
	case <-time.After(time.Second):
		return v3.Batch{}, errors.New("missing acquisition deadline")
	}
}

func TestScanDeadlineInterruptsWaitingSource(t *testing.T) {
	command := testCommand()
	command.Capability.Limits.MaxDurationMS = 10
	_, err := RunScan(context.Background(), command, waitingSource{})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected source deadline, got %v", err)
	}
}

func TestScanKeepsEarlierCallerDeadline(t *testing.T) {
	command := testCommand()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := RunScan(ctx, command, waitingSource{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}
