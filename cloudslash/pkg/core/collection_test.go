package core

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func collectionFixture(t *testing.T) CollectionInput {
	t.Helper()
	var snapshots []Snapshot
	// Deliberately use identical CRNs and local evidence IDs in separate sources.
	// Composition must retain both observations instead of overwriting either.
	for _, source := range []string{"ci", "telemetry"} {
		s, err := Ingest(context.Background(), Envelope{State: Complete, Provenance: Provenance{PluginID: source, PluginVersion: "1", Capability: "read"}, Resources: []Resource{{CRN: "crn:devi:service:local:apps:service:example:api", Properties: json.RawMessage(`{"name":"api"}`), Evidence: []string{"e"}}}, Evidence: []Evidence{{ID: "e", Source: source, Observation: json.RawMessage(`{"observed":true}`)}}})
		if err != nil {
			t.Fatal(err)
		}
		snapshots = append(snapshots, s)
	}
	return CollectionInput{SchemaVersion: "1", Snapshots: snapshots, Links: []EvidenceLink{{ID: "deployment-service", Source: ObservationRef{snapshots[0].Digest, snapshots[0].Resources[0].CRN}, Target: ObservationRef{snapshots[1].Digest, snapshots[1].Resources[0].CRN}, Kind: "same-service", Basis: "inferred", Explanation: "Explicit user-supplied identity mapping", ObservedAt: "2026-10-18T12:00:00+05:45", Provenance: Provenance{PluginID: "mapping", PluginVersion: "1", Capability: "relate"}, Evidence: []EvidenceRef{{snapshots[0].Digest, "e"}, {snapshots[1].Digest, "e"}}}}}
}

func TestComposePreservesSourcesAndDeterministicIdentity(t *testing.T) {
	input := collectionFixture(t)
	a, err := Compose(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	input.Snapshots[0], input.Snapshots[1] = input.Snapshots[1], input.Snapshots[0]
	input.Links[0].Evidence[0], input.Links[0].Evidence[1] = input.Links[0].Evidence[1], input.Links[0].Evidence[0]
	b, err := Compose(context.Background(), input)
	if err != nil || !reflect.DeepEqual(a, b) {
		t.Fatalf("non-deterministic composition: %v", err)
	}
	if len(a.Snapshots) != 2 || a.Links[0].ObservedAt != "2026-10-18T06:15:00Z" || a.Links[0].Basis != "inferred" {
		t.Fatalf("lost semantics: %+v", a)
	}
	a.Snapshots[0].Resources[0].Properties[0] = 'x'
	a.Links[0].Evidence[0].EvidenceID = "changed"
	again, err := Compose(context.Background(), input)
	if err != nil || !reflect.DeepEqual(b, again) {
		t.Fatal("output mutated inputs")
	}
}

func TestComposeRejectsUnverifiableLinks(t *testing.T) {
	for name, mutate := range map[string]func(*CollectionInput){
		"schema":             func(i *CollectionInput) { i.SchemaVersion = "2" },
		"empty":              func(i *CollectionInput) { i.Snapshots = nil },
		"duplicate snapshot": func(i *CollectionInput) { i.Snapshots = append(i.Snapshots, i.Snapshots[0]) },
		"modified snapshot":  func(i *CollectionInput) { i.Snapshots[0].Digest = "changed" },
		"missing endpoint":   func(i *CollectionInput) { i.Links[0].Source.CRN = "missing" },
		"wrong source scope": func(i *CollectionInput) { i.Links[0].Source.SnapshotDigest = "missing" },
		"no evidence":        func(i *CollectionInput) { i.Links[0].Evidence = nil },
		"unknown evidence":   func(i *CollectionInput) { i.Links[0].Evidence[0].EvidenceID = "missing" },
		"duplicate evidence": func(i *CollectionInput) { i.Links[0].Evidence = append(i.Links[0].Evidence, i.Links[0].Evidence[0]) },
		"no explanation":     func(i *CollectionInput) { i.Links[0].Explanation = " " },
		"no timestamp":       func(i *CollectionInput) { i.Links[0].ObservedAt = "" },
		"invented certainty": func(i *CollectionInput) { i.Links[0].Basis = "proven-cause" },
		"no provenance":      func(i *CollectionInput) { i.Links[0].Provenance = Provenance{} },
		"duplicate link":     func(i *CollectionInput) { i.Links = append(i.Links, i.Links[0]) },
	} {
		t.Run(name, func(t *testing.T) {
			input := collectionFixture(t)
			mutate(&input)
			if _, err := Compose(context.Background(), input); err == nil {
				t.Fatal("accepted invalid collection")
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Compose(ctx, collectionFixture(t)); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}

func TestComposeQualityState(t *testing.T) {
	for _, states := range [][2]State{{Complete, Partial}, {Complete, Failed}, {Failed, Failed}} {
		input := collectionFixture(t)
		input.Links = nil
		for i, state := range states {
			s := input.Snapshots[i]
			var err error
			input.Snapshots[i], err = Ingest(context.Background(), Envelope{State: state, Provenance: s.Provenance, Resources: s.Resources, Evidence: s.Evidence})
			if err != nil {
				t.Fatal(err)
			}
		}
		got, err := Compose(context.Background(), input)
		if err != nil {
			t.Fatal(err)
		}
		expected := Partial
		if states[0] == Failed && states[1] == Failed {
			expected = Failed
		}
		if got.State != expected {
			t.Fatalf("%v: state %s", states, got.State)
		}
	}
}
