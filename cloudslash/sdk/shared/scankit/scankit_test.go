// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package scankit

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	pb "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
)

func TestGroupWaitsForEveryTask(t *testing.T) {
	g := NewGroup(3)
	var done atomic.Int32
	for i := 0; i < 20; i++ {
		g.Go(context.Background(), "task", func(context.Context) error {
			time.Sleep(2 * time.Millisecond)
			done.Add(1)
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		t.Fatal(err)
	}
	if got := done.Load(); got != 20 {
		t.Fatalf("Wait returned with %d of 20 tasks finished", got)
	}
}

func TestGroupBoundsConcurrency(t *testing.T) {
	g := NewGroup(2)
	var running, peak atomic.Int32
	for i := 0; i < 12; i++ {
		g.Go(context.Background(), "task", func(context.Context) error {
			n := running.Add(1)
			for {
				p := peak.Load()
				if n <= p || peak.CompareAndSwap(p, n) {
					break
				}
			}
			time.Sleep(3 * time.Millisecond)
			running.Add(-1)
			return nil
		})
	}
	_ = g.Wait()
	if peak.Load() > 2 {
		t.Fatalf("peak concurrency %d exceeds limit 2", peak.Load())
	}
}

func TestGroupReportsErrorsAndPanics(t *testing.T) {
	g := NewGroup(0)
	g.Go(context.Background(), "bad", func(context.Context) error { return errors.New("boom") })
	g.Go(context.Background(), "crash", func(context.Context) error { panic("oops") })
	err := g.Wait()
	if err == nil || !strings.Contains(err.Error(), "bad: boom") || !strings.Contains(err.Error(), "crash: panic: oops") {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := g.Wait(); err != nil {
		t.Fatalf("errors must be cleared after Wait, got %v", err)
	}
}

func TestGroupSkipsTasksAfterCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	g := NewGroup(1)
	var ran atomic.Bool
	g.Go(ctx, "late", func(context.Context) error { ran.Store(true); return nil })
	err := g.Wait()
	if ran.Load() || !errors.Is(err, context.Canceled) {
		t.Fatalf("task ran=%v err=%v", ran.Load(), err)
	}
}

type recorder struct{ sizes []int }

func (r *recorder) Send(m *pb.ScanResponse) error {
	r.sizes = append(r.sizes, len(m.Nodes)+len(m.Edges))
	return nil
}

func TestStreamBatches(t *testing.T) {
	nodes := make([]*pb.Node, 7)
	r := &recorder{}
	if err := StreamNodes(r, nodes, 3); err != nil {
		t.Fatal(err)
	}
	if len(r.sizes) != 3 || r.sizes[0] != 3 || r.sizes[2] != 1 {
		t.Fatalf("batches = %v", r.sizes)
	}
	r = &recorder{}
	_ = StreamEdges(r, make([]*pb.Edge, 120), 0)
	if len(r.sizes) != 3 || r.sizes[0] != DefaultBatchSize {
		t.Fatalf("edge batches = %v", r.sizes)
	}
}
