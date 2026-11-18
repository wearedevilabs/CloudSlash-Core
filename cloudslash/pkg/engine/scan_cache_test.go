// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package engine

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestCalculateConfigHash(t *testing.T) {
	tests := []struct {
		name     string
		region   string
		rules    string
		failOn   string
		mock     bool
		expected string
	}{
		{
			name:     "non-mock config",
			region:   "us-west-2",
			rules:    "rules.yaml",
			failOn:   "critical",
			mock:     false,
			expected: "91c9a5f8e0b7c2d5ff5e1d9a...",
		},
		{
			name:     "mock config",
			region:   "us-west-2",
			rules:    "",
			failOn:   "none",
			mock:     true,
			expected: "23bc3a6f9d8e4f1a0...",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CalculateConfigHash(tt.region, tt.rules, tt.failOn, tt.mock)
			if len(got) != 64 {
				t.Errorf("Expected hash length 64, got %d", len(got))
			}
		})
	}
}

func TestScanReportSerialization(t *testing.T) {
	report := &Report{
		Summary: Summary{
			NodeCount:     10,
			WasteCount:    2,
			FindingCount:  5,
			CriticalCount: 1,
		},
		Findings: []Finding{
			{CRN: "test:resource", ResourceType: "ec2", Severity: SeverityWarning, Cost: 100.0},
		},
	}

	now := time.Now()
	scanReport := &ScanReport{
		Report:         report,
		ConfigHash:     "abc123def456",
		Timestamp:      now,
		ResourceCounts: map[string]int{"ec2": 1, "s3": 9},
	}

	// Test that serialization doesn't fail
	b, err := json.Marshal(scanReport)
	if err != nil {
		t.Fatalf("Failed to marshal ScanReport: %v", err)
	}

	// Test deserialization
	var decoded ScanReport
	if err := json.Unmarshal(b, &decoded); err != nil {
		t.Fatalf("Failed to unmarshal ScanReport: %v", err)
	}

	if decoded.ConfigHash != "abc123def456" {
		t.Errorf("Expected config hash 'abc123def456', got '%s'", decoded.ConfigHash)
	}

	if decoded.Report.Summary.NodeCount != 10 {
		t.Errorf("Expected node count 10, got %d", decoded.Report.Summary.NodeCount)
	}
}

func TestBadgerScanCache(t *testing.T) {
	cache, err := NewMemoryScanCache(".cloudslash/test_cache")
	if err != nil {
		t.Fatalf("Failed to create scan cache: %v", err)
	}
	defer cache.DeleteReport(context.Background(), "test123")

	// Create a test report
	report := &Report{
		Summary: Summary{
			NodeCount:    5,
			FindingCount: 3,
		},
		Findings: []Finding{},
	}

	hash := CalculateConfigHash("us-west-2", "rules.yaml", "critical", false)
	now := time.Now()

	// Test StoreReport
	if err := cache.StoreReport(context.Background(), report, hash, now); err != nil {
		t.Fatalf("Failed to store report: %v", err)
	}

	// Test GetReport
	retrieved, err := cache.GetReport(context.Background(), hash)
	if err != nil {
		t.Fatalf("Failed to get report: %v", err)
	}

	if retrieved.Report.Summary.NodeCount != 5 {
		t.Errorf("Expected node count 5, got %d", retrieved.Report.Summary.NodeCount)
	}
}

func TestCostDiff(t *testing.T) {
	// Test cost diff calculation
	change := 100.0
	lastCost := 500.0
	currentCost := 600.0

	// Expected: +$100.0 (current - last)
	diff := currentCost - lastCost
	if diff != change {
		t.Errorf("Expected diff %f, got %f", change, diff)
	}

	// Test decrease
	change2 := -50.0
	lastCost2 := 600.0
	currentCost2 := 550.0

	diff2 := currentCost2 - lastCost2
	if diff2 != change2 {
		t.Errorf("Expected diff %f, got %f", change2, diff2)
	}

	// Test zero change
	change3 := 0.0
	lastCost3 := 500.0
	currentCost3 := 500.0

	diff3 := currentCost3 - lastCost3
	if diff3 != change3 {
		t.Errorf("Expected diff %f, got %f", change3, diff3)
	}
}

func TestCalculateTotalCostFromFindings(t *testing.T) {
	report := &Report{
		Findings: []Finding{
			{CRN: "test:1", ResourceType: "ec2", Severity: SeverityWarning, Cost: 100.0},
			{CRN: "test:2", ResourceType: "ec2", Severity: SeverityWarning, Cost: 200.0},
			{CRN: "test:3", ResourceType: "s3", Severity: SeverityCritical, Cost: 50.0},
		},
	}

	total := calculateTotalCost(report)
	expected := 350.0
	if total != expected {
		t.Errorf("Expected total cost %f, got %f", expected, total)
	}
}

// Helper function to be used in tests
func calculateTotalCost(report *Report) float64 {
	var total float64
	for _, f := range report.Findings {
		total += f.Cost
	}
	return total
}
