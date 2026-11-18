// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package auth manages the local CloudSlash Horizon session token.
//
// The CLI persists a single JWT to ~/.cloudslash/auth.json after a successful
// `cs login` and reads it back on every command that needs to talk to Horizon.
// No credentials are stored anywhere else; this file is the single source of
// truth for the active session.
package auth

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// ErrNotLoggedIn is returned by LoadToken when no session has been established
// yet (or the token file has been removed).
var ErrNotLoggedIn = errors.New("not logged in: run 'cs login' first")

// Permission is a granular capability that a Role may hold. Permissions are
// simple strings so the CLI and Horizon backend stay in lock-step without a
// shared schema dependency.
type Permission string

// PermManagePlugins grants the ability to publish and manage plugins in the
// public CloudSlash registry. This is reserved for org admins.
const PermManagePlugins Permission = "manage_plugins"

// AuthToken is the persisted Horizon session. It mirrors the fields Horizon
// hands back during the OAuth callback (see runLogin).
type AuthToken struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	Email        string    `json:"email"`
	OrgID        string    `json:"org_id"`
	Role         string    `json:"role,omitempty"`
	ExpiresAt    time.Time `json:"expires_at"`
}

// tokenPath resolves the on-disk location of the session file. It lives under
// ~/.cloudslash so the rest of the CLI's state (scans, approvals, plugins)
// stays co-located with the credential.
func tokenPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".cloudslash", "auth.json"), nil
}

// SaveToken writes the session token to disk, creating the parent directory
// with restrictive permissions if it does not yet exist.
func SaveToken(token AuthToken) error {
	path, err := tokenPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(token, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// LoadToken reads the persisted session token. It returns ErrNotLoggedIn when
// no token file exists, so callers can distinguish "never logged in" from
// "file corrupt".
func LoadToken() (AuthToken, error) {
	path, err := tokenPath()
	if err != nil {
		return AuthToken{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return AuthToken{}, ErrNotLoggedIn
		}
		return AuthToken{}, err
	}
	var token AuthToken
	if err := json.Unmarshal(data, &token); err != nil {
		return AuthToken{}, err
	}
	return token, nil
}

// ClearToken removes the session file. It is a no-op (and returns nil) when
// there is no session to remove, so `cs logout` is safe to run repeatedly.
func ClearToken() error {
	path, err := tokenPath()
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// IsLoggedIn reports whether a valid, non-expired session currently exists.
func IsLoggedIn() bool {
	token, err := LoadToken()
	if err != nil {
		return false
	}
	return token.AccessToken != "" && time.Now().Before(token.ExpiresAt)
}

// HasPermission reports whether the given role holds the requested permission.
// Role→permission mapping is intentionally minimal and mirrors Horizon's RBAC:
// only the "admin" role may publish plugins.
func HasPermission(role string, perm Permission) bool {
	switch perm {
	case PermManagePlugins:
		return role == "admin"
	default:
		return false
	}
}
