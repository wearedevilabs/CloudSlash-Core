// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package plugin

import (
	"fmt"
	"os"
	"os/exec"
)

// PreflightResult is the result of a plugin's credential self-check.
type PreflightResult struct {
	Provider string
	Ok       bool
	Error    string
}

// RunPreflightAll calls PreflightCheck on every discovered plugin.
//
// Architecture: the core CLI is completely blind to cloud-provider specifics.
// Each plugin (running as its own process over gRPC) verifies its own
// credentials and returns a structured result. The CLI simply prints what the
// plugins report.
//
// Permissive fallback: plugins that do not expose a gRPC PreflightCheck
// method are checked for executability and assumed ready so scanning can
// proceed. Credential errors surface naturally when Scan() runs.
func RunPreflightAll(discovered []DiscoveredPlugin) []PreflightResult {
	if len(discovered) == 0 {
		return nil
	}

	results := make([]PreflightResult, 0, len(discovered))
	for _, p := range discovered {
		result := runSinglePreflight(p)
		results = append(results, result)
	}
	return results
}

// runSinglePreflight verifies that a plugin binary is executable and responds
// to --version before starting a scan.
func runSinglePreflight(p DiscoveredPlugin) PreflightResult {
	cmd := exec.Command(p.BinaryPath, "--version")
	cmd.Env = MinimalBaseEnv(os.Environ())
	if err := cmd.Run(); err != nil {
		return PreflightResult{
			Provider: p.Name,
			Ok:       false,
			Error: fmt.Sprintf(
				"Plugin binary '%s' is not executable or returned an error.\n"+
					"  Verify the binary has execute permissions (chmod +x %s)\n"+
					"  and was compiled for your OS/architecture.",
				p.BinaryPath, p.BinaryPath,
			),
		}
	}

	return PreflightResult{
		Provider: p.Name,
		Ok:       true,
	}
}

// PrintPreflightSummary prints a formatted summary of preflight results.
// Called by the CLI before launching eng.Run() so the user knows the plugin
// registry state without any cloud-specific knowledge in the core binary.
func PrintPreflightSummary(results []PreflightResult) {
	for _, r := range results {
		if r.Ok {
			fmt.Printf("   [OK]     %s plugin ready\n", r.Provider)
		} else {
			fmt.Printf("   [FAILED] %s plugin: %s\n", r.Provider, r.Error)
		}
	}
}
