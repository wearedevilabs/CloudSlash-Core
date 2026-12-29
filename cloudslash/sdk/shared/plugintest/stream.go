// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package plugintest

import (
	"context"
	"sync"

	"google.golang.org/grpc/metadata"

	pb "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
)

// ScanStream is an in-memory pb.Provider_ScanServer that records everything a
// plugin streams. Use it to unit-test a plugin's Scan without a gRPC server.
type ScanStream struct {
	ctx context.Context

	mu    sync.Mutex
	nodes []*pb.Node
	edges []*pb.Edge
}

// NewScanStream returns a stream whose context is ctx.
func NewScanStream(ctx context.Context) *ScanStream { return &ScanStream{ctx: ctx} }

// Send records a response.
func (s *ScanStream) Send(r *pb.ScanResponse) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nodes = append(s.nodes, r.GetNodes()...)
	s.edges = append(s.edges, r.GetEdges()...)
	return nil
}

// Nodes returns the nodes streamed so far.
func (s *ScanStream) Nodes() []*pb.Node {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*pb.Node(nil), s.nodes...)
}

// Edges returns the edges streamed so far.
func (s *ScanStream) Edges() []*pb.Edge {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*pb.Edge(nil), s.edges...)
}

func (s *ScanStream) Context() context.Context     { return s.ctx }
func (s *ScanStream) SetHeader(metadata.MD) error  { return nil }
func (s *ScanStream) SendHeader(metadata.MD) error { return nil }
func (s *ScanStream) SetTrailer(metadata.MD)       {}
func (s *ScanStream) SendMsg(m any) error {
	if r, ok := m.(*pb.ScanResponse); ok {
		return s.Send(r)
	}
	return nil
}
func (s *ScanStream) RecvMsg(any) error { return nil }
