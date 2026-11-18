// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package audit

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"
)

// LogAction appends a single human-readable line to the per-user audit
// log (~/.cloudslash/audit.log). Failures are logged rather than returned so
// callers don't need to handle a discarded error; this keeps the audit path
// best-effort by design.
func LogAction(action, resourceID, resourceType string, cost float64, reason string) {
	home, err := os.UserHomeDir()
	if err != nil {
		slog.Warn("audit: cannot resolve home dir", "error", err)
		return
	}

	logDir := filepath.Join(home, ".cloudslash")
	// MkdirAll is idempotent, so it replaces the racy Stat+Mkdir pair.
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		slog.Warn("audit: cannot create log directory", "error", err)
		return
	}

	f, err := os.OpenFile(filepath.Join(logDir, "audit.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		slog.Warn("audit: cannot open log file", "error", err)
		return
	}
	defer f.Close()

	// Format: [DATE] ACTION RESOURCE COST REASON
	entry := fmt.Sprintf("[%s] %s %s (%s) - Savings: $%.2f/mo - Reason: %s\n",
		time.Now().Format(time.RFC3339),
		action,
		resourceID,
		resourceType,
		cost,
		reason,
	)

	if _, err := f.WriteString(entry); err != nil {
		slog.Warn("audit: log write failed", "error", err)
	}
}
