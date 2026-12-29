// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

// Package main demonstrates a custom CloudSlash provider plugin.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared"
	pb "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
	"github.com/hashicorp/go-plugin"
)

// CustomProvider implements the CloudSlash gRPC Provider service interface.
type CustomProvider struct {
	pb.UnimplementedProviderServer
}

// Handshake performs capability and protocol version negotiation.
func (p *CustomProvider) Handshake(ctx context.Context, req *pb.HandshakeRequest) (*pb.HandshakeResponse, error) {
	return &pb.HandshakeResponse{
		Compatible:    true,
		PluginVersion: "1.0.0",
		Message:       "Custom Cloud Provider Ready",
	}, nil
}

// GetMetadata returns provider metadata and supported capabilities.
func (p *CustomProvider) GetMetadata(ctx context.Context, req *pb.GetMetadataRequest) (*pb.GetMetadataResponse, error) {
	return &pb.GetMetadataResponse{
		PluginName:    "cloudslash-plugin-custom",
		PluginVersion: "1.0.0",
		ProviderName:  "CustomCloud",
		Capabilities: []*pb.Capability{
			{Name: "discovery", Version: "1.0.0", Available: true},
			{Name: "remediation", Version: "1.0.0", Available: true},
		},
		Health: &pb.HealthStatus{
			State:   pb.HealthStatus_HEALTHY,
			Message: "Ready",
		},
	}, nil
}

// Scan queries the provider infrastructure and streams discovered nodes back to the core engine.
func (p *CustomProvider) Scan(req *pb.ScanRequest, stream pb.Provider_ScanServer) error {
	log.Printf("Received scan request: %v", req.Config)

	props, _ := json.Marshal(map[string]string{
		"status": "running",
		"cores":  "4",
		"memory": "16GB",
		"idle":   "true",
	})

	// Stream sample discovered resource
	node := &pb.Node{
		Crn:        "crn:devi:customcloud:us-central:compute:vm:acc-123:vm-001",
		Properties: props,
		Cost:       120.50,
	}

	if err := stream.Send(&pb.ScanResponse{Nodes: []*pb.Node{node}}); err != nil {
		return fmt.Errorf("failed to stream discovered node: %w", err)
	}

	return nil
}

// ApplyQuarantine puts an identified waste resource into a reversible isolation state.
func (p *CustomProvider) ApplyQuarantine(ctx context.Context, req *pb.QuarantineRequest) (*pb.QuarantineResponse, error) {
	log.Printf("Applying quarantine to resource %s", req.Crn)
	return &pb.QuarantineResponse{
		Success: true,
	}, nil
}

// CheckReversibility verifies whether a proposed action can be rolled back safely.
func (p *CustomProvider) CheckReversibility(ctx context.Context, req *pb.ReversibilityRequest) (*pb.ReversibilityProof, error) {
	return &pb.ReversibilityProof{
		Safe:   true,
		Reason: "Resource supports soft-quarantine tags without destructive state changes",
	}, nil
}

func main() {
	plugin.Serve(&plugin.ServeConfig{
		HandshakeConfig: shared.Handshake,
		Plugins: map[string]plugin.Plugin{
			"provider": &shared.ProviderPlugin{
				Impl: &CustomProvider{},
			},
		},
		GRPCServer: plugin.DefaultGRPCServer,
	})
}
