// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors
//
//go:build linux && cgo && seccomp
// +build linux,cgo,seccomp

package sandbox

import (
	"runtime"
	"testing"
)

func TestNewSandboxWithDefaultPolicy(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("seccomp tests can only run on Linux")
	}

	sandbox, err := NewSandbox(nil)
	if err != nil {
		t.Fatalf("Failed to create sandbox with default policy: %v", err)
	}

	if sandbox == nil {
		t.Fatal("Expected sandbox instance, got nil")
	}

	if sandbox.policy == nil {
		t.Fatal("Expected policy to be set")
	}
}

func TestNewSandboxWithCustomPolicy(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("seccomp tests can only run on Linux")
	}

	allowed := []string{"read", "write"}
	denied := []string{"mount"}

	sandbox, err := WithCustomPolicy(allowed, denied)
	if err != nil {
		t.Fatalf("Failed to create sandbox with custom policy: %v", err)
	}

	if sandbox == nil {
		t.Fatal("Expected sandbox instance, got nil")
	}

	if len(sandbox.policy.Allowed) == 0 {
		t.Error("Expected allowed syscalls to be set")
	}

	if len(sandbox.policy.Denied) == 0 {
		t.Error("Expected denied syscalls to be set")
	}
}

func TestNewSandboxWithPluginDefaults(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("seccomp tests can only run on Linux")
	}

	sandbox, err := WithPluginDefaults()
	if err != nil {
		t.Fatalf("Failed to create sandbox with plugin defaults: %v", err)
	}

	if sandbox == nil {
		t.Fatal("Expected sandbox instance, got nil")
	}

	if len(sandbox.policy.Allowed) == 0 {
		t.Error("Expected allowed syscalls to be set")
	}

	if len(sandbox.policy.Denied) == 0 {
		t.Error("Expected denied syscalls to be set")
	}
}

func TestBuildFilter(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("seccomp tests can only run on Linux")
	}

	sandbox, err := WithPluginDefaults()
	if err != nil {
		t.Fatalf("Failed to create sandbox: %v", err)
	}

	if sandbox.filter == nil {
		t.Error("Expected filter to be built")
	}
}

func TestFallbackBehavior(t *testing.T) {
	// This test would verify that when seccomp fails to initialize,
	// the system falls back gracefully
	// Since we're testing the actual implementation, we'll verify
	// that our error handling works correctly

	if runtime.GOOS != "linux" {
		t.Skip("seccomp tests can only run on Linux")
	}

	// Test with invalid syscall names (should be handled gracefully)
	policy := &SyscallPolicy{
		Allowed:       []string{"nonexistent_syscall"},
		Denied:        []string{"another_invalid_syscall"},
		DefaultAction: ActionDeny,
	}

	sandbox, err := NewSandbox(policy)
	if err != nil {
		t.Fatalf("Should handle invalid syscall names gracefully: %v", err)
	}

	if sandbox == nil {
		t.Fatal("Expected sandbox instance even with invalid syscalls")
	}
}
