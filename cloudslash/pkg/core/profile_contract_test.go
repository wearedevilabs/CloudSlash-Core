package core

import (
	"encoding/json"
	"testing"
)

func TestInventoryProfileDigestContract(t *testing.T) {
	_, sum, err := canonicalProfile(Profile{ID: "hosted-inventory", Version: "1", Rules: []Rule{}})
	if err != nil || sum != "sha256:bbb899fb3044dc6363a38e1b5b369df73e7ba55f29275b01692fe6d2ebdecf7b" {
		t.Fatalf("inventory profile digest drifted: %s, %v", sum, err)
	}
}

func TestNeutralRuleProfileDigestContract(t *testing.T) {
	_, sum, err := canonicalProfile(Profile{ID: "org:custom-lab:default", Version: "revision-1", Rules: []Rule{
		{ID: "z", Version: "1", Property: "state", Equals: json.RawMessage(`"idle"`), Category: "waste", Severity: "medium", Title: "Idle resource"},
		{ID: "a", Version: "1", Property: "health", Equals: json.RawMessage(`"degraded"`), Category: "risk", Severity: "high", Title: "Degraded resource"},
	}})
	if err != nil || sum != "sha256:4fe5a3387d24da1fb9b857dd1f7756c7316e6d677fabe27f38479cc52616613f" {
		t.Fatalf("neutral profile digest drifted: %s, %v", sum, err)
	}
}

func TestNumericRuleProfileDigestContract(t *testing.T) {
	_, sum, err := canonicalProfile(Profile{ID: "org:custom-lab:default", Version: "revision-2", Rules: []Rule{{
		ID: "spend", Version: "1", Property: "cost_usd_mo", Equals: json.RawMessage(`150.25`),
		Operator: "gte", Category: "spend", Severity: "medium", Title: "High monthly spend",
	}}})
	if err != nil || sum != "sha256:76bea73f2ed3853ca338d63db36f3fe4434531181ecac72ad194276f1ad1bbd2" {
		t.Fatalf("numeric profile digest: %s, %v", sum, err)
	}
}

func TestSourceScopedRuleProfileDigestContract(t *testing.T) {
	_, sum, err := canonicalProfile(Profile{ID: "org:custom-lab:default", Version: "revision-3", Rules: []Rule{{
		ID: "spend", Version: "1", Source: "noncloud-source", Property: "cost_usd_mo",
		Equals: json.RawMessage(`150.25`), Operator: "gte", Category: "spend",
		Severity: "medium", Title: "High monthly spend",
	}}})
	if err != nil || sum != "sha256:37c1988305d9f6f80f6616f3eaa41bb9d6a4be5aaee352f1120cdd7fff2e1026" {
		t.Fatalf("source-scoped profile digest drifted: %s, %v", sum, err)
	}
}
