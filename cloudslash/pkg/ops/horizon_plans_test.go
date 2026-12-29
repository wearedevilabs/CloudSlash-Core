// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package ops

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	sdkcrn "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

func TestListHorizonPlans_NoSession(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	res, err := ListHorizonPlans(context.Background(), "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.NotLoggedIn {
		t.Fatal("expected NotLoggedIn=true when no session exists")
	}
}

func TestListHorizonPlans_Success(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := saveTestToken(t, home); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/plans" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"plans":[{"id":"plan-123","status":"completed","execution_state":"pending_execution"}]}`))
	}))
	defer srv.Close()

	res, err := ListHorizonPlans(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("ListHorizonPlans failed: %v", err)
	}
	if len(res.Plans) != 1 || res.Plans[0].ID != "plan-123" || res.Plans[0].ExecutionState != "pending_execution" {
		t.Fatalf("unexpected plans result: %+v", res.Plans)
	}
}

func TestSyncBridgesCanonicalSnapshotToScansImport(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := saveTestToken(t, home); err != nil {
		t.Fatal(err)
	}

	g := graph.NewGraph()
	defer g.CloseAndWait()
	c, err := sdkcrn.Parse("crn:devi:acme:us-east:storage:volume:acct:vol-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := g.AddNode(c, map[string]interface{}{"state": "available"}); err != nil {
		t.Fatal(err)
	}
	g.Sync()
	if err := SaveSnapshot(g); err != nil {
		t.Fatalf("SaveSnapshot failed: %v", err)
	}

	var syncCalled, importCalled bool
	var importKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/sync":
			syncCalled = true
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"snapshot_id":"snap_abc"}`))
		case "/v1/scans/import":
			importCalled = true
			importKey = r.Header.Get("Idempotency-Key")
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"id":"job_xyz"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	res, err := Sync(context.Background(), SyncInput{APIURL: srv.URL})
	if err != nil {
		t.Fatalf("Sync failed: %v", err)
	}
	if !syncCalled || !importCalled {
		t.Fatalf("expected both /v1/sync (%v) and /v1/scans/import (%v) to be called", syncCalled, importCalled)
	}
	if importKey == "" {
		t.Fatal("expected Idempotency-Key header on /v1/scans/import")
	}
	if res.SnapshotID != "snap_abc" || res.ScanJobID != "job_xyz" {
		t.Fatalf("unexpected SyncResult: %+v", res)
	}
}
