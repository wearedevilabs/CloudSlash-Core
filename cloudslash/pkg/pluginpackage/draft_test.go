package pluginpackage

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDraftRejectsCapabilityChangesAndInvalidFixtures(t *testing.T) {
	draft, err := NewPolicyDraft("demo", "example/demo")
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"profile", "fixtures"} {
		t.Run(field, func(t *testing.T) {
			bad := draft
			if field == "profile" {
				bad.Profile = strings.Replace(bad.Profile, `"rules":`, `"entrypoints":{"binary":{}},"rules":`, 1)
			} else {
				bad.Fixtures = `{"schema_version":1,"cases":[]}`
			}
			path := filepath.Join(t.TempDir(), "project")
			if err := CreatePolicyDraft(context.Background(), path, "demo", "example/demo", bad); err == nil {
				t.Fatal("accepted invalid draft")
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatal("wrote invalid draft")
			}
		})
	}
}

func TestAssistantAdapterAndRedirectProtection(t *testing.T) {
	draft, _ := NewPolicyDraft("demo", "example/demo")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("missing configured authentication")
		}
		var body struct {
			SchemaVersion int         `json:"schema_version"`
			Request       string      `json:"request"`
			Draft         PolicyDraft `json:"draft"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body.SchemaVersion != 1 || body.Request != "improve title" || body.Draft.Profile != draft.Profile {
			t.Error("wrong draft request")
		}
		json.NewEncoder(w).Encode(draft)
	}))
	defer server.Close()
	result, err := SuggestPolicy(context.Background(), server.URL, "test-token", "improve title", draft)
	if err != nil || !reflect.DeepEqual(result, draft) {
		t.Fatalf("adapter result: %v", err)
	}
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, server.URL, 307) }))
	defer redirect.Close()
	if _, err := SuggestPolicy(context.Background(), redirect.URL, "test-token", "change", draft); err == nil {
		t.Fatal("followed redirect")
	}
	if _, err := SuggestPolicy(context.Background(), "http://remote.invalid/ai", "", "change", draft); err == nil {
		t.Fatal("accepted remote cleartext")
	}
}

func TestAssistantCancellationAndMalformedResponse(t *testing.T) {
	draft, _ := NewPolicyDraft("demo", "example/demo")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"profile":"x","fixtures":"y","run":"shell"}`))
	}))
	defer server.Close()
	if _, err := SuggestPolicy(context.Background(), server.URL, "", "change", draft); err == nil {
		t.Fatal("accepted unknown response fields")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := SuggestPolicy(ctx, server.URL, "", "change", draft); err == nil {
		t.Fatal("ignored cancellation")
	}
}

func TestOrganizationDraftWithoutRepository(t *testing.T) {
	draft, err := NewPolicyDraft("org-rules", "")
	if err != nil {
		t.Fatal(err)
	}
	files, err := ExportPolicyDraft(context.Background(), "org-rules", "", draft)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := files["plugin.json"]; ok {
		t.Fatal("organization draft must not fabricate a publishable manifest")
	}
	if len(files["policies/review.json"]) == 0 {
		t.Fatal("missing validated rules")
	}
}
