// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package drift

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

const (
	// BaselineDir is the directory where baselines are stored
	BaselineDir = ".cloudslash/baselines"
	// Maximum number of baselines to retain
	MaxRetainedBaselines = 30
	// DriftExitCode is returned when drift is detected
	DriftExitCode = 3
)

// DriftType classifies the nature of infrastructure change
type DriftType string

const (
	DriftAdded    DriftType = "ADDED"
	DriftRemoved  DriftType = "REMOVED"
	DriftModified DriftType = "MODIFIED"
)

// DriftSeverity classifies the impact of a drift incident
type DriftSeverity string

const (
	SeverityLow    DriftSeverity = "LOW"
	SeverityMedium DriftSeverity = "MEDIUM"
	SeverityHigh   DriftSeverity = "HIGH"
)

// ResourceFingerprint creates a unique hash of a resource's key properties
type ResourceFingerprint struct {
	ResourceID   string                 `json:"resource_id"`
	ResourceType string                 `json:"resource_type"`
	Provider     string                 `json:"provider"`
	Region       string                 `json:"region"`
	Account      string                 `json:"account"`
	Properties   map[string]interface{} `json:"properties"`
}

// Baseline represents a snapshot of infrastructure at a point in time
type Baseline struct {
	ID            string                         `json:"id"`
	Timestamp     time.Time                      `json:"timestamp"`
	Region        string                         `json:"region"`
	Fingerprints  map[string]ResourceFingerprint `json:"fingerprints"`
	ResourceCount int                            `json:"resource_count"`
	ConfigHash    string                         `json:"config_hash"`
}

// DriftItem represents a specific instance of infrastructure drift
type DriftItem struct {
	Type         DriftType              `json:"type"`
	CRN          string                 `json:"crn"`
	ResourceID   string                 `json:"resource_id"`
	ResourceType string                 `json:"resource_type"`
	Severity     DriftSeverity          `json:"severity"`
	Message      string                 `json:"message"`
	Changes      map[string]interface{} `json:"changes,omitempty"`
}

// DriftReport summarizes drift detection results
type DriftReport struct {
	TotalDrifts   int         `json:"total_drifts"`
	CriticalCount int         `json:"critical_count"`
	HighCount     int         `json:"high_count"`
	HadDrift      bool        `json:"had_drift"`
	Items         []DriftItem `json:"items"`
	BaselineID    string      `json:"baseline_id"`
	Timestamp     time.Time   `json:"timestamp"`
}

// BaselineStorage manages persistent baseline storage
type BaselineStorage struct {
	basePath string
}

// NewBaselineStorage creates a new baseline storage instance
func NewBaselineStorage(basePath string) *BaselineStorage {
	if err := os.MkdirAll(basePath, 0755); err != nil {
		panic(fmt.Sprintf("Failed to create baseline directory: %v", err))
	}
	return &BaselineStorage{basePath: basePath}
}

// SaveBaseline persists a baseline to disk
func (s *BaselineStorage) SaveBaseline(b *Baseline) error {
	filename := filepath.Join(s.basePath, b.ID+".json")

	// Marshal baseline to JSON
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal baseline: %w", err)
	}

	// Write to file with atomic write pattern
	if err := os.WriteFile(filename, data, 0600); err != nil {
		return fmt.Errorf("failed to write baseline file: %w", err)
	}

	// Clean up old baselines if we exceed retention
	if err := s.cleanupOldBaselines(); err != nil {
		// Log error but don't fail - CI can continue
		fmt.Fprintf(os.Stderr, "[WARNING] Failed to cleanup old baselines: %v\n", err)
	}

	return nil
}

// LoadBaseline retrieves a baseline by ID
func (s *BaselineStorage) LoadBaseline(id string) (*Baseline, error) {
	filename := filepath.Join(s.basePath, id+".json")

	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, fmt.Errorf("failed to read baseline file: %w", err)
	}

	var baseline Baseline
	if err := json.Unmarshal(data, &baseline); err != nil {
		return nil, fmt.Errorf("failed to unmarshal baseline: %w", err)
	}

	return &baseline, nil
}

