// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

// Package scankit holds helpers that every provider plugin otherwise has to
// write for itself: bounded background enrichment that is always waited for
// before results are streamed, and batched streaming of nodes and edges.
package scankit

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"sync"
)

// DefaultLimit is the number of enrichment tasks that run at once when
// NewGroup is given a non-positive limit.
const DefaultLimit = 8

// Group runs background enrichment tasks (metric lookups, per-resource detail
// calls) with bounded concurrency. Unlike a bare `go` statement, every task is
// tracked: Wait blocks until all of them finish, so a plugin can finish
// enriching nodes before it streams them.
//
// Go never blocks the caller, tasks stop starting once the context is
// cancelled, and a panic in one task is returned as an error instead of
// crashing the plugin.
type Group struct {
	sem  chan struct{}
	wg   sync.WaitGroup
	mu   sync.Mutex
	errs []error
}

// NewGroup returns a Group that runs at most limit tasks at once.
func NewGroup(limit int) *Group {
	if limit <= 0 {
		limit = DefaultLimit
	}
	return &Group{sem: make(chan struct{}, limit)}
}

// Go schedules fn. name identifies the task in any error it returns.
func (g *Group) Go(ctx context.Context, name string, fn func(context.Context) error) {
	g.wg.Add(1)
	go func() {
		defer g.wg.Done()
		select {
		case g.sem <- struct{}{}:
			defer func() { <-g.sem }()
		case <-ctx.Done():
			g.record(name, ctx.Err())
			return
		}
		if ctx.Err() != nil {
			g.record(name, ctx.Err())
			return
		}
		defer func() {
			if r := recover(); r != nil {
				g.record(name, fmt.Errorf("panic: %v\n%s", r, debug.Stack()))
			}
		}()
		if err := fn(ctx); err != nil {
			g.record(name, err)
		}
	}()
}

func (g *Group) record(name string, err error) {
	g.mu.Lock()
	g.errs = append(g.errs, fmt.Errorf("%s: %w", name, err))
	g.mu.Unlock()
}

// Wait blocks until every scheduled task has finished and returns the joined
// errors of the tasks that failed. The Group can be reused afterwards.
func (g *Group) Wait() error {
	g.wg.Wait()
	g.mu.Lock()
	defer g.mu.Unlock()
	err := errors.Join(g.errs...)
	g.errs = nil
	return err
}
