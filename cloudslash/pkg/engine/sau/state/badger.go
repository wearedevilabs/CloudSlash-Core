// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package state

// BadgerBackend retains the public constructor used by existing callers while
// sharing the same durable intent and ownership-checked locking implementation.
// Keeping one implementation prevents recovery semantics diverging by constructor.
type BadgerBackend = LocalBackend

func NewBadgerBackend(path string) (*BadgerBackend, error) {
	return NewLocalBackend(path)
}
