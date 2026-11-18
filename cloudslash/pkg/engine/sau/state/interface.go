// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package state

import (
	"context"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/crdt"
)

// StateBackend provides durable storage for in-flight Saga intents.
// This is critical for post-crash recovery so that a new agent pod can
// resume or rollback a pending purge.
type StateBackend interface {
	// SaveIntent persists the current delta state for a saga or action
	SaveIntent(ctx context.Context, intentType IntentType, id string, state *crdt.DeltaState) error

	// LoadIntent retrieves a pending or completed delta state
	LoadIntent(ctx context.Context, intentType IntentType, id string) (*crdt.DeltaState, error)

	// ListPendingIntents scans the backend for any intents that crashed mid-flight
	ListPendingIntents(ctx context.Context, intentType IntentType) (map[string]*crdt.DeltaState, error)

	// DeleteIntent removes a completed intent from storage
	DeleteIntent(ctx context.Context, intentType IntentType, id string) error

	// Lock acquires a distributed lock for a resource
	Lock(ctx context.Context, resourceID string) (lockID string, err error)

	// Unlock releases a previously acquired lock
	Unlock(ctx context.Context, resourceID string, lockID string) error

	// Close safely shuts down the backend connection
	Close() error
}

// IntentType distinguishes between different types of intents
type IntentType int

const (
	IntentTypeSaga IntentType = iota
	IntentTypeAction
)
