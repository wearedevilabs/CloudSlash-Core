// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package must provides helpers for operations that must succeed but whose
// failure should not crash the process. Instead of silently swallowing errors
// with `_, _ =`, these helpers log failures to structured stderr.
package must

import (
	"crypto/rand"
	"log/slog"
)

// AuditOrLog calls fn and logs any error. Use this instead of `_, _ = logger.Log(...)`
// to ensure audit failures are never silently swallowed.
func AuditOrLog(fn func() error, op string) {
	if err := fn(); err != nil {
		slog.Error("audit operation failed", "op", op, "error", err)
	}
}

// RandBytes wraps crypto/rand.Read with error logging instead of silent ignore.
func RandBytes(b []byte) error {
	if _, err := rand.Read(b); err != nil {
		slog.Error("crypto/rand.Read failed", "error", err)
		return err
	}
	return nil
}
