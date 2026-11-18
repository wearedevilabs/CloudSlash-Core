package core

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestProviderNeutralNumericRule(t *testing.T) {
	input := fixture()
	input.Resources[0].Properties = json.RawMessage(`{"cost_usd_mo":9007199254740993}`)
	input.Resources[1].Properties = json.RawMessage(`{"cost_usd_mo":9007199254740992}`)
	snapshot, err := Ingest(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	profile := Profile{ID: "neutral", Version: "1", Rules: []Rule{{ID: "high-spend", Version: "1",
		Property: "cost_usd_mo", Equals: json.RawMessage(`9.007199254740992e15`), Operator: "gt",
		Category: "spend", Severity: "high", Title: "High monthly spend"}}}
	analysis, err := Analyze(context.Background(), snapshot, profile, nil)
	if err != nil || len(analysis.Findings) != 1 || analysis.Findings[0].CRN != input.Resources[0].CRN ||
		analysis.Findings[0].Action != nil {
		t.Fatalf("numeric analysis: %+v, %v", analysis, err)
	}
	profile.Rules[0].Operator = "gte"
	analysis, err = Analyze(context.Background(), snapshot, profile, nil)
	if err != nil || len(analysis.Findings) != 2 {
		t.Fatalf("inclusive numeric analysis: %+v, %v", analysis, err)
	}
}

func TestNumericRuleRejectsInvalidThresholdAndObservation(t *testing.T) {
	profile := Profile{ID: "neutral", Version: "1", Rules: []Rule{{ID: "risk", Version: "1",
		Property: "score", Equals: json.RawMessage(`"high"`), Operator: "gt",
		Category: "risk", Severity: "high", Title: "High risk"}}}
	if _, _, err := canonicalProfile(profile); err == nil {
		t.Fatal("accepted text threshold for ordered comparison")
	}
	profile.Rules[0].Equals = json.RawMessage(`1e1001`)
	if _, _, err := canonicalProfile(profile); err == nil {
		t.Fatal("accepted unbounded numeric exponent")
	}
	profile.Rules[0].Equals = json.RawMessage(`1`)
	profile.Rules[0].Operator = "contains"
	if _, _, err := canonicalProfile(profile); err == nil {
		t.Fatal("accepted unsupported operator")
	}
	profile.Rules[0].Operator = "gt"
	input := fixture()
	input.Resources[0].Properties = json.RawMessage(`{"score":"unknown"}`)
	snapshot, err := Ingest(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Analyze(context.Background(), snapshot, profile, nil); err == nil || !strings.Contains(err.Error(), "numeric comparison") {
		t.Fatalf("nonnumeric observation did not fail closed: %v", err)
	}
}

func TestNumericEqualityUsesValueRatherThanJSONSpelling(t *testing.T) {
	matched, err := ruleMatches(Rule{Equals: json.RawMessage(`1000`)}, json.RawMessage(`1e3`))
	if err != nil || !matched {
		t.Fatalf("equivalent JSON numbers differ: %v, %v", matched, err)
	}
	matched, err = ruleMatches(Rule{Equals: json.RawMessage(`9007199254740993`)}, json.RawMessage(`9007199254740992`))
	if err != nil || matched {
		t.Fatalf("distinct large JSON numbers collapsed: %v, %v", matched, err)
	}
}

func TestSourceScopedRuleSkipsOtherSourcesBeforeTypeCheck(t *testing.T) {
	input := fixture()
	input.Resources[0].Properties = json.RawMessage(`{"score":"unavailable"}`)
	input.Resources[1].Properties = json.RawMessage(`{"score":90}`)
	snapshot, err := Ingest(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	profile := Profile{ID: "neutral", Version: "1", Rules: []Rule{{
		ID: "score", Version: "1", Source: "source-a", Property: "score", Equals: json.RawMessage(`80`),
		Operator: "gte", Category: "risk", Severity: "high", Title: "High score",
	}}}
	analysis, err := Analyze(context.Background(), snapshot, profile, nil)
	if err != nil || len(analysis.Findings) != 1 || analysis.Findings[0].CRN != input.Resources[1].CRN {
		t.Fatalf("source-scoped analysis: %+v, %v", analysis, err)
	}
	profile.Rules[0].Source = "source b"
	if _, _, err := canonicalProfile(profile); err == nil {
		t.Fatal("accepted invalid source selector")
	}
}