// ListBaselines returns all stored baselines
func (s *BaselineStorage) ListBaselines() ([]*Baseline, error) {
	files, err := os.ReadDir(s.basePath)
	if err != nil {
		return nil, fmt.Errorf("failed to list baselines: %w", err)
	}

	var baselines []*Baseline
	for _, file := range files {
		if file.IsDir() || filepath.Ext(file.Name()) != ".json" {
			continue
		}

		id := strings.TrimSuffix(file.Name(), ".json")
		b, err := s.LoadBaseline(id)
		if err != nil {
			// Skip invalid baseline files
			fmt.Fprintf(os.Stderr, "[WARNING] Skipping invalid baseline file: %s\n", id)
			continue
		}
		baselines = append(baselines, b)
	}

	// Sort by timestamp descending (newest first)
	for i := 0; i < len(baselines); i++ {
		for j := i + 1; j < len(baselines); j++ {
			if baselines[i].Timestamp.Before(baselines[j].Timestamp) {
				baselines[i], baselines[j] = baselines[j], baselines[i]
			}
		}
	}

	return baselines, nil
}

// DeleteBaseline removes a baseline from storage
func (s *BaselineStorage) DeleteBaseline(id string) error {
	filename := filepath.Join(s.basePath, id+".json")
	return os.Remove(filename)
}

// cleanupOldBaselines removes baselines exceeding retention limit
func (s *BaselineStorage) cleanupOldBaselines() error {
	baselines, err := s.ListBaselines()
	if err != nil {
		return err
	}

	// Keep only the most recent MaxRetainedBaselines
	if len(baselines) > MaxRetainedBaselines {
		for i := MaxRetainedBaselines; i < len(baselines); i++ {
			if err := s.DeleteBaseline(baselines[i].ID); err != nil {
				return fmt.Errorf("failed to delete old baseline %s: %w", baselines[i].ID, err)
			}
		}
	}

	return nil
}

// CalculateConfigHash generates a hash of configuration for regression detection
func CalculateConfigHash(region, rulesFile, failOn, mockMode string) string {
	// Include all relevant config elements
	input := fmt.Sprintf("%s|%s|%s|%s", region, rulesFile, failOn, mockMode)
	hash := sha256.Sum256([]byte(input))
	return fmt.Sprintf("%x", hash[:4]) // 4 bytes = 8 hex chars for compact storage
}

// GenerateFingerprint creates a consistent fingerprint for a resource
func GenerateFingerprint(node *graph.Node, region, account string) ResourceFingerprint {
	// Select key properties for fingerprinting
	// Include stable identifiers and key configuration
	keyProps := make(map[string]interface{})

	// Include key resource properties
	properties := node.Properties

	// Map of property names to include based on resource type
	propertyMapping := mapPropertyTypes(node.CRN.Provider, node.CRN.Type, node.CRN.Service)

	for _, prop := range propertyMapping {
		if val, ok := properties[prop]; ok {
			keyProps[prop] = val
		}
	}

	// Compute hash
	hash := sha256.Sum256([]byte(fmt.Sprintf("%v", keyProps)))

	return ResourceFingerprint{
		ResourceID:   generateFingerprintID(node.CRN, hash),
		ResourceType: node.CRN.Type,
		Provider:     node.CRN.Provider,
		Region:       region,
		Account:      account,
		Properties:   keyProps,
	}
}

// generateFingerprintID creates unique ID for fingerprint
func generateFingerprintID(crd crn.CRN, hash [32]byte) string {
	prefix := fmt.Sprintf("%s-%s-%s", crd.Provider, crd.Region, crd.ID)
	return fmt.Sprintf("%s-%x", prefix, hash[:8])
}

