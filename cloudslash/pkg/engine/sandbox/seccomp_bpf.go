// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors
//
//go:build linux && cgo && seccomp
// +build linux,cgo,seccomp

// Package sandbox provides seccomp-BPF sandboxing for plugin execution on Linux
package sandbox

import (
	"fmt"

	seccomp "github.com/seccomp/libseccomp-golang"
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
var DefaultAllowList = []string{
	"read", "write", "open", "close", "stat", "fstat", "lstat",
	"poll", "select", "mmap", "mprotect", "munmap", "brk",
	"rt_sigaction", "rt_sigprocmask", "sigaltstack",
	"access", "exit", "exit_group", "nanosleep",
	"getuid", "getgid", "geteuid", "getegid",
	"getpid", "getppid", "gettid",
	"fcntl", "ioctl",
	"uname", "arch_prctl",
	"set_tid_address", "set_robust_list",
	"prlimit64", "getrandom",
}

// DangerousSyscalls are explicitly blocked
var DangerousSyscalls = []string{
	"mount", "umount", "umount2",
	"ptrace", "reboot", "syslog",
	"iopl", "ioperm",
	"socket", "bind", "connect", "listen", "accept",
	"chroot", "kill", "tkill", "tgkill",
	"acct",
}

// Sandbox represents a seccomp-BPF sandbox
type Sandbox struct {
	policy *SyscallPolicy
	filter *seccomp.ScmpFilter
}

// NewSandbox creates a new sandbox with the specified policy
func NewSandbox(policy *SyscallPolicy) (*Sandbox, error) {
	if policy == nil {
		policy = &SyscallPolicy{
			Allowed:       DefaultAllowList,
			Denied:        DangerousSyscalls,
			DefaultAction: ActionDeny,
		}
	}

	s := &Sandbox{
		policy: policy,
	}

	if err := s.buildFilter(); err != nil {
		return nil, fmt.Errorf("failed to build seccomp filter: %w", err)
	}

	return s, nil
}

// buildFilter constructs the seccomp filter based on the policy
func (s *Sandbox) buildFilter() error {
	defaultAction := seccomp.ActErrno
	switch s.policy.DefaultAction {
	case ActionAllow:
		defaultAction = seccomp.ActAllow
	case ActionDeny:
		defaultAction = seccomp.ActKill
	case ActionErrno:
		defaultAction = seccomp.ActErrno
	}

	filter, err := seccomp.NewFilter(defaultAction)
	if err != nil {
		return fmt.Errorf("failed to create seccomp filter: %w", err)
	}

	// Add allowed syscalls
	for _, syscallName := range s.policy.Allowed {
		syscallID, err := seccomp.GetSyscallFromName(syscallName)
		if err != nil {
			// Skip unknown syscalls
			continue
		}

		if err := filter.AddRule(syscallID, seccomp.ActAllow); err != nil {
			return fmt.Errorf("failed to add rule for syscall %s: %w", syscallName, err)
		}
	}

	// Add denied syscalls
	for _, syscallName := range s.policy.Denied {
		syscallID, err := seccomp.GetSyscallFromName(syscallName)
		if err != nil {
			// Skip unknown syscalls
			continue
		}

		action := seccomp.ActErrno
		if s.policy.DefaultAction == ActionDeny {
			action = seccomp.ActKill
		}
		if action == defaultAction {
			continue
		}

		if err := filter.AddRule(syscallID, action); err != nil {
			return fmt.Errorf("failed to add deny rule for syscall %s: %w", syscallName, err)
		}
	}

	s.filter = filter
	return nil
}

// Apply applies the seccomp filter to the current process
func (s *Sandbox) Apply() error {
	if s.filter == nil {
		return fmt.Errorf("sandbox filter not initialized")
	}

	if err := s.filter.Load(); err != nil {
		return fmt.Errorf("failed to load seccomp filter: %w", err)
	}

	return nil
}

// WithCustomPolicy creates a sandbox with custom syscall policy
func WithCustomPolicy(allowed, denied []string) (*Sandbox, error) {
	policy := &SyscallPolicy{
		Allowed:       allowed,
		Denied:        denied,
		DefaultAction: ActionDeny,
	}

	return NewSandbox(policy)
}

// WithPluginDefaults creates a sandbox with defaults suitable for plugin execution
func WithPluginDefaults() (*Sandbox, error) {
	// Extended allow list for plugins that might need more syscalls
	pluginAllowList := append(DefaultAllowList, []string{
		"futex", "clone", "execve", "execveat",
		"getcwd", "chdir", "fchdir",
		"mkdir", "rmdir", "unlink", "unlinkat",
		"getdents", "getdents64",
		"readlink", "readlinkat",
		"clock_gettime", "clock_getres",
		"gettimeofday",
		"dup", "dup2", "dup3",
	}...)

	policy := &SyscallPolicy{
		Allowed:       pluginAllowList,
		Denied:        DangerousSyscalls,
		DefaultAction: ActionDeny,
	}

	return NewSandbox(policy)
}
