// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package intern

import "testing"

func TestGetEmptyStringIsSentinel(t *testing.T) {
	Reset()
	if got := Get(""); got != InvalidID {
		t.Errorf("Get(\"\") = %d, want InvalidID (%d)", got, InvalidID)
	}
}

func TestGetAllocatesIdempotentID(t *testing.T) {
	Reset()
	const s = "ec2_instance"

	first := Get(s)
	if first == InvalidID {
		t.Fatalf("Get(%q) returned InvalidID for non-empty input", s)
	}
	if again := Get(s); again != first {
		t.Errorf("Get(%q) twice = %d, %d; want the same ID", s, first, again)
	}
}

func TestGetDistinctStringsGetDistinctIDs(t *testing.T) {
	Reset()
	if a, b := Get("rds"), Get("s3"); a == b {
		t.Errorf("distinct strings mapped to the same ID %d", a)
	}
}

func TestGetStrRoundTrip(t *testing.T) {
	Reset()
	const s = "lambda"
	id := Get(s)
	if got := GetStr(id); got != s {
		t.Errorf("GetStr(%d) = %q, want %q", id, got, s)
	}
}

func TestGetStrSentinel(t *testing.T) {
	Reset()
	if got := GetStr(InvalidID); got != "" {
		t.Errorf("GetStr(InvalidID) = %q, want empty", got)
	}
}

func TestGetStrOutOfRange(t *testing.T) {
	Reset()
	if got := GetStr(99999); got != "" {
		t.Errorf("GetStr(99999) = %q, want empty", got)
	}
}

func TestResetRebasesIDs(t *testing.T) {
	Reset()
	// First allocation in an empty pool is ID 1 (1-based, 0 is the sentinel).
	if id := Get("bucket"); id != 1 {
		t.Errorf("first allocation in empty pool = %d, want 1", id)
	}

	Reset()
	if id := Get("bucket"); id != 1 {
		t.Errorf("after Reset, first allocation = %d, want 1", id)
	}
}
