package main

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/DrSkyle/cloudslash/v2/pkg/pluginpackage"
	"strings"
	"testing"
)

func TestAuthorExportsSameCoreFilesAndRejectsBadFixtures(t *testing.T) {
	ctx := context.Background()
	draft, err := pluginpackage.NewPolicyDraft("lab-review", "team/lab-review")
	if err != nil {
		t.Fatal(err)
	}
	req := request{Operation: "validate", Name: "lab-review", Repository: "team/lab-review", Draft: draft}
	raw, _ := json.Marshal(req)
	var out bytes.Buffer
	if err := run(ctx, bytes.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	var result struct {
		Files map[string]string `json:"files"`
	}
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	want, err := pluginpackage.ExportPolicyDraft(ctx, req.Name, req.Repository, draft)
	if err != nil {
		t.Fatal(err)
	}
	for path, data := range want {
		if result.Files[path] != string(data) {
			t.Fatalf("adapter drift at %s", path)
		}
	}
	// Keep valid JSON/schema, but lie about which fixture resources should match.
	req.Draft.Fixtures = strings.ReplaceAll(draft.Fixtures, `"want_crns": []`, `"want_crns": ["crn:devi:example-source:lab:observations:item::sample"]`)
	raw, _ = json.Marshal(req)
	out.Reset()
	if err := run(ctx, bytes.NewReader(raw), &out); err == nil {
		t.Fatal("accepted incorrect fixture expectations")
	}
	if out.Len() != 0 {
		t.Fatal("exported invalid draft")
	}
}
func TestAuthorRejectsUnknownOperationsAndExecutableFields(t *testing.T) {
	for _, raw := range []string{`{"operation":"publish"}`, `{"operation":"template","name":"lab","repository":"team/lab","command":"sh"}`, `{} {}`, strings.Repeat("x", (512<<10)+1)} {
		if run(context.Background(), strings.NewReader(raw), &bytes.Buffer{}) == nil {
			t.Fatal("accepted invalid request")
		}
	}
}
