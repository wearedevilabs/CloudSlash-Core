// SPDX-License-Identifier: AGPL-3.0-or-later
package worker

import (
	"context"
	"errors"

	"github.com/DrSkyle/cloudslash/v2/pkg/core"
)

// SnapshotCommand analyzes an existing canonical snapshot without rescanning,
// rewriting its provenance, or assigning it a new collection identity. Adapters
// own storage and organization authorization; the shared core owns validation.
type SnapshotCommand struct {
	Snapshot     core.Snapshot     `json:"snapshot"`
	Profile      core.Profile      `json:"profile"`
	Dependencies map[string]string `json:"dependencies,omitempty"`
}

// RunSnapshot is the common read-only analysis path for local and imported
// snapshots. Neither client-provided findings nor action definitions are trusted.
func RunSnapshot(ctx context.Context, command SnapshotCommand) (ScanResult, error) {
	for _, rule := range command.Profile.Rules {
		if rule.Action != nil {
			return ScanResult{}, errors.New("worker: profile actions require a trusted policy pack")
		}
	}
	analysis, err := core.Analyze(ctx, command.Snapshot, command.Profile, command.Dependencies)
	if err != nil {
		return ScanResult{}, err
	}
	return ScanResult{Snapshot: command.Snapshot, Analysis: analysis}, nil
}
