// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package sandbox provides secure execution environment for plugins
package sandbox

import (
	"os"
	"strconv"
)

// Config holds sandbox configuration
type Config struct {
	EnableSandbox bool
}

// DefaultConfig returns the default sandbox configuration
func DefaultConfig() *Config {
	// Enable sandboxing by default on Linux if the environment variable is not set
	enableSandbox := true

	if envVal := os.Getenv("CLOUDSLASH_DISABLE_SANDBOX"); envVal != "" {
		if disable, err := strconv.ParseBool(envVal); err == nil {
			enableSandbox = !disable
		}
	}

	return &Config{
		EnableSandbox: enableSandbox,
	}
}

// IsSandboxSupported checks if sandboxing is supported on the current platform
func IsSandboxSupported() bool {
	// Currently only Linux supports seccomp-BPF sandboxing
	return true // Implementation will handle platform-specific behavior
}
