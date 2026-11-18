// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package graph

import (
	"fmt"
	"testing"
	"time"
)

func TestConcurrentGraphOps(t *testing.T) {
	g := NewGraph()
	done := make(chan bool)

	// Writer 1: Add Nodes
	go func() {
		for i := 0; i < 1000; i++ {
			id := MustParse(fmt.Sprintf("arn:node-w1-%d", i))
			g.AddNode(id, nil)
		}
		done <- true
	}()

	// Writer 2: Add Edges
	go func() {
		for i := 0; i < 1000; i++ {
			id := MustParse(fmt.Sprintf("arn:node-w2-%d", i))
			target := MustParse(fmt.Sprintf("arn:node-w2-%d", i+1))
			g.AddEdge(id, target)
		}
		done <- true
	}()

	// Reader: Read random nodes (might miss some, that's fine, just checking for panics)
	go func() {
		for i := 0; i < 1000; i++ {
			oldID := MustParse(fmt.Sprintf("arn:node-w1-%d", i))
			// Just verify we don't crash
			_ = g.GetNode(oldID)
			time.Sleep(10 * time.Microsecond)
		}
		done <- true
	}()

	<-done
	<-done
	<-done
}
