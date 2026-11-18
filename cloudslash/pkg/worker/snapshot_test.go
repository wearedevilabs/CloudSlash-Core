package worker

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/DrSkyle/cloudslash/v2/pkg/core"
)

func TestImportedSnapshotPreservesCoreIdentityAndFindings(t *testing.T) {
	for _, state := range []core.State{core.Complete, core.Partial} {
		t.Run(string(state), func(t *testing.T) {
			ctx := context.Background()
			snapshot, err := core.Ingest(ctx, core.Envelope{State: state,
				Provenance: core.Provenance{PluginID: "local-v2-compat", PluginVersion: "2", Capability: "scan"},
				Resources:  []core.Resource{{CRN: "crn:devi:custom::svc:item::one", Properties: json.RawMessage(`{"state":"idle","counter":9007199254740993}`), Evidence: []string{"e1"}}},
				Evidence:   []core.Evidence{{ID: "e1", Source: "local-graph", Observation: json.RawMessage(`{"state":"idle"}`)}},
			})
			if err != nil {
				t.Fatal(err)
			}
			profile := testCommand().Profile
			want, err := core.Analyze(ctx, snapshot, profile, nil)
			if err != nil {
				t.Fatal(err)
			}
			result, err := RunSnapshot(ctx, SnapshotCommand{Snapshot: snapshot, Profile: profile})
			if err != nil {
				t.Fatal(err)
			}
			if result.Snapshot.Digest != snapshot.Digest || result.Analysis.Digest != want.Digest || result.Snapshot.State != state || result.Snapshot.Provenance != snapshot.Provenance {
				t.Fatal("import changed collection identity or analysis")
			}
			if len(result.Analysis.Findings) != 1 {
				t.Fatal("lost evidence-backed finding")
			}
			snapshot.Resources[0].Properties = json.RawMessage(`{"state":"active"}`)
			if _, err := RunSnapshot(ctx, SnapshotCommand{Snapshot: snapshot, Profile: profile}); err == nil {
				t.Fatal("tampered snapshot accepted")
			}
		})
	}
}
func TestSnapshotAnalysisRejectsActionsAndCancellation(t *testing.T) {
	profile := testCommand().Profile
	profile.Rules[0].Action = &core.CandidateAction{Kind: "delete"}
	if _, err := RunSnapshot(context.Background(), SnapshotCommand{Profile: profile}); err == nil {
		t.Fatal("action promoted from imported profile")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := RunSnapshot(ctx, SnapshotCommand{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
