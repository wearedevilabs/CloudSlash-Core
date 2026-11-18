// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package approval implements the human-in-the-loop sign-off ledger for SAU
// remediation. Each remediation request requires quorum (a set of required
// signers); a single rejection vetoes the whole request regardless of quorum.
package approval

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// Status is the lifecycle state of a remediation request.
type Status string

const (
	// StatusPending means the request is awaiting sign-off.
	StatusPending Status = "pending"
	// StatusApproved means quorum was reached and remediation may proceed.
	StatusApproved Status = "approved"
	// StatusRejected means a signer vetoed the request; it is cancelled.
	StatusRejected Status = "rejected"
)

// Signature records one signer's decision on a request.
type Signature struct {
	SignerRole string `json:"signer_role"`
	Token      string `json:"token"`
	Decision   string `json:"decision"` // "approved" | "rejected"
	Reason     string `json:"reason,omitempty"`
}

// Request is a single pending remediation approval.
type Request struct {
	ID              string      `json:"id"`
	CRN             string      `json:"crn"`
	Action          string      `json:"action"`
	Status          Status      `json:"status"`
	Quorum          string      `json:"quorum"`
	RequiredSigners []string    `json:"required_signers"`
	Signatures      []Signature `json:"signatures"`
	CreatedAt       time.Time   `json:"created_at"`
}

// Store persists approval requests as individual JSON files under a directory.
// It is safe for concurrent use.
type Store struct {
	dir string
	mu  sync.Mutex
}

// NewStore opens (creating if necessary) an approval store rooted at dir.
func NewStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &Store{dir: dir}, nil
}

// Close releases the store. The file-backed store has no open handles, so it
// is a no-op that exists to satisfy the command's defer store.Close() pattern.
func (s *Store) Close() error { return nil }

func (s *Store) path(id string) string {
	return filepath.Join(s.dir, id+".json")
}

// Get loads a single request by ID.
func (s *Store) Get(id string) (*Request, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := os.ReadFile(s.path(id))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, errors.New("approval request not found")
		}
		return nil, err
	}
	var req Request
	if err := json.Unmarshal(data, &req); err != nil {
		return nil, err
	}
	return &req, nil
}

// Save persists a request (creating or overwriting).
func (s *Store) Save(req *Request) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := json.MarshalIndent(req, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path(req.ID), data, 0o600)
}

// List returns all stored requests ordered by creation time (oldest first).
func (s *Store) List() ([]*Request, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var requests []*Request
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.dir, e.Name()))
		if err != nil {
			continue
		}
		var req Request
		if err := json.Unmarshal(data, &req); err != nil {
			continue
		}
		requests = append(requests, &req)
	}
	sort.Slice(requests, func(i, j int) bool {
		return requests[i].CreatedAt.Before(requests[j].CreatedAt)
	})
	return requests, nil
}

// GenerateToken returns a random opaque token identifying one approval action.
func GenerateToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// ApplySignature records a signer's decision on a request and updates its
// status. A rejection immediately cancels the request; otherwise quorum is
// re-evaluated after appending the signature.
func ApplySignature(req *Request, sig Signature) error {
	req.Signatures = append(req.Signatures, sig)
	switch sig.Decision {
	case "rejected":
		req.Status = StatusRejected
	default:
		if IsQuorumMet(req) {
			req.Status = StatusApproved
		}
	}
	return nil
}

// IsQuorumMet reports whether the request has collected signatures from every
// required signer. A rejected request never reports quorum.
func IsQuorumMet(req *Request) bool {
	if req.Status == StatusRejected {
		return false
	}
	return len(req.Signatures) >= len(req.RequiredSigners)
}
