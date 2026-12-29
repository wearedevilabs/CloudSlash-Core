// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package scankit

import (
	pb "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
)

// DefaultBatchSize is the number of items sent per stream message.
const DefaultBatchSize = 50

// Sender is the part of the scan stream a plugin sends results on.
type Sender interface {
	Send(*pb.ScanResponse) error
}

// StreamNodes sends nodes in batches. A batchSize of zero or less uses
// DefaultBatchSize.
func StreamNodes(s Sender, nodes []*pb.Node, batchSize int) error {
	if batchSize <= 0 {
		batchSize = DefaultBatchSize
	}
	for i := 0; i < len(nodes); i += batchSize {
		end := min(i+batchSize, len(nodes))
		if err := s.Send(&pb.ScanResponse{Nodes: nodes[i:end]}); err != nil {
			return err
		}
	}
	return nil
}

// StreamEdges sends edges in batches. A batchSize of zero or less uses
// DefaultBatchSize.
func StreamEdges(s Sender, edges []*pb.Edge, batchSize int) error {
	if batchSize <= 0 {
		batchSize = DefaultBatchSize
	}
	for i := 0; i < len(edges); i += batchSize {
		end := min(i+batchSize, len(edges))
		if err := s.Send(&pb.ScanResponse{Edges: edges[i:end]}); err != nil {
			return err
		}
	}
	return nil
}
