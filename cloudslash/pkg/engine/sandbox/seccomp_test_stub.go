// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors
//
//go:build !linux || !cgo || !seccomp
// +build !linux !cgo !seccomp

package sandbox

import (
	"runtime"
	"testing"
)

func TestNewSandboxOnNonLinux(t *testing.T) {
	_, err := NewSandbox(nil)

	expectedMsg := runtime.GOOS
	if err.Error() != "seccomp-BPF sandboxing is only supported on Linux, current OS: "+expectedMsg {
		t.Errorf("Expected error message to contain OS info, got: %v", err)
	}
}

func TestWithCustomPolicyOnNonLinux(t *testing.T) {
	_, err := WithCustomPolicy([]string{"read"}, []string{"mount"})

	expectedMsg := runtime.GOOS
	if err.Error() != "seccomp-BPF sandboxing is only supported on Linux, current OS: "+expectedMsg {
		t.Errorf("Expected error message to contain OS info, got: %v", err)
	}
}

func TestApplyOnNonLinux(t *testing.T) {
	s := &Sandbox{}
	err := s.Apply()

	expectedMsg := runtime.GOOS
	if err.Error() != "seccomp-BPF sandboxing is only supported on Linux, current OS: "+expectedMsg {
		t.Errorf("Expected error message to contain OS info, got: %v", err)
	}
}
