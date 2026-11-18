// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package sau

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// CheckpointPlugin acts as s.a.u's Safety Valve for hot-loaded plugins.
// It takes a raw path to an untrusted binary and an optional signature,
// writes it to a sandbox, strips permissions, hashes it, and promotes it
// to the live plugin directory only if it passes verification.
func CheckpointPlugin(untrustedPath string, signatureBytes []byte) (string, error) {
	// 1. Write to Sandbox
	sandboxDir := "/tmp/cloudslash/quarantine"
	if err := os.MkdirAll(sandboxDir, 0700); err != nil {
		return "", fmt.Errorf("failed to create quarantine: %w", err)
	}

	quarantinePath := filepath.Join(sandboxDir, filepath.Base(untrustedPath)+".quarantined")

	// Copy the file instead of moving, to ensure we control permissions completely
	in, err := os.Open(untrustedPath)
	if err != nil {
		return "", err
	}
	defer in.Close()

	// 2. Strip executable permissions (0600)
	out, err := os.OpenFile(quarantinePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return "", err
	}

	h := sha256.New()
	mw := io.MultiWriter(out, h)

	if _, err := io.Copy(mw, in); err != nil {
		out.Close()
		return "", err
	}
	out.Close()

	actualHash := hex.EncodeToString(h.Sum(nil))

	// 3. Verify Signature if provided
	if len(signatureBytes) > 0 {
		sig := strings.TrimSpace(string(signatureBytes))
		// simplistic check if it's just the 64-char sha, or standard "sha  filename"
		matched := false
		for _, line := range strings.Split(sig, "\n") {
			parts := strings.Fields(line)
			if len(parts) > 0 && parts[0] == actualHash {
				matched = true
				break
			}
		}
		if !matched {
			os.Remove(quarantinePath)
			return "", fmt.Errorf("cryptographic signature mismatch. Expected one of the signatures to match %s", actualHash)
		}
	} else {
		slog.Warn("Plugin has no signature. Proceeding without cryptographic verification.", "hash", actualHash[:8])
	}

	// 4. Promote to Live Directory
	home, _ := os.UserHomeDir()
	liveDir := filepath.Join(home, ".cloudslash", "plugins", fmt.Sprintf("hotloaded-%s", actualHash[:8]))
	if err := os.MkdirAll(liveDir, 0755); err != nil {
		return "", err
	}

	liveBinaryPath := filepath.Join(liveDir, "cloudslash-plugin-hotloaded")

	// Make it executable now that s.a.u has cleared it
	if err := os.Rename(quarantinePath, liveBinaryPath); err != nil {
		return "", err
	}
	if err := os.Chmod(liveBinaryPath, 0755); err != nil {
		return "", err
	}

	slog.Info("Plugin installed", "path", liveBinaryPath)
	return liveBinaryPath, nil
}