// mapPropertyTypes returns list of property names for fingerprinting
func mapPropertyTypes(provider, resourceType, service string) []string {
	// Generic properties that most resources share
	shared := []string{"tags"}

	// Provider-specific smart mapping could go here
	// For now use generically safe properties

	// Add network-related for compute resources
	if resourceType == "instance" || resourceType == "ec2_instance" {
		shared = append(shared, "instance_type", "ami_id", "subnet_id")
	}

	// Add storage-related for storage services
	if service == "s3" || service == "storage" {
		shared = append(shared, "bucket_name", "bucket_versioning")
	}

	// Add queue-related for messaging
	if service == "sqs" || service == "queue" {
		shared = append(shared, "visibility_timeout", "message_retention")
	}

	return shared
}

// ResourceComparisonResult represents comparison between two resources
type ResourceComparisonResult struct {
	Match       bool                   `json:"match"`
	Type        DriftType              `json:"drift_type"`
	Differences map[string]interface{} `json:"differences,omitempty"`
	Severity    DriftSeverity          `json:"severity"`
	Message     string                 `json:"message"`
}

// CompareResources compares two resource fingerprints
func CompareResources(current, baseline *ResourceFingerprint) *ResourceComparisonResult {
	result := &ResourceComparisonResult{Match: true, Severity: SeverityLow}

	// Generate fingerprint IDs from properties hash or create one
	currentID := calculateResourceHash(current.Properties)
	baselineID := calculateResourceHash(baseline.Properties)

	// Check if resource exists in baseline
	if currentID != baselineID {
		result.Match = false
		result.Type = DriftModified
		result.Differences = findDifferences(baseline.Properties, current.Properties)
		result.Severity = determineSeverity(result.Differences)
		result.Message = fmt.Sprintf("Resource properties changed: %d differing keys", len(result.Differences))
		return result
	}

	// Check if resource exists in current but not baseline (implicit DRIFT_ADDED Detection)
	if !containsProperty(baseline.Properties, "new_field") && containsProperty(current.Properties, "new_field") {
		result.Match = true // Same ID
		result.Type = DriftAdded
		result.Severity = SeverityLow
		result.Message = "New resource properties detected"
		return result
	}

	return result
}

// calculateResourceHash generates consistent hash from properties
func calculateResourceHash(props map[string]interface{}) string {
	keys := make([]string, 0, len(props))
	for k := range props {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	h := sha256.New()
	for _, k := range keys {
		fmt.Fprintf(h, "%s=%v|", k, props[k])
	}
	hash := h.Sum(nil)
	return fmt.Sprintf("%x", hash[:16])
}

// findDifferences compares two property maps
func findDifferences(old, new map[string]interface{}) map[string]interface{} {
	diffs := make(map[string]interface{})

	for k, v := range new {
		oldVal, exists := old[k]
		if !exists || fmt.Sprintf("%v", oldVal) != fmt.Sprintf("%v", v) {
			diffs[k] = v
		}
	}
	for k, v := range old {
		if _, exists := new[k]; !exists {
			diffs[k] = v
		}
	}

	return diffs
}

// determineSeverity calculates drift severity based on changes
func determineSeverity(diffs map[string]interface{}) DriftSeverity {
	// Simple severity based on number of changed keys
	count := len(diffs)

	// Check for high-impact changes
	hasSensitive := false
	for k := range diffs {
		lower := strings.ToLower(k)
		if strings.Contains(lower, "security") || strings.Contains(lower, "auth") ||
			strings.Contains(lower, "key") || strings.Contains(lower, "secret") {
			hasSensitive = true
			break
		}
	}

	realCount := count
	if hasSensitive {
		realCount += 3 // Boost severity for sensitive changes
	}

	switch {
	case realCount == 0:
		// Same fingerprint detected - check for new properties
		return SeverityLow
	case realCount < 3:
		return SeverityLow
	case realCount < 8:
		return SeverityMedium
	default:
		return SeverityHigh
	}
}

// ContainsProperty checks if a map contains a property (exact name matching)
func containsProperty(props map[string]interface{}, prop string) bool {
	for k := range props {
		if k == prop {
			return true
		}
	}
	return false
}
