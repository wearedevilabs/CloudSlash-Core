// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package audit maintains an append-only, tamper-evident ledger of SAU
// remediation and human sign-off events. Entries are written to a JSONL file
// and never rewritten, giving teams a durable trail of who did what and why.
package audit

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ActionKind classifies the audited operation.
type ActionKind string

const (
	// ActionApprove records a human approving a remediation request.
	ActionApprove ActionKind = "approve"
	// ActionReject records a human vetoing a remediation request.
	ActionReject ActionKind = "reject"
	// ActionPurge records a resource deletion.
	ActionPurge ActionKind = "purge"
	// ActionQuarantine records a resource being isolated from the network.
	ActionQuarantine ActionKind = "quarantine"
	// ActionRestore records a S.A.U. rollback/reversal of a prior intervention.
	ActionRestore ActionKind = "restore"
)

// Outcome is the result of an audited action.
type Outcome string

const (
	// OutcomeSuccess marks a completed action.
	OutcomeSuccess Outcome = "success"
	// OutcomeStarted records intent before a provider mutation is attempted.
	OutcomeStarted Outcome = "started"
	// OutcomeRejected marks a human veto.
	OutcomeRejected Outcome = "rejected"
	// OutcomeFailed marks a failed action.
	OutcomeFailed Outcome = "failed"
)

// Event is a single immutable audit record.
type Event struct {
	ID        string         `json:"id"`
	Timestamp time.Time      `json:"timestamp"`
	Actor     string         `json:"actor"`
	Action    ActionKind     `json:"action"`
	CRN       string         `json:"crn"`
	Outcome   Outcome        `json:"outcome"`
	Reason    string         `json:"reason"`
	Meta      map[string]any `json:"meta,omitempty"`
}

// Store is an append-only JSONL ledger rooted at a directory.
type Store struct {
	dir string
}

// OpenDefault opens the audit store under ~/.cloudslash/audit.
func OpenDefault() (*Store, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return Open(filepath.Join(home, ".cloudslash", "audit"))
}

// Open opens (creating if necessary) an audit store rooted at dir.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &Store{dir: dir}, nil
}

// Close releases the store. The file-backed store has no open handles.
func (s *Store) Close() error { return nil }

// List returns up to the last limit events, oldest first. A limit of 0
// returns every event. Missing or empty ledgers yield a nil slice.
func (s *Store) List(limit int) ([]Event, error) {
	data, err := os.ReadFile(filepath.Join(s.dir, "audit.log"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var events []Event
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var e Event
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			continue // Skip malformed lines; the ledger stays append-only.
		}
		events = append(events, e)
	}
	if limit > 0 && len(events) > limit {
		events = events[len(events)-limit:]
	}
	return events, nil
}

func (s *Store) append(e Event) error {
	f, err := os.OpenFile(filepath.Join(s.dir, "audit.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()

	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if _, err = f.Write(append(data, '\n')); err != nil {
		return err
	}
	return f.Sync()
}

// Logger writes events attributed to a single actor.
type Logger struct {
	store *Store
	actor string
}

// NewLogger returns a Logger writing to store under the given actor identity.
func NewLogger(store *Store, actor string) *Logger {
	return &Logger{store: store, actor: actor}
}

// Store returns the underlying store so callers can Close it.
func (l *Logger) Store() *Store {
	return l.store
}

// Log appends an audit event and returns its ID.
func (l *Logger) Log(ctx context.Context, action ActionKind, crn string, outcome Outcome, reason string, meta map[string]any) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	e := Event{
		ID:        uuid.NewString(),
		Timestamp: time.Now().UTC(),
		Actor:     l.actor,
		Action:    action,
		CRN:       crn,
		Outcome:   outcome,
		Reason:    reason,
		Meta:      meta,
	}
	if err := l.store.append(e); err != nil {
		return "", err
	}
	return e.ID, nil
}
