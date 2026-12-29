// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package kv_test

import (
	"fmt"
	"os"
	"runtime"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph/kv"
	"github.com/DrSkyle/cloudslash/v2/pkg/sys/intern"
)

// generateNodes creates N nodes for testing
func generateNodes(n int) []*graph.Node {
	nodes := make([]*graph.Node, n)
	for i := 0; i < n; i++ {
		id := int64(i + 1)
		// Use realistic CRNs
		region := "us-east-1"
		if i%2 == 0 {
			region = "us-west-2"
		}
		c := crn.New("aws", region, "ec2", "instance", "123456789012", fmt.Sprintf("i-%d", i))

		nodes[i] = &graph.Node{
			GraphID: id,
			CRN:     c,
			Type:    intern.Get("instance"), // Interned
			Properties: map[string]interface{}{
				"Name": fmt.Sprintf("instance-%d", i),
				"Size": "m5.large",
				"Tags": "Environment=Prod",
			},
		}
	}
	return nodes
}

func BenchmarkMemoryUsage_InMemory(b *testing.B) {
	nodes := generateNodes(10000)
	runtime.GC()

	// Measure baseline
	var m1, m2 runtime.MemStats
	runtime.ReadMemStats(&m1)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		// Create In-Memory Graph
		g := graph.NewUniversalGraph()
		for _, n := range nodes {
			g.AddNode(n)
		}
	}

	runtime.ReadMemStats(&m2)
	b.ReportMetric(float64(m2.Alloc-m1.Alloc)/float64(b.N), "bytes/op")
}

func BenchmarkMemoryUsage_Badger(b *testing.B) {
	nodes := generateNodes(10000)

	dir, _ := os.MkdirTemp("", "badger-bench")
	defer os.RemoveAll(dir)

	runtime.GC()
	var m1, m2 runtime.MemStats
	runtime.ReadMemStats(&m1)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		// Create Badger Store (re-using dir cleans it effectively? No, badger locks.)
		// For benchmark, we typically init ONCE and measure operations, or init many times.
		// Opening/Closing Badger is heavy.
		// Let's measure INSERTION interaction only, inside a single DB?
		// But comparison is "Graph creation".
		// Let's do a single-pass run instead of B.N loop to just measure heap delta for 10k nodes.
		// Benchmarking Memory is tricky with b.N.

		// Let's simulate: Init store, Add 10k nodes.
		store, _ := kv.NewBadgerStore(dir)
		for _, n := range nodes {
			store.AddNode(n)
		}
		store.Close()
		// Cleanup for next iter
		os.RemoveAll(dir)
		os.MkdirAll(dir, 0755)
	}

	runtime.ReadMemStats(&m2)
	b.ReportMetric(float64(m2.Alloc-m1.Alloc)/float64(b.N), "bytes/op")
}

func TestLargeGraphPersistence(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping long test")
	}

	nodeCount := 10000
	nodes := generateNodes(nodeCount)

	dir, err := os.MkdirTemp("", "badger-verify")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)

	store, err := kv.NewBadgerStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	start := runtime.MemStats{}
	runtime.ReadMemStats(&start)

	fmt.Printf("Starting persistence of %d nodes...\n", nodeCount)
	for _, n := range nodes {
		store.AddNode(n)
	}

	end := runtime.MemStats{}
	runtime.ReadMemStats(&end)

	fmt.Printf("Persistence complete. Heap Alloc Delta: %d bytes\n", end.Alloc-start.Alloc)

	// Verify count
	if count := store.NodeCount(); count != nodeCount {
		t.Errorf("Expected %d nodes, got %d", nodeCount, count)
	}

	// Random retrieval verification
	n := store.GetNode(5000)
	if n == nil {
		t.Error("Failed to retrieve node 5000")
	} else {
		if n.Properties["Name"] != "instance-4999" { // 0-indexed loop
			t.Errorf("Mismatch property: %v", n.Properties)
		}
	}
}

func TestMemoryFootprint(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping footprint test")
	}

	count := 100000
	nodes := generateNodes(count)
	runtime.GC()

	// 1. In-Memory Footprint
	var m1, m2 runtime.MemStats
	runtime.ReadMemStats(&m1)

	gMem := graph.NewUniversalGraph()
	for _, n := range nodes {
		gMem.AddNode(n)
	}
	runtime.GC()
	runtime.ReadMemStats(&m2)
	bytesInMem := m2.HeapAlloc - m1.HeapAlloc
	fmt.Printf("In-Memory Graph (%d nodes): ~%d MB Heap\n", count, bytesInMem/1024/1024)

	// Cleanup to free heap
	gMem = nil
	nodes = nil // Release source nodes too, though Badger needs them to insert.
	// Regenerate for badger to ensure fairness (or just keep them? Garbage collection handles it)
	runtime.GC()

	nodes = generateNodes(count)

	// 2. Badger Footprint
	dir, _ := os.MkdirTemp("", "badger-footprint")
	defer os.RemoveAll(dir)

	runtime.ReadMemStats(&m1)
	store, _ := kv.NewBadgerStore(dir)
	// Write data
	for _, n := range nodes {
		store.AddNode(n)
	}
	// Force cache/LSM flushes if possible (Badger is async generally, but simple Set is sync-ish in effect)

	nodes = nil // Allow GC of source data
	runtime.GC()
	runtime.ReadMemStats(&m2)

	bytesBadger := m2.HeapAlloc - m1.HeapAlloc
	fmt.Printf("Badger Graph (%d nodes): ~%d MB Heap\n", count, bytesBadger/1024/1024)
	defer store.Close()

	if bytesBadger > bytesInMem {
		t.Logf("WARN: Badger used more heap (%d MB) than In-Mem (%d MB). expected for small N due to cache overhead.", bytesBadger/1024/1024, bytesInMem/1024/1024)
	} else {
		t.Logf("SUCCESS: Badger used less heap: %d MB vs %d MB", bytesBadger/1024/1024, bytesInMem/1024/1024)
	}
}

func BenchmarkGraphIngestion_Batching(b *testing.B) {
	// We benchmark the rate of ingesting a fixed batch of nodes.
	// To get "ops/sec", we treat N as number of batches or just loop?
	// Usually b.N is the loop count.
	// If we want "Time per Node", we should do:
	// for i < b.N { addNode }
	// But Graph setup overhead is high.
	// Let's measure "Throughput of 10k nodes".

	count := 10000
	nodes := generateNodes(count)

	dir, _ := os.MkdirTemp("", "badger-bench-ingest")
	defer os.RemoveAll(dir)

	// Setup Store once? No, we fill it up.
	// We want to measure Write speed.
	// If we reuse store, it grows.

	// Loop
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		os.RemoveAll(dir)
		os.MkdirAll(dir, 0755)
		store, _ := kv.NewBadgerStore(dir)
		g := graph.NewGraphWithStore(store)
		b.StartTimer()

		for _, n := range nodes {
			// NewGraphWithStore starts builderLoop which buffers.
			g.AddNode(n.CRN, n.Properties)
		}
		// Must wait for flush!
		g.CloseAndWait()

		b.StopTimer()
		store.Close()
	}
	b.ReportMetric(float64(count), "nodes/op_batch")
}
