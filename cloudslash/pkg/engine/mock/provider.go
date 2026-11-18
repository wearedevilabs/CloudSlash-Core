// Package mock provides a synthetic provider for performance testing.
package mock

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"time"

	"github.com/DrSkyle/cloudslash-plugin-sdk/shared/crn"
	pb "github.com/DrSkyle/cloudslash-plugin-sdk/shared/proto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

// Provider is a mock cloud provider for testing and benchmarking.
type Provider struct {
	resourceCount int
	latency       time.Duration
	seed          int64
}

// Config holds provider configuration.
type Config struct {
	ResourceCount int
	Latency       time.Duration
	Seed          int64
}

// Option configures a Provider.
type Option func(*Provider)

// WithResourceCount sets the number of resources to generate.
func WithResourceCount(n int) Option {
	return func(p *Provider) {
		p.resourceCount = n
	}
}

// WithLatency sets the simulated API latency.
func WithLatency(d time.Duration) Option {
	return func(p *Provider) {
		p.latency = d
	}
}

// WithSeed sets the random seed for deterministic generation.
func WithSeed(seed int64) Option {
	return func(p *Provider) {
		p.seed = seed
	}
}

// NewProvider creates a new mock provider with the given options.
func NewProvider(opts ...Option) *Provider {
	p := &Provider{
		resourceCount: 10_000,
		latency:       50 * time.Millisecond,
		seed:          time.Now().UnixNano(),
	}

	for _, opt := range opts {
		opt(p)
	}

	return p
}

// Handshake implements the Provider interface.
func (p *Provider) Handshake(ctx context.Context, coreVersion string) (*pb.HandshakeResponse, error) {
	return &pb.HandshakeResponse{
		Compatible:    true,
		PluginVersion: "1.0.0",
		Message:       "Mock provider ready",
	}, nil
}

// scanClient implements grpc.ServerStreamingClient[pb.ScanResponse]
type scanClient struct {
	responses []*pb.ScanResponse
	index     int
}

func (s *scanClient) Recv() (*pb.ScanResponse, error) {
	if s.index >= len(s.responses) {
		return nil, io.EOF
	}
	res := s.responses[s.index]
	s.index++
	return res, nil
}

func (s *scanClient) Header() (metadata.MD, error) {
	return nil, nil
}

func (s *scanClient) Trailer() metadata.MD {
	return nil
}

func (s *scanClient) CloseSend() error {
	return nil
}

func (s *scanClient) Context() context.Context {
	return context.Background()
}

func (s *scanClient) SendMsg(m any) error {
	return nil
}

func (s *scanClient) RecvMsg(m any) error {
	return nil
}

// Scan generates synthetic resources.
func (p *Provider) Scan(ctx context.Context, config map[string]string) (grpc.ServerStreamingClient[pb.ScanResponse], error) {
	// #nosec G404 -- deterministic synthetic resource generation, not security material.
	rng := rand.New(rand.NewSource(p.seed))

	responses := make([]*pb.ScanResponse, 0)

	// Generate resources in batches
	batchSize := 100
	for i := 0; i < p.resourceCount; i += batchSize {
		nodes := make([]*pb.Node, 0, batchSize)

		for j := 0; j < batchSize && i+j < p.resourceCount; j++ {
			nodes = append(nodes, p.generateNode(rng, i+j))
		}

		responses = append(responses, &pb.ScanResponse{
			Nodes: nodes,
		})
	}

	return &scanClient{responses: responses}, nil
}

func (p *Provider) generateNode(rng *rand.Rand, index int) *pb.Node {
	resourceTypes := []string{"ec2", "s3", "iam", "lambda", "rds"}
	weights := []int{30, 25, 20, 15, 10} // percentages

	// Weighted random selection
	typeIdx := weightedRandom(rng, weights)
	resourceType := resourceTypes[typeIdx]
	cost := rng.Float64() * 10

	props := map[string]string{
		"region": []string{"us-east-1", "us-west-2", "eu-west-1"}[rng.Intn(3)],
		"cost":   fmt.Sprintf("%.2f", cost),
		"type":   resourceType,
	}
	propsJSON, _ := json.Marshal(props)

	return &pb.Node{
		Crn:        crn.New("mock", "us-east-1", resourceType, "resource", "123456789012", fmt.Sprintf("%s-%d", resourceType, index)).String(),
		Properties: propsJSON,
		Cost:       cost,
	}
}

func weightedRandom(rng *rand.Rand, weights []int) int {
	total := 0
	for _, w := range weights {
		total += w
	}

	r := rng.Intn(total)
	for i, w := range weights {
		r -= w
		if r < 0 {
			return i
		}
	}
	return len(weights) - 1
}

func (p *Provider) ApplyQuarantine(ctx context.Context, crn string, properties map[string]string) (bool, map[string]string, error) {
	return true, nil, nil
}

func (p *Provider) CheckReversibility(ctx context.Context, crn string, properties map[string]string) (bool, string, error) {
	return true, "", nil
}

func (p *Provider) PreflightCheck(ctx context.Context) (*pb.PreflightResponse, error) {
	return &pb.PreflightResponse{
		Ok:       true,
		Provider: "mock",
	}, nil
}

func (p *Provider) GetMetadata(ctx context.Context) (*pb.GetMetadataResponse, error) {
	return &pb.GetMetadataResponse{
		PluginName:    "mock",
		PluginVersion: "1.0.0",
		ProviderName:  "mock",
		Capabilities: []*pb.Capability{
			{Name: "discovery", Version: "1.0.0", Available: true},
		},
		Health: &pb.HealthStatus{
			State: pb.HealthStatus_HEALTHY,
		},
	}, nil
}

func (p *Provider) GetPricing(ctx context.Context, region string, service string) (*pb.PricingResponse, error) {
	return &pb.PricingResponse{
		Prices: map[string]float64{
			"ec2": 0.05,
			"s3":  0.02,
		},
	}, nil
}

func (p *Provider) GetLadders(ctx context.Context, resourceKind string) (*pb.GetLaddersResponse, error) {
	return &pb.GetLaddersResponse{}, nil
}

func (p *Provider) RenderDetail(ctx context.Context, resourceID string, resourceType string, paneContext map[string]string) (*pb.RenderDetailResponse, error) {
	return &pb.RenderDetailResponse{}, nil
}
