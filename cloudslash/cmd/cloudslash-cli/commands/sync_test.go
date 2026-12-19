// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"testing"
)

func TestSync_NoSessionSucceeds(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("USERPROFILE", tempHome)

	oldDryRun := syncDryRun
	syncDryRun = false
	defer func() { syncDryRun = oldDryRun }()

	if err := runSync(SyncCmd, nil); err != nil {
		t.Fatalf("expected runSync to succeed without a session, got: %v", err)
	}
}
