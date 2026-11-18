package core

import (
	"context"
	"encoding/json"
	"os"
	"testing"
)

func TestSharedCRNFixturesAtIngestion(t *testing.T) {
	data, err := os.ReadFile("../../sdk/shared/crn/testdata/v2.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases struct {
		Valid   []struct{ Raw string }
		Invalid []string
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	base := Envelope{State: Complete, Provenance: Provenance{PluginID: "fixture", PluginVersion: "1", Capability: "read"}}
	for _, item := range cases.Valid {
		input := base
		input.Resources = []Resource{{CRN: item.Raw}}
		if _, err := Ingest(context.Background(), input); err != nil {
			t.Errorf("valid %q: %v", item.Raw, err)
		}
	}
	for _, raw := range cases.Invalid {
		input := base
		input.Resources = []Resource{{CRN: raw}}
		if _, err := Ingest(context.Background(), input); err == nil {
			t.Errorf("invalid %q accepted", raw)
		}
	}
}
