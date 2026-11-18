// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// White-box tests for the lock-free SPSC ring buffer.
package ring

import (
	"sync"
	"testing"

	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

func TestNewRoundsCapacityToPowerOfTwo(t *testing.T) {
	tests := []struct {
		in, want uint64
	}{
		{in: 0, want: 2},
		{in: 1, want: 2},
		{in: 2, want: 2},
		{in: 3, want: 4},
		{in: 5, want: 8},
		{in: 7, want: 8},
		{in: 8, want: 8},
		{in: 100, want: 128},
	}
	for _, tt := range tests {
		t.Run("", func(t *testing.T) {
			r := New(tt.in)
			if got := uint64(len(r.buffer)); got != tt.want {
				t.Errorf("New(%d) capacity = %d, want %d", tt.in, got, tt.want)
			}
		})
	}
}

func TestOfferPollFIFO(t *testing.T) {
	r := New(4)
	in := []*graph.Node{{GraphID: 1}, {GraphID: 2}, {GraphID: 3}}
	for _, n := range in {
		if !r.Offer(n) {
			t.Fatalf("Offer(%d) unexpectedly failed", n.GraphID)
		}
	}
	for i, want := range in {
		if got := r.Poll(); got != want {
			t.Errorf("Poll()[%d] = %v, want %v", i, got, want)
		}
	}
}

func TestOfferFullReturnsFalse(t *testing.T) {
	r := New(4)
	for i := 0; i < 4; i++ {
		if !r.Offer(&graph.Node{}) {
			t.Fatalf("Offer unexpectedly failed at slot %d", i)
		}
	}
	if r.Offer(&graph.Node{GraphID: 99}) {
		t.Errorf("Offer on a full ring succeeded")
	}
}

func TestPollEmptyReturnsNil(t *testing.T) {
	r := New(4)
	if got := r.Poll(); got != nil {
		t.Errorf("Poll on empty ring = %v, want nil", got)
	}
}

func TestSentinelRoundTrip(t *testing.T) {
	r := New(2)
	if !r.Offer(Sentinel) {
		t.Fatalf("Offer(Sentinel) failed")
	}
	if got := r.Poll(); got != Sentinel {
		t.Errorf("Poll = %v, want Sentinel", got)
	}
}

func TestWrapAround(t *testing.T) {
	// Push/pop repeatedly past the physical buffer to exercise head/tail wrap.
	r := New(2)
	for i := 0; i < 5; i++ {
		n := &graph.Node{GraphID: int64(i)}
		if !r.Offer(n) {
			t.Fatalf("Offer failed at iteration %d", i)
		}
		if got := r.Poll(); got != n {
			t.Fatalf("Poll at iteration %d = %v, want %v", i, got, n)
		}
	}
}

func TestOfferSpinUnblocksOnPoll(t *testing.T) {
	r := New(2)
	r.Offer(&graph.Node{})
	r.Offer(&graph.Node{}) // now full

	produced := make(chan struct{})
	go func() {
		r.OfferSpin(&graph.Node{GraphID: 77})
		close(produced)
	}()

	// Free a slot; the spinning producer must complete.
	if r.Poll() == nil {
		t.Fatal("expected an item to poll")
	}
	<-produced
}

func TestSPSCConcurrent(t *testing.T) {
	r := New(64)
	const total = 1000

	seen := make([]bool, total)
	var wg sync.WaitGroup
	wg.Add(2)

	// Producer: writes all items, spinning when full (rings must not drop).
	go func() {
		defer wg.Done()
		for i := 0; i < total; i++ {
			for !r.Offer(&graph.Node{GraphID: int64(i)}) {
			}
		}
	}()

	// Consumer: reads exactly `total` items once.
	go func() {
		defer wg.Done()
		for i := 0; i < total; i++ {
			var n *graph.Node
			for n == nil {
				n = r.Poll()
			}
			seen[n.GraphID] = true
		}
	}()

	wg.Wait()

	for id, ok := range seen {
		if !ok {
			t.Errorf("node %d was never consumed", id)
		}
	}
}
