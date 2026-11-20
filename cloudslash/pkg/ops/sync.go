// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package ops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/auth"
	"github.com/DrSkyle/cloudslash/v2/pkg/config"
)

// SyncSchemaVersion is the version of the sync payload envelope. Bump it
// whenever the envelope shape changes so the SaaS and the CLI can drift:
// the server rejects unknown versions instead of mis-parsing them.
const SyncSchemaVersion = "1"

// SyncPayload is the envelope posted to the Horizon /v1/sync endpoint.
// Snapshot carries the raw bytes from latest.json so we never re-encode
// what the scanner already serialised — avoids precision loss and keeps
// the server's schema independent of the CLI's internal types.
type SyncPayload struct {
	SchemaVersion string          `json:"schema_version"`
	SyncedAt      string          `json:"synced_at"`
	Provider      string          `json:"provider"`
	Snapshot      json.RawMessage `json:"snapshot"`
}

// SyncInput parameterizes the Sync operation.
type SyncInput struct {
	DryRun bool   // build the payload but do not send it
	APIURL string // Horizon API base URL; empty uses config.HorizonAPIURL()
}

// SyncResult reports what the Sync operation did.
type SyncResult struct {
	DryRun       bool   // payload was built but not sent
	Payload      []byte // the payload JSON (pretty-printed for dry-run)
	SnapshotID   string // server-assigned snapshot id on success
	ScanJobID    string // server-assigned Core scan import job id, if canonical snapshot was accepted
	DashboardURL string // where to view the synced snapshot
	StatusCode   int    // HTTP status of the sync attempt

	NotLoggedIn bool // no session on this machine; nothing attempted
	Expired     bool // session token expired; nothing sent
	NoScanData  bool // no local snapshot to sync
}

// latestSnapshotPath resolves the on-disk location of the last scan snapshot.
func latestSnapshotPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".cloudslash", "state", "latest.json"), nil
}

// Sync pushes the most recent local scan snapshot to CloudSlash Horizon.
// Soft states (not logged in, expired session, no scan data) are reported
// on the result rather than as errors; only hard failures (I/O, encoding,
// network, unexpected HTTP responses) come back as errors.
func Sync(ctx context.Context, in SyncInput) (*SyncResult, error) {
	res := &SyncResult{DryRun: in.DryRun}

	// --- Auth gate -------------------------------------------------------
	token, err := auth.LoadToken()
	if errors.Is(err, auth.ErrNotLoggedIn) {
		res.NotLoggedIn = true
		return res, nil
	}
	if err != nil {
		return nil, fmt.Errorf("loading auth token: %w", err)
	}

	// Local expiry check keeps us from burning an HTTP round-trip for a
	// token that Horizon will reject on arrival anyway.
	if !auth.IsLoggedIn() {
		res.Expired = true
		return res, nil
	}

	// --- Load latest scan state -------------------------------------------
	statePath, err := latestSnapshotPath()
	if err != nil {
		return nil, fmt.Errorf("resolving home directory: %w", err)
	}
	rawSnapshot, err := os.ReadFile(statePath)
	if errors.Is(err, os.ErrNotExist) {
		res.NoScanData = true
		return res, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading scan state: %w", err)
	}

	// --- Build payload -----------------------------------------------------
	payload := SyncPayload{
		SchemaVersion: SyncSchemaVersion,
		SyncedAt:      time.Now().UTC().Format(time.RFC3339),
		Provider:      ExtractSyncProvider(rawSnapshot),
		Snapshot:      json.RawMessage(rawSnapshot),
	}

	if in.DryRun {
		pretty, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			return nil, fmt.Errorf("marshalling payload for dry-run: %w", err)
		}
		res.Payload = pretty
		return res, nil
	}

	// --- POST to Horizon /v1/sync -----------------------------------------
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encoding sync payload: %w", err)
	}

	apiURL := in.APIURL
	if apiURL == "" {
		apiURL = config.HorizonAPIURL()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL+"/v1/sync", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("building request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("sending sync request: %w", err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	res.StatusCode = resp.StatusCode

	switch resp.StatusCode {
	case http.StatusOK, http.StatusCreated:
		res.SnapshotID = ExtractSnapshotID(respBody)
		res.DashboardURL = config.HorizonAppURL() + "/#/Dashboard"
		// Also queue the canonical Core snapshot into /v1/scans/import so it
		// immediately powers Overview, Infrastructure, Findings, and Plans.
		if jobID := importCanonicalSnapshot(ctx, client, apiURL, token.AccessToken, rawSnapshot); jobID != "" {
			res.ScanJobID = jobID
		}
	case http.StatusUnauthorized:
		res.Expired = true
	default:
		return res, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(respBody))
	}
	return res, nil
}

// importCanonicalSnapshot submits the embedded canonical core.Snapshot (if
// present) to POST /v1/scans/import. Best-effort: older Horizon deployments or
// quota limits never break the primary /v1/sync flow.
func importCanonicalSnapshot(ctx context.Context, client *http.Client, apiURL, accessToken string, rawSnapshot []byte) string {
	var envelope struct {
		CoreDigest        string          `json:"core_digest"`
		CanonicalSnapshot json.RawMessage `json:"canonical_snapshot"`
	}
	if err := json.Unmarshal(rawSnapshot, &envelope); err != nil || len(envelope.CanonicalSnapshot) == 0 {
		return ""
	}
	importBody, err := json.Marshal(struct {
		Snapshot json.RawMessage `json:"snapshot"`
	}{Snapshot: envelope.CanonicalSnapshot})
	if err != nil {
		return ""
	}
	key := "cli-sync-" + envelope.CoreDigest
	if len(key) > 120 {
		key = key[:120]
	}
	if envelope.CoreDigest == "" {
		key = fmt.Sprintf("cli-sync-%d", time.Now().UnixNano())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL+"/v1/scans/import", bytes.NewReader(importBody))
	if err != nil {
		return ""
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", key)
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return ""
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var out struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(body, &out) == nil {
		return out.ID
	}
	return ""
}

// ExtractSyncProvider plucks the "provider" key from a snapshot JSON blob.
// Falls back to "unknown" on any parse failure so a malformed snapshot
// field never blocks the sync.
func ExtractSyncProvider(raw []byte) string {
	var envelope struct {
		Provider string `json:"provider"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil || envelope.Provider == "" {
		return "unknown"
	}
	return envelope.Provider
}

// ExtractSnapshotID plucks the "snapshot_id" key from a Horizon response
// body. Returns an empty string if the field is absent.
func ExtractSnapshotID(raw []byte) string {
	var resp struct {
		SnapshotID string `json:"snapshot_id"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return ""
	}
	return resp.SnapshotID
}
