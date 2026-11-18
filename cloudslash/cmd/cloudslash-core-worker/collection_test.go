package main

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/DrSkyle/cloudslash/v2/pkg/core"
	"github.com/DrSkyle/cloudslash/v2/pkg/worker"
)

func TestCollectionProcessorPreservesIdentityAcrossJSONFormatting(t *testing.T) {
	ctx := context.Background()
	snapshot, err := core.Ingest(ctx, core.Envelope{State: core.Partial, Provenance: core.Provenance{PluginID: "custom", PluginVersion: "1", Capability: "inventory"}, Resources: []core.Resource{{CRN: "crn:devi:custom::svc:item::one", Properties: json.RawMessage(`{"z":9007199254740993,"a":{"y":2,"b":1}}`)}}})
	if err != nil {
		t.Fatal(err)
	}
	command := worker.CollectionCommand{Input: core.CollectionInput{SchemaVersion: "1", Snapshots: []core.Snapshot{snapshot}}, Profile: core.Profile{ID: "inventory", Version: "1"}}
	expected, err := worker.RunCollection(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	envelope := commandEnvelope{Command: "collection.analyze", Collection: &command}
	raw, err := json.MarshalIndent(envelope, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := runBounded(ctx, bytes.NewReader(raw), &output, int64(len(raw))); err != nil {
		t.Fatal(err)
	}
	var result worker.CollectionResult
	if err := json.Unmarshal(output.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Collection.Digest != expected.Collection.Digest || result.Collection.State != core.Partial || len(result.Analyses) != 1 || result.Analyses[0].Digest != expected.Analyses[0].Digest {
		t.Fatal("worker changed collection identity or analysis")
	}
	output.Reset()
	if err := runBounded(ctx, bytes.NewReader(append(raw, ' ')), &output, int64(len(raw))); err == nil || output.Len() != 0 {
		t.Fatal("oversized whitespace accepted")
	}
	command.Profile.Rules = []core.Rule{{ID: "unsafe", Version: "1", Action: &core.CandidateAction{Kind: "delete"}}}
	if _, err := worker.RunCollection(ctx, command); err == nil {
		t.Fatal("collection accepted action profile")
	}
}

func TestCollectionProcessorRejectsAmbiguousAndTrailingInput(t *testing.T) {
	for _, raw := range []string{
		`{"command":"collection.analyze","collection":{},"snapshot":{}}`,
		`{"command":"collection.analyze","snapshot":{}}`,
		`{"command":"collection.analyze","collection":{},"unknown":true}`,
		`{"command":"collection.analyze","collection":{}} {}`,
	} {
		var output bytes.Buffer
		if err := run(context.Background(), bytes.NewBufferString(raw), &output); err == nil || output.Len() != 0 {
			t.Fatalf("accepted %s", raw)
		}
	}
}
