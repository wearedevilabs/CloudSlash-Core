// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package auth

import (
	"os"
	"testing"
	"time"
)

func TestAuthFlow(t *testing.T) {
	// Use a temporary directory for the config folder so we don't overwrite user's actual config.
	tmp, err := os.MkdirTemp("", "cloudslash-auth-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmp)

	// Override TokenPath behaviour via setting HOME or similar if needed.
	// Since TokenPath uses os.UserHomeDir(), we override HOME environment variable for macOS/Linux.
	originalHome := os.Getenv("HOME")
	os.Setenv("HOME", tmp)
	os.Setenv("USERPROFILE", tmp)
	defer os.Setenv("HOME", originalHome)

	// Verify we are not initially logged in
	if IsLoggedIn() {
		t.Error("expected IsLoggedIn to be false initially")
	}

	_, err = LoadToken()
	if err == nil {
		t.Error("expected LoadToken to return error initially")
	}

	// Save token
	token := AuthToken{
		AccessToken:  "test-access-token",
		RefreshToken: "test-refresh-token",
		Email:        "user@cloudslash.dev",
		OrgID:        "test-org",
		ExpiresAt:    time.Now().Add(1 * time.Hour),
	}

	if err := SaveToken(token); err != nil {
		t.Fatalf("SaveToken failed: %v", err)
	}

	// Load token and verify contents
	loaded, err := LoadToken()
	if err != nil {
		t.Fatalf("LoadToken failed: %v", err)
	}

	if loaded.AccessToken != token.AccessToken || loaded.Email != token.Email || loaded.OrgID != token.OrgID {
		t.Errorf("loaded token mismatch. Got: %+v, Expected: %+v", loaded, token)
	}

	// Verify logged in status
	if !IsLoggedIn() {
		t.Error("expected IsLoggedIn to be true")
	}

	// Test Expired Token
	expiredToken := token
	expiredToken.ExpiresAt = time.Now().Add(-1 * time.Hour)
	if err := SaveToken(expiredToken); err != nil {
		t.Fatalf("SaveToken failed: %v", err)
	}

	if IsLoggedIn() {
		t.Error("expected IsLoggedIn to be false for expired token")
	}

	// Clear token
	if err := ClearToken(); err != nil {
		t.Fatalf("ClearToken failed: %v", err)
	}

	if IsLoggedIn() {
		t.Error("expected IsLoggedIn to be false after ClearToken")
	}
}
