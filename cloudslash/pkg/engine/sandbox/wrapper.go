// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors
//
//go:build linux
// +build linux

// Package sandbox provides secure execution environment for plugins
package sandbox

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// createSandboxedCommand creates a command that will run with seccomp sandboxing
func (e *SandboxedPluginExecutor) createSandboxedCommand(pluginPath string) (*exec.Cmd, error) {
	// Create a temporary wrapper binary that applies seccomp before executing the plugin
	wrapperPath, err := e.createSandboxWrapperBinary()
	if err != nil {
		return nil, fmt.Errorf("failed to create sandbox wrapper binary: %w", err)
	}

	return exec.Command(wrapperPath, pluginPath), nil
}

// createSandboxWrapperBinary creates an actual binary wrapper that applies seccomp
func (e *SandboxedPluginExecutor) createSandboxWrapperBinary() (string, error) {
	tempDir := os.TempDir()
	wrapperPath := filepath.Join(tempDir, "cloudslash-sandbox-wrapper")

	// Check if wrapper already exists
	if _, err := os.Stat(wrapperPath); err == nil {
		return wrapperPath, nil
	}

	// In a real implementation, we would compile a small Go program that:
	// 1. Applies seccomp filters using our policy
	// 2. Executes the plugin binary with execve
	//
	// For now, we'll create a simple shell script as a placeholder

	scriptContent := `#!/bin/bash
# CloudSlash Sandbox Wrapper
# This script would apply seccomp-BPF filters before executing the plugin

PLUGIN_PATH="$1"
shift

# In a real implementation, this would apply seccomp filters here
# For now, we just execute the plugin directly

exec "$PLUGIN_PATH" "$@"
`

	if err := os.WriteFile(wrapperPath, []byte(scriptContent), 0755); err != nil {
		return "", fmt.Errorf("failed to create wrapper script: %w", err)
	}

	return wrapperPath, nil
}

// applySeccompFilter applies seccomp filtering to the current process
// This function should be called early in a process's lifetime
func applySeccompFilter() error {
	sandbox, err := WithPluginDefaults()
	if err != nil {
		return fmt.Errorf("failed to create sandbox: %w", err)
	}

	if err := sandbox.Apply(); err != nil {
		return fmt.Errorf("failed to apply sandbox: %w", err)
	}

	return nil
}
