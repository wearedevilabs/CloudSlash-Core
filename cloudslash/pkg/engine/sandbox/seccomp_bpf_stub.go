// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors
//
//go:build !linux || !cgo || !seccomp
// +build !linux !cgo !seccomp

// Package sandbox provides seccomp-BPF sandboxing for plugin execution on Linux
package sandbox

import (
	"fmt"
	"runtime"
)

// SyscallPolicy defines which syscalls are allowed or denied
type SyscallPolicy struct {
	Allowed       []string `json:"allowed,omitempty"`
	Denied        []string `json:"denied,omitempty"`
	DefaultAction Action   `json:"default_action"`
}

// Action represents the action to take for syscalls
type Action int

const (
	ActionAllow Action = iota
	ActionDeny
	ActionErrno
)

// DefaultAllowList contains syscalls generally needed by most programs
var DefaultAllowList = []string{}

// DangerousSyscalls are explicitly blocked
var DangerousSyscalls = []string{}

// Sandbox represents a seccomp-BPF sandbox
type Sandbox struct{}

// NewSandbox creates a new sandbox with the specified policy.
// Seccomp-BPF is Linux-only; this stub always returns an error on non-Linux builds.
func NewSandbox(policy *SyscallPolicy) (*Sandbox, error) {
	return nil, fmt.Errorf("seccomp-BPF sandboxing is only supported on Linux, current OS: %s", runtime.GOOS)
}

// Apply applies the seccomp filter to the current process
func (s *Sandbox) Apply() error {
	return fmt.Errorf("seccomp-BPF sandboxing is only supported on Linux, current OS: %s", runtime.GOOS)
}

// WithCustomPolicy creates a sandbox with custom syscall policy
func WithCustomPolicy(allowed, denied []string) (*Sandbox, error) {
	return nil, fmt.Errorf("seccomp-BPF sandboxing is only supported on Linux, current OS: %s", runtime.GOOS)
}

// WithPluginDefaults creates a sandbox with defaults suitable for plugin execution
func WithPluginDefaults() (*Sandbox, error) {
	return nil, fmt.Errorf("seccomp-BPF sandboxing is only supported on Linux, current OS: %s", runtime.GOOS)
}
