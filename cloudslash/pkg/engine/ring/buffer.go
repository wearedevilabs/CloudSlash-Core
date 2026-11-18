// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package ring

import (
	"runtime"
	"sync/atomic"

	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// Sentinel is a special node pointer used to signal worker termination.
var Sentinel = &graph.Node{}

// RingBuffer implements a lock-free Single-Producer Single-Consumer (SPSC) ring buffer.
// It is optimized for cache-line alignment to separate head and tail contention.
type RingBuffer struct {
	//lint:ignore U1000 cache-line padding separates head/tail to avoid false sharing
	_padding0 [56]byte
	head      uint64
	//lint:ignore U1000 cache-line padding separates head/tail to avoid false sharing
	_padding1 [56]byte
	tail      uint64
	//lint:ignore U1000 cache-line padding separates head/tail to avoid false sharing
	_padding2 [56]byte
	mask      uint64
	buffer    []*graph.Node
}

// New creates a new RingBuffer with the given capacity.
// Capacity must be a power of 2.
func New(capacity uint64) *RingBuffer {
	// Round up to power of 2 if needed? Or just enforce?
	// For now, let's enforce or assume caller gives power of 2.
	// But let's simplify and make it power of 2.
	if capacity < 2 {
		capacity = 2
	}
	// Check power of 2
	if (capacity & (capacity - 1)) != 0 {
		// round up
		capacity--
		capacity |= capacity >> 1
		capacity |= capacity >> 2
		capacity |= capacity >> 4
		capacity |= capacity >> 8
		capacity |= capacity >> 16
		capacity |= capacity >> 32
		capacity++
	}

	return &RingBuffer{
		head:   0,
		tail:   0,
		mask:   capacity - 1,
		buffer: make([]*graph.Node, capacity),
	}
}

// Offer adds a node to the ring.
// Returns false if the buffer is full.
func (r *RingBuffer) Offer(n *graph.Node) bool {
	head := atomic.LoadUint64(&r.head)
	tail := atomic.LoadUint64(&r.tail)

	if head-tail >= uint64(len(r.buffer)) {
		return false
	}

	// Store node
	// We don't need atomic store for the pointer because only producer writes to this slot
	// and consumer won't read it until we update head.
	// memory barrier of StoreUint64(head) handles visibility?
	// Go's memory model: Happens-before.
	// We need write to buffer happens-before write to head.
	// Atomic store provides sequential consistency or at most release semantics?
	// In Go, atomic functions are sequentially consistent.
	r.buffer[head&r.mask] = n

	atomic.StoreUint64(&r.head, head+1)
	return true
}

// Poll removes and returns the next node from the ring.
// Returns nil if the buffer is empty.
func (r *RingBuffer) Poll() *graph.Node {
	tail := atomic.LoadUint64(&r.tail)
	head := atomic.LoadUint64(&r.head)

	if tail >= head {
		return nil
	}

	n := r.buffer[tail&r.mask]

	// Help GC?
	r.buffer[tail&r.mask] = nil

	atomic.StoreUint64(&r.tail, tail+1)
	return n
}

// OfferSpin offers a node, spinning until space is available.
// Optimized for strict non-blocking of the producer physics, but eventually blocks efficiently.
func (r *RingBuffer) OfferSpin(n *graph.Node) {
	for !r.Offer(n) {
		runtime.Gosched()
	}
}
