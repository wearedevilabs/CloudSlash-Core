// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package approval

import (
	"testing"
	"time"
)

func TestStoreSaveGetRoundTrip(t *testing.T) {
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	req := &Request{
		ID:              "req-1",
		CRN:             "crn:devi:aws:us-east-1:compute:ec2:acct150:i-1",
		Action:          "stop",
		Status:          StatusPending,
		RequiredSigners: []string{"admin"},
		CreatedAt:       time.Now(),
	}
	if err := s.Save(req); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := s.Get("req-1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Status != StatusPending || got.Action != "stop" {
		t.Errorf("round-trip request = %+v, want Status %q Action %q", got, StatusPending, "stop")
	}
}

func TestStoreGetMissingReturnsError(t *testing.T) {
	s, _ := NewStore(t.TempDir())
	if _, err := s.Get("does-not-exist"); err == nil {
		t.Error("Get on missing request should return an error")
	}
}

func TestGenerateToken(t *testing.T) {
	a, err := GenerateToken()
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	b, err := GenerateToken()
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	if len(a) != 32 {
		t.Errorf("token length = %d, want 32 (16 bytes hex)", len(a))
	}
	if a == b {
		t.Error("two GenerateToken calls returned the same token")
	}
}

func TestApplySignatureApprovesAtQuorum(t *testing.T) {
	req := &Request{
		Status:          StatusPending,
		RequiredSigners: []string{"admin", "finance"},
	}
	ApplySignature(req, Signature{SignerRole: "admin", Decision: "approved"})
	if req.Status != StatusPending {
		t.Errorf("status after one of two signatures = %q, want pending", req.Status)
	}
	ApplySignature(req, Signature{SignerRole: "finance", Decision: "approved"})
	if req.Status != StatusApproved {
		t.Errorf("status after quorum = %q, want approved", req.Status)
	}
}

func TestApplySignatureRejectionVetoes(t *testing.T) {
	req := &Request{
		Status:          StatusPending,
		RequiredSigners: []string{"admin", "finance"},
	}
	// Even after the required signer approves, a later rejection vetoes the request.
	ApplySignature(req, Signature{SignerRole: "admin", Decision: "approved"})
	ApplySignature(req, Signature{SignerRole: "finance", Decision: "rejected"})
	if req.Status != StatusRejected {
		t.Errorf("status after rejection = %q, want rejected", req.Status)
	}
	// A rejected request never reports quorum.
	if IsQuorumMet(req) {
		t.Error("IsQuorumMet should be false for a rejected request")
	}
}

func TestIsQuorumMetPartialSignatures(t *testing.T) {
	req := &Request{
		Status:          StatusPending,
		RequiredSigners: []string{"a", "b", "c"},
	}
	ApplySignature(req, Signature{SignerRole: "a", Decision: "approved"})
	if IsQuorumMet(req) {
		t.Error("quorum met with only 1 of 3 signatures")
	}
}

func TestStoreListSortedByCreationTime(t *testing.T) {
	s, _ := NewStore(t.TempDir())
	base := time.Now()
	// Save out of chronological order; List must return oldest first.
	if err := s.Save(&Request{ID: "later", Status: StatusPending, CreatedAt: base.Add(2 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(&Request{ID: "earlier", Status: StatusPending, CreatedAt: base}); err != nil {
		t.Fatal(err)
	}

	list, err := s.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("List len = %d, want 2", len(list))
	}
	if list[0].ID != "earlier" || list[1].ID != "later" {
		t.Errorf("List order = [%s, %s], want [earlier, later]", list[0].ID, list[1].ID)
	}
}
