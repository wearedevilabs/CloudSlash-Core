// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package ops

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/auth"
)

func TestExtractSyncProvider(t *testing.T) {
	cases := []struct {
		name     string
		input    string
		expected string
	}{
		{"valid provider", `{"provider":"aws","resources":[]}`, "aws"},
		{"missing provider", `{"resources":[]}`, "unknown"},
		{"empty json", `{}`, "unknown"},
		{"invalid json", `{not-valid-json`, "unknown"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ExtractSyncProvider([]byte(tc.input)); got != tc.expected {
				t.Fatalf("expected %q, got %q", tc.expected, got)
			}
		})
	}
}

func TestExtractSnapshotID(t *testing.T) {
	cases := []struct {
		name     string
		input    string
		expected string
	}{
		{"valid snapshot_id", `{"snapshot_id":"snap_12345","status":"ok"}`, "snap_12345"},
		{"missing snapshot_id", `{"status":"ok"}`, ""},
		{"invalid json", `invalid`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ExtractSnapshotID([]byte(tc.input)); got != tc.expected {
				t.Fatalf("expected %q, got %q", tc.expected, got)
			}
		})
	}
}

func TestSync_NoSession(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("USERPROFILE", tempHome)

	res, err := Sync(context.Background(), SyncInput{})
	if err != nil {
		t.Fatalf("Sync without a session should not hard-fail: %v", err)
	}
	if !res.NotLoggedIn {
		t.Error("expected NotLoggedIn to be set")
	}
}

func TestSync_DryRun(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("USERPROFILE", tempHome)

	// Seed a valid session token and a local snapshot.
	if err := saveTestToken(t, tempHome); err != nil {
		t.Fatal(err)
	}
	stateDir := filepath.Join(tempHome, ".cloudslash", "state")
	if err := os.MkdirAll(stateDir, 0755); err != nil {
		t.Fatal(err)
	}
	snapshot := `{"provider":"aws","resources":[{"id":"res-1"}]}`
	if err := os.WriteFile(filepath.Join(stateDir, "latest.json"), []byte(snapshot), 0644); err != nil {
		t.Fatal(err)
	}

	res, err := Sync(context.Background(), SyncInput{DryRun: true})
	if err != nil {
		t.Fatalf("dry-run sync failed: %v", err)
	}
	if !res.DryRun || res.Payload == nil {
		t.Fatalf("expected dry-run payload, got %+v", res)
	}
	if want := `"schema_version": "1"`; !contains(res.Payload, want) {
		t.Errorf("payload missing %s: %s", want, res.Payload)
	}
	if want := `"provider": "aws"`; !contains(res.Payload, want) {
		t.Errorf("payload missing %s: %s", want, res.Payload)
	}
}

func TestSync_NoScanData(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("USERPROFILE", tempHome)

	if err := saveTestToken(t, tempHome); err != nil {
		t.Fatal(err)
	}

	res, err := Sync(context.Background(), SyncInput{})
	if err != nil {
		t.Fatalf("Sync without scan data should not hard-fail: %v", err)
	}
	if !res.NoScanData {
		t.Error("expected NoScanData to be set")
	}
}

func contains(haystack []byte, needle string) bool {
	return strings.Contains(string(haystack), needle)
}

// saveTestToken persists a valid, non-expired session under HOME.
func saveTestToken(t *testing.T, home string) error {
	t.Helper()
	return auth.SaveToken(auth.AuthToken{
		AccessToken: "test-token",
		Email:       "test@example.com",
		OrgID:       "org-1",
		ExpiresAt:   time.Now().Add(time.Hour),
	})
}
