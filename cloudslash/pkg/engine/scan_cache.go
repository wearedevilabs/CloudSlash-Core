// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package engine

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

// ScanCache stores and retrieves scan results for tracking cost changes over time.
// Uses BadgerDB for persistence with scan configuration hash as key.
type ScanCache interface {
	// StoreReport saves a scan report with its configuration hash and timestamp.
	StoreReport(ctx context.Context, report *Report, configHash string, timestamp time.Time) error

	// GetReport retrieves a previous scan report by configuration hash.
	GetReport(ctx context.Context, configHash string) (*ScanReport, error)

	// GetLatestReport retrieves the most recent scan report across all configurations.
	GetLatestReport(ctx context.Context) (*ScanReport, error)

	// DeleteReport removes a scan report by configuration hash.
	DeleteReport(ctx context.Context, configHash string) error

	// ListReports retrieves all scan reports with pagination.
	ListReports(ctx context.Context, limit, offset int) ([]*ScanReport, error)
}

// ScanReport represents a stored scan result with metadata.
type ScanReport struct {
	Report         *Report        `json:"report"`
	ConfigHash     string         `json:"config_hash"`
	Timestamp      time.Time      `json:"timestamp"`
	ResourceCounts map[string]int `json:"resource_counts"`
	CostDiff       *CostDiff      `json:"cost_diff,omitempty"` // Set when comparing against previous scan
}

// CostDiff shows the difference between current and previous scans.
type CostDiff struct {
	AddedResources   []ResourceChange `json:"added_resources,omitempty"`
	RemovedResources []ResourceChange `json:"removed_resources,omitempty"`
	TotalCostChange  float64          `json:"total_cost_change"` // Positive = increase, negative = decrease
	AvgCostPerNode   float64          `json:"avg_cost_per_node"`
	LastScanCost     float64          `json:"last_scan_cost"`
	CurrentScanCost  float64          `json:"current_scan_cost"`
}

// ResourceChange represents a single resource's cost change.
type ResourceChange struct {
	CRN          string  `json:"crn"`
	ResourceType string  `json:"resource_type"`
	Region       string  `json:"region"`
	Cost         float64 `json:"cost"`
	OldCost      float64 `json:"old_cost,omitempty"`
}

// NewMemoryScanCache creates an in-memory scan cache.
// The path parameter is accepted for API compatibility but not used.
func NewMemoryScanCache(path string) (ScanCache, error) {
	return &memoryScanCache{
		reports: make(map[string]*ScanReport),
	}, nil
}

// memoryScanCache implements ScanCache using an in-memory map.
type memoryScanCache struct {
	mu      sync.RWMutex
	reports map[string]*ScanReport
}

func (c *memoryScanCache) StoreReport(ctx context.Context, report *Report, configHash string, timestamp time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	// Calculate resource counts
	resourceCounts := make(map[string]int)
	for _, f := range report.Findings {
		resourceCounts[f.ResourceType]++
	}

	scanReport := &ScanReport{
		Report:         report,
		ConfigHash:     configHash,
		Timestamp:      timestamp,
		ResourceCounts: resourceCounts,
	}

	// Store as JSON validation
	_, err := json.Marshal(scanReport)
	if err != nil {
		return fmt.Errorf("failed to marshal scan report: %w", err)
	}

	c.reports[configHash] = scanReport
	return nil
}

func (c *memoryScanCache) GetReport(ctx context.Context, configHash string) (*ScanReport, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	r, ok := c.reports[configHash]
	if !ok {
		return nil, fmt.Errorf("report not found for config hash: %s", configHash)
	}
	return r, nil
}

func (c *memoryScanCache) GetLatestReport(ctx context.Context) (*ScanReport, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	var latest *ScanReport
	for _, r := range c.reports {
		if latest == nil || r.Timestamp.After(latest.Timestamp) {
			latest = r
		}
	}
	return latest, nil
}

func (c *memoryScanCache) DeleteReport(ctx context.Context, configHash string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	delete(c.reports, configHash)
	return nil
}

func (c *memoryScanCache) ListReports(ctx context.Context, limit, offset int) ([]*ScanReport, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	var list []*ScanReport
	for _, r := range c.reports {
		list = append(list, r)
	}
	if offset > len(list) {
		return []*ScanReport{}, nil
	}
	list = list[offset:]
	if limit > 0 && len(list) > limit {
		list = list[:limit]
	}
	return list, nil
}

// CalculateConfigHash generates a hash of the scan configuration.
// This is used as the key for storing and retrieving scan results.
func CalculateConfigHash(region string, rulesFile string, failOn string, mockMode bool) string {
	h := sha256.New()
	h.Write([]byte(region))
	h.Write([]byte(rulesFile))
	h.Write([]byte(failOn))
	if mockMode {
		h.Write([]byte("mock"))
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}
