// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package plugin

import "testing"

func TestCapabilityExecutionContract(t *testing.T) {
	doc := []byte(`{
  "schema_version":2,
  "name":"example",
  "version":"1.0.0",
  "type":"custom",
  "description":"Example",
  "capabilities":{"discovery":true,"analyze":true},
  "capability_contracts":{
    "discovery":{"version":"2.0.0","effect":"read","environments":["local","hosted"]},
    "analyze":{"version":"1.1.0","effect":"compute","environments":["hosted"]}
  }
}`)
	manifest, err := parsePluginJSON(doc)
	if err != nil {
		t.Fatal(err)
	}
	if !manifest.CanRunCapability("discovery", "hosted") {
		t.Fatal("hosted read capability was rejected")
	}
	if !manifest.CanRunCapability("analyze", "hosted") {
		t.Fatal("hosted compute capability was rejected")
	}
	if got := manifest.GetCapability("discovery").Version; got != "2.0.0" {
		t.Fatalf("contract version = %q", got)
	}
}

func TestLegacyCapabilityIsLocalOnly(t *testing.T) {
	manifest, err := parsePluginJSON([]byte(`{"schema_version":2,"name":"legacy","version":"1.0.0","type":"custom","description":"Legacy","capabilities":{"discovery":true}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !manifest.CanRunCapability("discovery", "local") {
		t.Fatal("legacy local capability was rejected")
	}
	if manifest.CanRunCapability("discovery", "hosted") {
		t.Fatal("legacy capability entered hosted execution without a contract")
	}
}
