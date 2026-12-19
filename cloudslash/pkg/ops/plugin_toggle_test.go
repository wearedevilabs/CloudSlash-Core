// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package ops

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSetPluginEnabled(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLOUDSLASH_HOME", filepath.Join(home, ".cloudslash"))

	pluginDir := filepath.Join(home, ".cloudslash", "plugins", "demo")
	if err := os.MkdirAll(pluginDir, 0755); err != nil {
		t.Fatalf("mkdir plugin dir: %v", err)
	}
	binPath := filepath.Join(pluginDir, "cloudslash-plugin-demo")
	if err := os.WriteFile(binPath, []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatalf("write plugin bin: %v", err)
	}

	if err := SetPluginEnabled("demo", false); err != nil {
		t.Fatalf("disable plugin: %v", err)
	}
	disabledFile := filepath.Join(pluginDir, ".disabled")
	if _, err := os.Stat(disabledFile); err != nil {
		t.Fatalf("expected .disabled marker to exist: %v", err)
	}

	if err := SetPluginEnabled("demo", true); err != nil {
		t.Fatalf("enable plugin: %v", err)
	}
	if _, err := os.Stat(disabledFile); !os.IsNotExist(err) {
		t.Fatalf("expected .disabled marker to be removed, stat err=%v", err)
	}

	if err := SetPluginEnabled("nonexistent", false); err == nil {
		t.Fatalf("expected error for nonexistent plugin")
	}
}
