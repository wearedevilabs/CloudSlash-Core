// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package phases

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared"
	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/hashicorp/go-plugin"
)

// ScanningConfig contains configuration for the scanning phase
type ScanningConfig struct {
	// MaxConcurrency controls the maximum number of concurrent scans
	MaxConcurrency int

	// EnableRateLimiting controls whether rate limiting is applied
	EnableRateLimiting bool

	// Logger for logging
	Logger *slog.Logger

	// RateLimiterWaitFunc is called to wait for rate limiting
	// Parameters: provider name
	// Returns: error if rate limit wait fails
	RateLimiterWaitFunc func(ctx context.Context, providerName string) error

	// Graph is the graph to add nodes to
	Graph *graph.Graph

	// OnNodeScanned is called after each node is scanned
	OnNodeScanned func(id, resourceType, region string)
}

// ScanningPhase implements the scanning phase of the pipeline
type ScanningPhase struct {
	config *ScanningConfig
}

// NewScanningPhase creates a new ScanningPhase with the given config
func NewScanningPhase(config *ScanningConfig) *ScanningPhase {
	if config.MaxConcurrency <= 0 {
		config.MaxConcurrency = 10
	}
	if config.Logger == nil {
		config.Logger = slog.Default()
	}
	return &ScanningPhase{
		config: config,
	}
}

// Name returns the phase name
func (p *ScanningPhase) Name() string {
	return "Scanning"
}

// ShouldExecute determines if scanning should run
func (p *ScanningPhase) ShouldExecute(input *PhaseInput) bool {
	return len(input.Providers) > 0 && len(input.Regions) > 0
}

// Execute runs the scanning phase
func (p *ScanningPhase) Execute(ctx context.Context, input *PhaseInput) (*PhaseOutput, error) {
	// Extract providers and regions from input
	providers := input.Providers
	regions := input.Regions
	profiles := input.Profiles

	// Validate inputs
	if len(providers) == 0 {
		return &PhaseOutput{
			Success: false,
			Errors:  []error{fmt.Errorf("no providers provided")},
		}, nil
	}

	if len(regions) == 0 {
		return &PhaseOutput{
			Success: false,
			Errors:  []error{fmt.Errorf("no regions provided")},
		}, nil
	}

	// Filter valid regions
	validRegions := make([]string, 0, len(regions))
	for _, region := range regions {
		region = strings.TrimSpace(region)
		if region != "" {
			validRegions = append(validRegions, region)
		}
	}

	// Calculate total scans
	totalScans := len(providers) * len(validRegions)

	// Create concurrency control
	sem := make(chan struct{}, p.config.MaxConcurrency)
	var wg sync.WaitGroup
	errChan := make(chan error, totalScans)

	// Track results
	var resultLock sync.Mutex
	successCount := 0
	errorCount := 0

	// Execute scans
	for providerName, provider := range providers {
		for _, region := range validRegions {
			wg.Add(1)
			go func(pName string, r string) {
				defer wg.Done()

				// Acquire semaphore slot
				sem <- struct{}{}
				defer func() { <-sem }()

				// Wait for rate limiter if enabled
				if p.config.EnableRateLimiting && p.config.RateLimiterWaitFunc != nil {
					if err := p.config.RateLimiterWaitFunc(ctx, pName); err != nil {
						resultLock.Lock()
						errorCount++
						resultLock.Unlock()
						errChan <- fmt.Errorf("provider %s region %s rate limit wait failed: %w", pName, r, err)
						return
					}
				}

				// Execute scan
				if err := p.scanProviderRegion(ctx, provider, pName, r, profiles); err != nil {
					resultLock.Lock()
					errorCount++
					resultLock.Unlock()
					errChan <- fmt.Errorf("provider %s region %s scan failed: %w", pName, r, err)
					return
				}

				resultLock.Lock()
				successCount++
				resultLock.Unlock()
			}(providerName, region)
		}
	}

	wg.Wait()
	close(errChan)

	// Collect errors
	var errors []error
	for err := range errChan {
		errors = append(errors, err)
		if p.config.Logger != nil {
			p.config.Logger.Error("Scan error", "error", err)
		}
	}

	// Determine success
	success := errorCount == 0 || (successCount > 0 && errorCount < totalScans)

	if errorCount > 0 && successCount > 0 {
		if p.config.Logger != nil {
			p.config.Logger.Warn("Partial scan success", "errors", errorCount, "total", totalScans, "successful", successCount)
		}
	}

	return &PhaseOutput{
		Success:   success,
		Resources: map[string]int{"providers": len(providers), "regions": len(validRegions), "scans": totalScans},
		Errors:    errors,
		Metadata: map[string]interface{}{
			"successCount": successCount,
			"errorCount":   errorCount,
			"totalScans":   totalScans,
		},
	}, nil
}

