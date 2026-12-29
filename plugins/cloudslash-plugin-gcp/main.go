// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/hashicorp/go-plugin"

	gcp "github.com/DrSkyle/cloudslash-plugin-gcp/gcp"
	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared"
	pb "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
	graph "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/scangraph"
)

// GCPProvider implements the CloudSlash gRPC plugin contract for Google Cloud Platform.
// Scans: GCE Instances, Persistent Disks, GKE Clusters, Cloud SQL Instances,
// GCS Buckets, and BigQuery Datasets using Application Default Credentials (ADC).
type GCPProvider struct {
	pb.UnimplementedProviderServer
}

const (
	gcpPluginName    = "cloudslash-plugin-gcp"
	gcpPluginVersion = "2.0.0"
	gcpProviderName  = "GCP"
)

// GetMetadata returns the GCP plugin's metadata including capabilities and health status.
func (p *GCPProvider) GetMetadata(ctx context.Context, req *pb.GetMetadataRequest) (*pb.GetMetadataResponse, error) {
	return &pb.GetMetadataResponse{
		PluginName:    gcpPluginName,
		PluginVersion: gcpPluginVersion,
		ProviderName:  gcpProviderName,
		Capabilities: []*pb.Capability{
			{Name: "discovery", Version: "2.0.0", Available: true},
			{Name: "remediation", Version: "2.0.0", Available: true},
			{Name: "quarantine", Version: "2.0.0", Available: false},
			{Name: "rightsize", Version: "2.0.0", Available: false},
			{Name: "pricing", Version: "2.0.0", Available: false},
		},
		Health: &pb.HealthStatus{
			State:              pb.HealthStatus_HEALTHY,
			Message:            "Plugin initialized and ready",
			LastCheckTimestamp: 0,
		},
		Metadata: map[string]string{
			"cloud_provider":     "gcp",
			"supported_services": "compute,gke,cloudsql,gcs,bigquery,cloudrun,pubsub,memorystore,functions,spanner,dataproc",
		},
	}, nil
}

func (p *GCPProvider) Handshake(_ context.Context, _ *pb.HandshakeRequest) (*pb.HandshakeResponse, error) {
	return &pb.HandshakeResponse{
		Compatible:    true,
		PluginVersion: gcpPluginVersion,
		Message:       "GCP Plugin Ready — scanning GCE, Disks, GKE, Cloud SQL, GCS, BigQuery, Cloud Run, Pub/Sub, Memorystore, Cloud Functions",
	}, nil
}

