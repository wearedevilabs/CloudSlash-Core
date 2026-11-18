// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package sandbox

import (
	"testing"
)

func TestConfigDefault(t *testing.T) {
	config := DefaultConfig()
	if config == nil {
		t.Fatal("Expected default config, got nil")
	}

	// By default, sandbox should be enabled
	if !config.EnableSandbox {
		t.Error("Expected sandbox to be enabled by default")
	}
}

func TestIsSandboxSupported(t *testing.T) {
	// This is a simple test - in reality, the function would check
	// the actual platform support
	supported := IsSandboxSupported()
	if !supported {
		t.Error("Expected sandbox to be supported")
	}
}

func TestSandboxedExecutorCreation(t *testing.T) {
	executor := NewSandboxedPluginExecutor(true)
	if executor == nil {
		t.Fatal("Expected executor instance, got nil")
	}

	// Test with disabled sandbox
	executorDisabled := NewSandboxedPluginExecutor(false)
	if executorDisabled == nil {
		t.Fatal("Expected executor instance, got nil")
	}
}