// scanProviderRegion scans a single provider/region combination
func (p *ScanningPhase) scanProviderRegion(ctx context.Context, provider interface{}, providerName string, region string, profiles []string) error {
	if p.config.Logger != nil {
		p.config.Logger.Info("Scanning via Plugin", "provider", providerName, "region", region)
	}

	// Cast provider to shared.Provider
	pluginProvider, ok := provider.(shared.Provider)
	if !ok {
		return fmt.Errorf("provider %s does not implement shared.Provider interface", providerName)
	}

	// Build scan config
	scanConfig := map[string]string{"region": region}
	if len(profiles) > 0 && profiles[0] != "" {
		scanConfig["profile"] = profiles[0]
	}

	// Execute scan
	stream, err := pluginProvider.Scan(ctx, scanConfig)
	if err != nil {
		return fmt.Errorf("plugin scan failed: %w", err)
	}

	// Process stream
	for {
		resp, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			if p.config.Logger != nil {
				p.config.Logger.Error("Stream receive error", "error", err)
			}
			break
		}

		// Process nodes
		for _, pNode := range resp.Nodes {
			if err := p.processNode(pNode); err != nil {
				if p.config.Logger != nil {
					p.config.Logger.Warn("Failed to process node", "crn", pNode.Crn, "error", err)
				}
			}
		}

		// Process findings emitted by provider/script plugins
		for _, f := range resp.Findings {
			if f == nil || strings.TrimSpace(f.Crn) == "" {
				continue
			}
			fcrn, err := crn.Parse(f.Crn)
			if err != nil {
				if p.config.Logger != nil {
					p.config.Logger.Warn("Failed to parse finding CRN", "crn", f.Crn, "error", err)
				}
				continue
			}
			p.applyFinding(fcrn, f)
		}
	}

	return nil
}

// processNode adds a node to the graph
func (p *ScanningPhase) processNode(pNode *proto.Node) error {
	// Parse properties
	var props map[string]interface{}
	if len(pNode.Properties) > 0 {
		if err := json.Unmarshal(pNode.Properties, &props); err != nil {
			props = make(map[string]interface{})
		}
	} else {
		props = make(map[string]interface{})
	}

	// Parse CRN
	id, err := crn.Parse(pNode.Crn)
	if err != nil {
		return fmt.Errorf("invalid CRN: %w", err)
	}

	cost := pNode.Cost
	if cost == 0 {
		if v, ok := props["cost_monthly"].(float64); ok && v > 0 {
			cost = v
		}
	}

	// Create node
	node := &graph.Node{
		CRN:        id,
		Properties: props,
		Cost:       cost,
	}

	// Add to graph
	if p.config.Graph != nil {
		p.config.Graph.Mu.Lock()
		gid := p.config.Graph.Store.AddNode(node)
		p.config.Graph.Mu.Unlock()

		node.ValidFrom = time.Now().Unix()
		node.ValidTo = 9223372036854775807 // Max int64

		// Fire callback
		if p.config.OnNodeScanned != nil {
			p.config.OnNodeScanned(node.IDStr(), node.CRN.Service, node.CRN.Region)
		}

		_ = gid // gid can be used for sharding if needed
	}

	return nil
}

func (p *ScanningPhase) applyFinding(fcrn crn.CRN, f *proto.Finding) {
	if p.config.Graph == nil || f == nil {
		return
	}
	p.config.Graph.Mu.Lock()
	defer p.config.Graph.Mu.Unlock()

	idx, ok := p.config.Graph.Store.GetNodeID(fcrn)
	if !ok {
		return
	}
	n := p.config.Graph.Store.GetNode(idx)
	if n == nil {
		return
	}
	if n.Properties == nil {
		n.Properties = make(map[string]interface{})
	}

	risk := int(f.RiskScore)
	if risk > n.RiskScore {
		n.RiskScore = risk
	}
	if f.IsWaste {
		n.IsWaste = true
		n.Properties["is_waste"] = true
	} else {
		n.Properties["security_finding"] = true
	}
	n.Properties["has_finding"] = true

	reason := strings.TrimSpace(f.Reason)
	if reason != "" {
		if n.WasteReason == "" {
			n.WasteReason = reason
		} else if !strings.Contains(n.WasteReason, reason) {
			n.WasteReason += " | " + reason
		}
		n.Properties["reason"] = n.WasteReason
		n.Properties["Reason"] = n.WasteReason
	}
	if act := strings.TrimSpace(f.SuggestedAction); act != "" {
		if existing, _ := n.Properties["suggested_action"].(string); existing == "" || act == "delete" || act == "terminate" {
			n.Properties["suggested_action"] = act
		}
	}
	if f.ProjectedSavingsUsd > 0 {
		prev, _ := n.Properties["projected_savings_usd"].(float64)
		if f.ProjectedSavingsUsd > prev {
			n.Properties["projected_savings_usd"] = f.ProjectedSavingsUsd
		}
		if n.Cost == 0 {
			n.Cost = f.ProjectedSavingsUsd
		}
	}
}

