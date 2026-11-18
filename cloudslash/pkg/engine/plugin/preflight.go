// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package plugin

import (
	"fmt"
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
// Permissive fallback: plugins that have not yet implemented the gRPC
// PreflightCheck server method (Wave 6b) are assumed Ok so the scan
// can proceed. Credential errors will surface naturally when eng.Run() starts
// the actual plugin Scan() stream.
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

// runSinglePreflight attempts to call PreflightCheck on one plugin.
// If the plugin binary is not reachable or does not implement the gRPC method,
// it returns Ok=true (permissive fallback) with an informational note.
func runSinglePreflight(p DiscoveredPlugin) PreflightResult {
	// Phase 1 (Wave 6a): verify the plugin binary is executable.
	// Phase 2 (Wave 6b): launch plugin over gRPC and call PreflightCheck RPC.
	// For now, a successful exec --version ping counts as Ok.
	cmd := exec.Command(p.BinaryPath, "--version")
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

	// Binary responds — assume credentials are accessible.
	// Wave 6b: replace this with a real gRPC PreflightCheck call once the
	// plugin implements the server method defined in provider.proto.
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
