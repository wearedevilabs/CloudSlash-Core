// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/DrSkyle/cloudslash/v2/pkg/snap"
	"github.com/spf13/cobra"
)

// DriftCmd detects infrastructure drift by diffing a live scan against the
// latest local snapshot. It is a one-shot command suitable for cron/systemd
// scheduling, replacing the daemon's drift endpoint.
var DriftCmd = &cobra.Command{
	Use:   "drift",
	Short: "Detect infrastructure drift against the last scan snapshot",
	Long: `Runs a live scan and diffs it against the latest snapshot, reporting resources
that were added since the last scan (unmanaged) or removed.

Examples:
  cloudslash drift                # One-shot drift check
  cloudslash drift --json         # Machine-readable drift diff`,
	RunE: runDrift,
}

func runDrift(cmd *cobra.Command, args []string) error {
	cfg := config
	cfg.Headless = true
	cfg.JsonLogs = true

	e, err := engine.New(cmd.Context(), engine.WithConfig(cfg))
	if err != nil {
		return fmt.Errorf("engine initialization failed: %w", err)
	}

	_, live, _, runErr := e.Run(cmd.Context())
	if runErr != nil && runErr != engine.ErrPartialResult {
		if isCredentialError(runErr) {
			fmt.Fprintln(os.Stderr, "No target infrastructure credentials found. Run 'cloudslash init' or configure provider tokens.")
			return nil
		}
		return fmt.Errorf("scan failed: %w", runErr)
	}

	home, _ := os.UserHomeDir()
	prev, _, _ := snap.Load(filepath.Join(home, ".cloudslash"))

	added, removed := diffCRNs(live, prev)

	fmt.Printf("Drift: %d added, %d removed\n", len(added), len(removed))
	for _, c := range added {
		fmt.Printf("  + %s\n", c)
	}
	for _, c := range removed {
		fmt.Printf("  - %s\n", c)
	}
	return nil
}

// diffCRNs returns the CRNs present in live but not prev (added) and in prev
// but not live (removed). A nil prev yields all-live added and no removed.
func diffCRNs(live, prev *graph.Graph) (added, removed []string) {
	liveSet := crnSet(live)
	prevSet := crnSet(prev)
	for c := range liveSet {
		if !prevSet[c] {
			added = append(added, c)
		}
	}
	for c := range prevSet {
		if !liveSet[c] {
			removed = append(removed, c)
		}
	}
	return added, removed
}

func crnSet(g *graph.Graph) map[string]bool {
	set := make(map[string]bool)
	if g == nil {
		return set
	}
	g.Mu.RLock()
	for n := range g.GetNodes() {
		set[n.IDStr()] = true
	}
	g.Mu.RUnlock()
	return set
}
