// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package audit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLogAction_WritesAuditEntry verifies that a log entry is appended to the
// per-user audit log. The HOME env var is redirected to a temp dir so the test
// never writes to the developer's real home directory.
func TestLogAction_WritesAuditEntry(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	LogAction("remediate", "crn:devi:aws:us-east-1:ec2:instance:123456789:i-1", "ec2_instance", 123.45, "idle")

	logPath := filepath.Join(home, ".cloudslash", "audit.log")
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("audit.log not written: %v", err)
	}
	entry := string(data)
	if !strings.Contains(entry, "remediate") {
		t.Errorf("entry missing action: %s", entry)
	}
	if !strings.Contains(entry, "123.45") {
		t.Errorf("entry missing cost: %s", entry)
	}
	if !strings.Contains(entry, "i-1") {
		t.Errorf("entry missing resource: %s", entry)
	}
}

// TestLogAction_AppendsToExistingLog verifies repeated calls append rather
// than truncate.
func TestLogAction_AppendsToExistingLog(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	LogAction("scan", "crn:devi:aws:us-east-1:ec2:instance:123456789:i-1", "ec2_instance", 10, "first")
	LogAction("remediate", "crn:devi:aws:us-east-1:ec2:instance:123456789:i-2", "ec2_instance", 20, "second")

	logPath := filepath.Join(home, ".cloudslash", "audit.log")
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) != 2 {
		t.Errorf("expected 2 audit lines (append semantics), got %d", len(lines))
	}
}
