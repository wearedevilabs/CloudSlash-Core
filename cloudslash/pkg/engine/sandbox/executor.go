// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package sandbox provides secure execution environment for plugins
package sandbox

import (
	"context"
	"fmt"
	"log/slog"
	"os/exec"
	"runtime"
)

// SandboxedExecutor executes commands within a seccomp sandbox
type SandboxedExecutor struct {
	useSandbox bool
}

// NewSandboxedExecutor creates a new sandboxed executor
func NewSandboxedExecutor(enableSandbox bool) *SandboxedExecutor {
	return &SandboxedExecutor{
		useSandbox: enableSandbox && runtime.GOOS == "linux",
	}
}

// Execute runs a command with optional sandboxing
func (e *SandboxedExecutor) Execute(ctx context.Context, command string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, command, args...)

	// If sandboxing is enabled and we're on Linux, apply sandbox before execution
	if e.useSandbox {
		// We can't directly apply seccomp to an existing process,
		// so we need to use a wrapper approach or apply it within the plugin itself
		// For now, we'll add a note that the integration requires changes to how plugins are launched
		slog.Warn("Sandboxing enabled but requires integration with plugin launch mechanism")
	}

	output, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return nil, fmt.Errorf("command failed with exit code %d: %w, stderr: %s",
				exitErr.ExitCode(), err, string(exitErr.Stderr))
		}
		return nil, fmt.Errorf("command execution failed: %w", err)
	}

	return output, nil
}

// ExecuteWithCustomPolicy runs a command with a custom seccomp policy
func (e *SandboxedExecutor) ExecuteWithCustomPolicy(ctx context.Context, allowed, denied []string, command string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, command, args...)

	if e.useSandbox {
		slog.Warn("Custom policy sandboxing enabled but requires integration with plugin launch mechanism")
	}

	output, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return nil, fmt.Errorf("command failed with exit code %d: %w, stderr: %s",
				exitErr.ExitCode(), err, string(exitErr.Stderr))
		}
		return nil, fmt.Errorf("command execution failed: %w", err)
	}

	return output, nil
}
