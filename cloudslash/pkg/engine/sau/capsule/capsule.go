// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package capsule provides cloud-agnostic, crash-safe S.A.U. State Capsule
// persistence so any single remediation or entire multi-resource plan can be
// reversed in exact LIFO order through the originating provider plugin.
package capsule

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Capsule captures the opaque pre-change state returned by a provider plugin
// when executing an action. Core never interprets provider-specific keys in
// Snapshot — it stores them durably and hands them straight back to the plugin
// on single-resource or whole-plan rollback.
type Capsule struct {
	ID             string            `json:"id"`
	PlanID         string            `json:"plan_id,omitempty"`
	Seq            int               `json:"seq"`
	CRN            string            `json:"crn"`
	Provider       string            `json:"provider"`
	Action         string            `json:"action"`
	RollbackAction string            `json:"rollback_action"`
	Snapshot       map[string]string `json:"snapshot,omitempty"`
	Status         string            `json:"status,omitempty"`
	ExecutedBy     string            `json:"executed_by,omitempty"`
	ExecutedAt     time.Time         `json:"executed_at"`
	Reverted       bool              `json:"reverted,omitempty"`
	RevertedAt     *time.Time        `json:"reverted_at,omitempty"`
	RevertStatus   string            `json:"revert_status,omitempty"`
}

// Store persists S.A.U. state capsules on local disk.
type Store struct {
	dir string
	mu  sync.Mutex
}

// OpenDefault opens the local S.A.U. capsule store under $CLOUDSLASH_HOME/sau/capsules
// or ~/.cloudslash/sau/capsules.
func OpenDefault() (*Store, error) {
	base := strings.TrimSpace(os.Getenv("CLOUDSLASH_HOME"))
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("capsule store: resolve home dir: %w", err)
		}
		base = filepath.Join(home, ".cloudslash")
	}
	return Open(filepath.Join(base, "sau", "capsules"))
}

// Open opens (or creates) a capsule store at dir.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("capsule store: mkdir %s: %w", dir, err)
	}
	return &Store{dir: dir}, nil
}

// NewID generates a random sortable capsule ID.
func NewID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("cap_%d_%s", time.Now().UTC().UnixNano(), hex.EncodeToString(b[:]))
}

// DefaultRollbackVerb maps common forward actions to a generic rollback verb.
// Plugins may override this by returning "rollback_action" inside Snapshot.
func DefaultRollbackVerb(action string, snapshot map[string]string) string {
	if snapshot != nil {
		if explicit := strings.TrimSpace(snapshot["rollback_action"]); explicit != "" {
			return explicit
		}
	}
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "stop", "quarantine":
		return "restore"
	case "delete", "terminate", "shrink", "migrate-gp3", "set-retention", "release":
		return "rollback"
	default:
		return "rollback"
	}
}

// Save writes a capsule atomically to disk.
func (s *Store) Save(c Capsule) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if c.ID == "" {
		c.ID = NewID()
	}
	if c.ExecutedAt.IsZero() {
		c.ExecutedAt = time.Now().UTC()
	}
	if c.RollbackAction == "" {
		c.RollbackAction = DefaultRollbackVerb(c.Action, c.Snapshot)
	}
	return s.writeFileLocked(c)
}

func (s *Store) writeFileLocked(c Capsule) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	target := filepath.Join(s.dir, c.ID+".json")
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

// ListAll returns all capsules sorted oldest-to-newest (by ExecutedAt, then Seq).
func (s *Store) ListAll() ([]Capsule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []Capsule
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(s.dir, e.Name()))
		if err != nil {
			continue
		}
		var c Capsule
		if err := json.Unmarshal(raw, &c); err != nil {
			continue
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].ExecutedAt.Equal(out[j].ExecutedAt) {
			return out[i].ExecutedAt.Before(out[j].ExecutedAt)
		}
		if out[i].Seq != out[j].Seq {
			return out[i].Seq < out[j].Seq
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// PendingForPlan returns all un-reverted capsules belonging to planID in
// strict reverse LIFO execution order (last applied -> first applied).
func (s *Store) PendingForPlan(planID string) ([]Capsule, error) {
	all, err := s.ListAll()
	if err != nil {
		return nil, err
	}
	var matched []Capsule
	for _, c := range all {
		if c.PlanID == planID && !c.Reverted {
			matched = append(matched, c)
		}
	}
	reverseCapsules(matched)
	return matched, nil
}

// LatestPendingForCRN returns the most recent un-reverted capsule for a single CRN.
func (s *Store) LatestPendingForCRN(crn string) (*Capsule, error) {
	all, err := s.ListAll()
	if err != nil {
		return nil, err
	}
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].CRN == crn && !all[i].Reverted {
			c := all[i]
			return &c, nil
		}
	}
	return nil, nil
}

// LatestPendingBatch returns the most recent un-reverted intervention:
// if the latest un-reverted capsule belongs to a plan, it returns ALL
// un-reverted capsules in that plan in reverse LIFO order; otherwise it
// returns just that single capsule.
func (s *Store) LatestPendingBatch() ([]Capsule, error) {
	all, err := s.ListAll()
	if err != nil {
		return nil, err
	}
	var latest *Capsule
	for i := len(all) - 1; i >= 0; i-- {
		if !all[i].Reverted {
			c := all[i]
			latest = &c
			break
		}
	}
	if latest == nil {
		return nil, nil
	}
	if latest.PlanID != "" {
		return s.PendingForPlan(latest.PlanID)
	}
	return []Capsule{*latest}, nil
}

// MarkReverted marks a capsule as reverted on disk so it is not double-rolled back.
func (s *Store) MarkReverted(capsuleID, status string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	path := filepath.Join(s.dir, capsuleID+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var c Capsule
	if err := json.Unmarshal(raw, &c); err != nil {
		return err
	}
	now := time.Now().UTC()
	c.Reverted = true
	c.RevertedAt = &now
	c.RevertStatus = status
	return s.writeFileLocked(c)
}

func reverseCapsules(xs []Capsule) {
	for i, j := 0, len(xs)-1; i < j; i, j = i+1, j-1 {
		xs[i], xs[j] = xs[j], xs[i]
	}
}
