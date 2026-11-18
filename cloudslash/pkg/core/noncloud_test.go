package core

import (
	"context"
	"encoding/json"
	"testing"
)

// These are synthetic contract fixtures, not environmental estimates. The
// example plugin supplies measurements and the operator supplies the threshold.
func TestDatacenterEnergyUsesSharedCoreWithoutCloudAdapter(t *testing.T) {
	ctx := context.Background()
	input := Envelope{State: Complete, Provenance: Provenance{PluginID: "facility-meter", PluginVersion: "1", Capability: "read"},
		Resources: []Resource{{CRN: "crn:devi:facility-meter:site-a:energy:rack:operator:rack-7",
			Properties: json.RawMessage(`{"idle_energy_kwh_per_day":42.5,"emissions_kgco2e_per_day":17,"measurement_window_hours":24}`),
			Evidence:   []string{"meter-7"}}},
		Evidence: []Evidence{{ID: "meter-7", Source: "fixture:facility-meter", Observation: json.RawMessage(`{"method":"synthetic-meter-fixture","idle_energy_unit":"kWh/day","window_hours":24}`)}},
	}
	profile := Profile{ID: "site-idle-energy-review", Version: "1", Rules: []Rule{{ID: "idle-energy", Version: "1",
		Source: "facility-meter", Property: "idle_energy_kwh_per_day", Operator: "gt", Equals: json.RawMessage(`25`),
		Category: "energy-waste-review", Severity: "medium", Title: "Review idle rack workload and power schedule", RequiresEvidence: true}}}
	snapshot, err := Ingest(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	analysis, err := Analyze(ctx, snapshot, profile, map[string]string{"facility-meter": "1"})
	if err != nil || len(analysis.Findings) != 1 {
		t.Fatalf("facility analysis: %+v, %v", analysis, err)
	}
	finding := analysis.Findings[0]
	if finding.CRN != input.Resources[0].CRN || finding.SnapshotDigest != snapshot.Digest || len(finding.Evidence) != 1 || finding.Evidence[0] != "meter-7" || finding.Action != nil {
		t.Fatalf("unbound evidence or invented execution: %+v", finding)
	}
	repeated, err := Analyze(ctx, snapshot, profile, map[string]string{"facility-meter": "1"})
	if err != nil || repeated.Digest != analysis.Digest {
		t.Fatalf("nondeterministic result: %v", err)
	}
	if _, err := CompileExecutablePlan(ctx, "local-facility", snapshot, analysis, []string{finding.ID}); err == nil {
		t.Fatal("informational recommendation became an executable action")
	}

	for _, tc := range []struct {
		name       string
		properties string
		evidence   []string
	}{
		{"emissions alone do not establish waste", `{"emissions_kgco2e_per_day":99999}`, []string{"meter-7"}},
		{"below the site threshold", `{"idle_energy_kwh_per_day":20}`, []string{"meter-7"}},
		{"missing evidence", `{"idle_energy_kwh_per_day":42.5}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input.Resources[0].Properties = json.RawMessage(tc.properties)
			input.Resources[0].Evidence = tc.evidence
			snapshot, err := Ingest(ctx, input)
			if err != nil {
				t.Fatal(err)
			}
			analysis, err := Analyze(ctx, snapshot, profile, nil)
			if err != nil || len(analysis.Findings) != 0 {
				t.Fatalf("unsupported conclusion: %+v, %v", analysis, err)
			}
		})
	}
}