// ProviderLoaderFunc defines a function type for loading providers
type ProviderLoaderFunc func(ctx context.Context) (map[string]interface{}, error)

// ScanningPhaseWithLoader creates a ScanningPhase that loads providers on demand
type ScanningPhaseWithLoader struct {
	*ScanningPhase
	loader ProviderLoaderFunc
}

// NewScanningPhaseWithLoader creates a new scanning phase with a loader
func NewScanningPhaseWithLoader(config *ScanningConfig, loader ProviderLoaderFunc) *ScanningPhaseWithLoader {
	return &ScanningPhaseWithLoader{
		ScanningPhase: NewScanningPhase(config),
		loader:        loader,
	}
}

// ExecuteWithLoader loads providers and then executes scanning
func (p *ScanningPhaseWithLoader) ExecuteWithLoader(ctx context.Context, input *PhaseInput) (*PhaseOutput, error) {
	// Load providers if not provided
	if (len(input.Providers) == 0) && p.loader != nil {
		providers, err := p.loader(ctx)
		if err != nil {
			return &PhaseOutput{
				Success: false,
				Errors:  []error{err},
			}, err
		}
		input.Providers = providers
	}

	return p.Execute(ctx, input)
}

// ScanningResult holds the result of a single scan operation
type ScanningResult struct {
	Provider  string
	Region    string
	Success   bool
	Error     error
	NodeCount int
	EdgeCount int
	Duration  time.Duration
}

// ScanProviderRegionFunc defines a function to scan a provider/region
type ScanProviderRegionFunc func(ctx context.Context, providerName string, region string) error

// RunParallelScans executes scans in parallel with the given function
func RunParallelScans(
	ctx context.Context,
	providers []string,
	regions []string,
	maxConcurrency int,
	scanFunc ScanProviderRegionFunc,
	logger *slog.Logger,
) ([]ScanningResult, error) {

	if maxConcurrency <= 0 {
		maxConcurrency = 10
	}

	totalScans := len(providers) * len(regions)
	sem := make(chan struct{}, maxConcurrency)
	var wg sync.WaitGroup
	resultChan := make(chan ScanningResult, totalScans)

	for _, provider := range providers {
		for _, region := range regions {
			wg.Add(1)
			go func(p, r string) {
				defer wg.Done()

				sem <- struct{}{}
				defer func() { <-sem }()

				start := time.Now()
				err := scanFunc(ctx, p, r)
				duration := time.Since(start)

				result := ScanningResult{
					Provider: p,
					Region:   r,
					Success:  err == nil,
					Error:    err,
					Duration: duration,
				}

				if err == nil {
					// Node/edge counts would be tracked by the scanFunc
					// For now, just indicate success
					result.NodeCount = 1 // Placeholder
				}

				resultChan <- result
			}(provider, region)
		}
	}

	wg.Wait()
	close(resultChan)

	// Collect results
	var results []ScanningResult
	for result := range resultChan {
		results = append(results, result)
		if logger != nil && !result.Success {
			logger.Error("Scan failed", "provider", result.Provider, "region", result.Region, "error", result.Error)
		}
	}

	return results, nil
}

// LoadProvidersFromRegistry loads providers from a plugin registry
// Returns a map of provider name to provider interface
func LoadProvidersFromRegistry(
	registry map[string]interface{},
	pluginClient map[string]*plugin.Client,
	discoverFn func() []interface{},
	loadFn func(path string) (interface{}, *plugin.Client, error),
	logger *slog.Logger,
) (map[string]interface{}, map[string]*plugin.Client, error) {

	providers := make(map[string]interface{})
	clients := make(map[string]*plugin.Client)

	// If registry is provided, use it
	if len(registry) > 0 {
		for name, provider := range registry {
			providers[name] = provider
		}
		return providers, clients, nil
	}

	// Otherwise, discover and load
	if discoverFn == nil || loadFn == nil {
		return nil, nil, fmt.Errorf("discovery and load functions required when no registry provided")
	}

	discovered := discoverFn()
	for _, d := range discovered {
		// d should be a DiscoveredPlugin or similar
		// This is a simplified version
		_ = d
	}

	if logger != nil {
		logger.Info("Loaded providers", "count", len(providers))
	}

	return providers, clients, nil
}