func (p *GCPProvider) Scan(req *pb.ScanRequest, stream pb.Provider_ScanServer) error {
	ctx := stream.Context()

	projectID := req.Config["project_id"]
	if projectID == "" {
		return fmt.Errorf("gcp plugin: project_id is required in scan config")
	}

	// Build a local graph to hold scan results.
	g := graph.New()

	// Create the scanner using Application Default Credentials.
	scanner := gcp.NewScanner(projectID, g)

	// Run all scanners — errors are non-fatal (partial data is better than nothing).
	scanners := []struct {
		name string
		fn   func(context.Context) error
	}{
		{"GCEInstances", scanner.ScanInstances},
		{"PersistentDisks", scanner.ScanDisks},
		{"GKEClusters", scanner.ScanGKEClusters},
		{"CloudSQLInstances", scanner.ScanCloudSQLInstances},
		{"GCSBuckets", scanner.ScanGCSBuckets},
		{"BigQueryDatasets", scanner.ScanBigQueryDatasets},
		{"CloudRunServices", scanner.ScanCloudRunServices},
		{"PubSubTopics", scanner.ScanPubSubTopics},
		{"Memorystore", scanner.ScanMemorystore},
		{"CloudFunctions", scanner.ScanCloudFunctions},
		{"CloudSpanner", scanner.ScanCloudSpanner},
		{"Dataproc", scanner.ScanDataprocClusters},
	}

	var scanErrors []error
	for _, sc := range scanners {
		if err := sc.fn(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "gcp: %s scan warning: %v\n", sc.name, err)
			scanErrors = append(scanErrors, fmt.Errorf("%s: %w", sc.name, err))
		}
	}

	// Stream results in batches of 50.
	const batchSize = 50
	nodeBatch := make([]*pb.Node, 0, batchSize)

	for _, n := range g.Nodes() {
		propsBytes, _ := json.Marshal(n.Properties)
		nodeBatch = append(nodeBatch, &pb.Node{
			Crn:        n.IDStr(),
			Properties: propsBytes,
			Cost:       n.Cost,
		})

		if len(nodeBatch) >= batchSize {
			if err := stream.Send(&pb.ScanResponse{Nodes: nodeBatch}); err != nil {
				return err
			}
			nodeBatch = make([]*pb.Node, 0, batchSize)
		}
	}
	if len(nodeBatch) > 0 {
		if err := stream.Send(&pb.ScanResponse{Nodes: nodeBatch}); err != nil {
			return err
		}
	}

	// Stream edges.
	const edgeBatch = 50
	edgesBuf := make([]*pb.Edge, 0, edgeBatch)
	for _, e := range g.Edges() {
		edgesBuf = append(edgesBuf, &pb.Edge{
			SourceCrn: e.Source.String(),
			TargetCrn: e.Target.String(),
		})
		if len(edgesBuf) >= edgeBatch {
			if err := stream.Send(&pb.ScanResponse{Edges: edgesBuf}); err != nil {
				return err
			}
			edgesBuf = make([]*pb.Edge, 0, edgeBatch)
		}
	}
	if len(edgesBuf) > 0 {
		if err := stream.Send(&pb.ScanResponse{Edges: edgesBuf}); err != nil {
			return err
		}
	}

	return errors.Join(scanErrors...)
}

// CheckReversibility reports that no action on a GCP resource is proven reversible here.
// Reversible mutations go through Remediate, which records its own rollback snapshot.
func (p *GCPProvider) CheckReversibility(ctx context.Context, req *pb.ReversibilityRequest) (*pb.ReversibilityProof, error) {
	return &pb.ReversibilityProof{Safe: false, Reason: "GCP plugin does not implement quarantine; reversibility is established per action by Remediate snapshots"}, nil
}

// ApplyQuarantine is not supported: this plugin does not implement a hold state.
func (p *GCPProvider) ApplyQuarantine(ctx context.Context, req *pb.QuarantineRequest) (*pb.QuarantineResponse, error) {
	return &pb.QuarantineResponse{Success: false}, errors.New("GCP plugin does not implement quarantine")
}

// RenderDetail returns a ViewModel and available Actions for a GCP resource.
func (p *GCPProvider) RenderDetail(ctx context.Context, req *pb.RenderDetailRequest) (*pb.RenderDetailResponse, error) {
	fields := []*pb.FormField{
		{Label: "Resource ID", Value: req.ResourceId, Type: "text", ReadOnly: true},
		{Label: "Resource Type", Value: req.ResourceType, Type: "text", ReadOnly: true},
	}

	view := &pb.ViewModel{
		Content: &pb.ViewModel_FormView{
			FormView: &pb.FormView{
				Fields: fields,
			},
		},
	}

	actions := []*pb.Action{} // Discovery-only plugin; no Remediator service registered.

	return &pb.RenderDetailResponse{
		View:    view,
		Actions: actions,
	}, nil
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println("cloudslash-plugin-gcp v1.0.0")
		return
	}

	plugin.Serve(&plugin.ServeConfig{
		HandshakeConfig: shared.Handshake,
		Plugins: map[string]plugin.Plugin{
			"provider": &shared.ProviderPlugin{Impl: &GCPProvider{}},
		},
		GRPCServer: plugin.DefaultGRPCServer,
	})
}
