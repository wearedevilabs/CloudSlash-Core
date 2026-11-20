// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package ops

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestListHorizonPlans_NoSession(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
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
