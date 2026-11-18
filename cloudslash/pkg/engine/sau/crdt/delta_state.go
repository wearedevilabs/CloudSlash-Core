// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package crdt provides Conflict-free Replicated Data Types for deterministic
// infrastructure state rollback under the s.a.u saga engine.
//
// We use a Last-Write-Wins (LWW) Map: every field carries a (value, timestamp)
// tuple. Merge is commutative, associative, and idempotent — the three CRDT
// laws — so any partial saga failure always converges back to a known-good state.
package crdt

import (
	"encoding/json"
	"sync"
	"time"
)

// jsonEntry is the exported wire format for a single LWW field entry.
type jsonEntry struct {
	Value interface{} `json:"value"`
	TS    int64       `json:"ts"`
}

// jsonDeltaState is the exported wire format for DeltaState serialization.
type jsonDeltaState struct {
	CRN    string               `json:"crn"`
	Fields map[string]jsonEntry `json:"fields"`
}

// MarshalJSON serializes DeltaState for durable storage (DynamoDB, BadgerDB).
func (d *DeltaState) MarshalJSON() ([]byte, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	wire := jsonDeltaState{
		CRN:    d.crn,
		Fields: make(map[string]jsonEntry, len(d.fields)),
	}
	for k, e := range d.fields {
		wire.Fields[k] = jsonEntry{Value: e.value, TS: e.ts}
	}
	return json.Marshal(wire)
}

// UnmarshalJSON deserializes DeltaState from durable storage.
func (d *DeltaState) UnmarshalJSON(data []byte) error {
	var wire jsonDeltaState
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	d.crn = wire.CRN
	d.fields = make(map[string]entry, len(wire.Fields))
	for k, e := range wire.Fields {
		d.fields[k] = entry{value: e.Value, ts: e.TS}
	}
	return nil
}

// Delta is a single field mutation with a logical Unix-nano timestamp.
type Delta struct {
	Field string
	Value interface{}
	TS    int64 // Unix nanosecond; higher = newer
}

// entry is the internal LWW-Map entry per field.
type entry struct {
	value interface{}
	ts    int64
}

// DeltaState is a per-resource LWW-Map CRDT.
// Safe for concurrent use.
type DeltaState struct {
	mu     sync.RWMutex
	crn    string
	fields map[string]entry
}

// NewDeltaState initialises a DeltaState for the given CRN string.
func NewDeltaState(crn string) *DeltaState {
	return &DeltaState{
		crn:    crn,
		fields: make(map[string]entry),
	}
}

// Clone returns a deep copy of the state; safe to use concurrently.
func (d *DeltaState) Clone() *DeltaState {
	d.mu.RLock()
	defer d.mu.RUnlock()
	c := NewDeltaState(d.crn)
	for k, e := range d.fields {
		c.fields[k] = e
	}
	return c
}

// Apply updates a field only if the incoming timestamp is strictly newer.
// Older deltas are silently dropped, preserving LWW semantics.
func (d *DeltaState) Apply(delta Delta) {
	// Reject deltas with a timestamp more than 500ms in the future to guard against
	// wall-clock skew in distributed state convergence.
	if delta.TS > time.Now().Add(500*time.Millisecond).UnixNano() {
		return
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	existing, ok := d.fields[delta.Field]
	if !ok || delta.TS > existing.ts {
		d.fields[delta.Field] = entry{value: delta.Value, ts: delta.TS}
	}
}

// Get returns the current value of a field, or nil if absent.
func (d *DeltaState) Get(field string) interface{} {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if e, ok := d.fields[field]; ok {
		return e.value
	}
	return nil
}

// Merge returns a new DeltaState that is the join (⊔) of d and other.
// For each field the entry with the higher timestamp wins.
// This operation is commutative, associative, and idempotent.
func (d *DeltaState) Merge(other *DeltaState) *DeltaState {
	d.mu.RLock()
	other.mu.RLock()
	defer d.mu.RUnlock()
	defer other.mu.RUnlock()

	merged := NewDeltaState(d.crn)
	for k, e := range d.fields {
		merged.fields[k] = e
	}
	for k, e := range other.fields {
		if existing, ok := merged.fields[k]; !ok || e.ts > existing.ts {
			merged.fields[k] = e
		}
	}
	return merged
}
