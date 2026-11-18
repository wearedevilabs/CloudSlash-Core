// SPDX-License-Identifier: AGPL-3.0-or-later
package worker

import (
	"context"
	"github.com/DrSkyle/cloudslash/v2/pkg/core"
)

// CollectionCommand contains already authorized source snapshots. The host owns
// organization authorization; this boundary validates content and disallows actions.
type CollectionCommand struct {
	Input   core.CollectionInput `json:"input"`
	Profile core.Profile         `json:"profile"`
}

type CollectionResult struct {
	Collection core.Collection `json:"collection"`
	Analyses   []core.Analysis `json:"analyses"`
}

func RunCollection(ctx context.Context, command CollectionCommand) (CollectionResult, error) {
	collection, err := core.Compose(ctx, command.Input)
	if err != nil {
		return CollectionResult{}, err
	}
	result := CollectionResult{Collection: collection, Analyses: make([]core.Analysis, 0, len(collection.Snapshots))}
	for _, snapshot := range collection.Snapshots {
		analyzed, err := RunSnapshot(ctx, SnapshotCommand{Snapshot: snapshot, Profile: command.Profile})
		if err != nil {
			return CollectionResult{}, err
		}
		result.Analyses = append(result.Analyses, analyzed.Analysis)
	}
	return result, nil
}
