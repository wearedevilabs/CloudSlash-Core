// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package drift

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBaselineStorage_SaveAndLoad(t *testing.T) {
	// Create temporary directory for tests
	tmpDir := t.TempDir()
	storage := NewBaselineStorage(tmpDir)

	// Create a test baseline
	baseline := &Baseline{
		ID:            "test-baseline",
		Timestamp:     time.Now(),
		Region:        "us-east-1",
		ResourceCount: 5,
		ConfigHash:    "abc123",
		Fingerprints:  make(map[string]ResourceFingerprint),
	}

	// Add some test fingerprints
	baseline.Fingerprints["fingerprint-1"] = ResourceFingerprint{
		ResourceID:   "res-1",
		ResourceType: "instance",
		Properties:   map[string]interface{}{"instance_type": "t3.micro"},
	}

	// Save baseline
	err := storage.SaveBaseline(baseline)
	require.NoError(t, err)

	// Load baseline
	loaded, err := storage.LoadBaseline("test-baseline")
	require.NoError(t, err)

	// Verify fields
	assert.Equal(t, "test-baseline", loaded.ID)
	assert.Equal(t, "us-east-1", loaded.Region)
	assert.Equal(t, 5, loaded.ResourceCount)
	assert.NotZero(t, loaded.Timestamp)
	assert.Equal(t, "abc123", loaded.ConfigHash)
	assert.Len(t, loaded.Fingerprints, 1)
	assert.Equal(t, "res-1", loaded.Fingerprints["fingerprint-1"].ResourceID)
}

func TestBaselineStorage_ListBaselines(t *testing.T) {
	tmpDir := t.TempDir()
	storage := NewBaselineStorage(tmpDir)

	// Create multiple baselines
	now := time.Now()
	b1 := &Baseline{
		ID:           "baseline-1",
		Timestamp:    now.Add(-1 * time.Hour),
		Fingerprints: make(map[string]ResourceFingerprint),
	}
	b2 := &Baseline{
		ID:           "baseline-2",
		Timestamp:    now,
		Fingerprints: make(map[string]ResourceFingerprint),
	}

	b1.Fingerprints["fp-1"] = ResourceFingerprint{ResourceID: "res-1"}
	b2.Fingerprints["fp-2"] = ResourceFingerprint{ResourceID: "res-2"}

	storage.SaveBaseline(b1)
	storage.SaveBaseline(b2)

	// List baselines
	baselines, err := storage.ListBaselines()
	require.NoError(t, err)

	// Verify sorted order (newest first)
	assert.Len(t, baselines, 2)
	assert.Equal(t, "baseline-2", baselines[0].ID)
	assert.Equal(t, "baseline-1", baselines[1].ID)
}

func TestBaselineStorage_Deletion(t *testing.T) {
	tmpDir := t.TempDir()
	storage := NewBaselineStorage(tmpDir)

	// Save baseline
	baseline := &Baseline{
		ID:           "test-baseline",
		Timestamp:    time.Now(),
		Fingerprints: make(map[string]ResourceFingerprint),
	}
	baseline.Fingerprints["fp-1"] = ResourceFingerprint{ResourceID: "res-1"}
	saveErr := storage.SaveBaseline(baseline)
	require.NoError(t, saveErr)

	// Delete baseline
	err := storage.DeleteBaseline("test-baseline")
	require.NoError(t, err)

	// Verify deletion
	_, err = storage.LoadBaseline("test-baseline")
	assert.Error(t, err)
}

func TestCalculateConfigHash(t *testing.T) {
	hash := CalculateConfigHash("us-east-1", "rules.yaml", "critical", "false")
	assert.NotEmpty(t, hash)
	assert.Len(t, hash, 8) // Short hash

	// Same config should produce same hash
	hash2 := CalculateConfigHash("us-east-1", "rules.yaml", "critical", "false")
	assert.Equal(t, hash, hash2)
}

func TestGenerateFingerprint(t *testing.T) {
	node := &graph.Node{
		CRN: crn.CRN{
			Provider: "aws",
			Service:  "ec2",
			Type:     "instance",
			ID:       "test-instance-id",
		},
		Properties: map[string]interface{}{
			"instance_type": "t3.micro",
			"ami_id":        "ami-12345",
			"subnet_id":     "subnet-12345",
		},
	}

	fp := GenerateFingerprint(node, "us-east-1", "account-123")
	assert.NotEmpty(t, fp.ResourceID)
	assert.Equal(t, "instance", fp.ResourceType) // Type comes from CRN
	assert.Equal(t, "aws", fp.Provider)
	assert.Equal(t, "us-east-1", fp.Region)
	assert.Equal(t, "account-123", fp.Account)
	assert.NotEmpty(t, fp.Properties)
	assert.Contains(t, fp.Properties, "instance_type")
	assert.Contains(t, fp.Properties, "ami_id")
	assert.Contains(t, fp.Properties, "subnet_id")
}

func TestCompareResources_Identical(t *testing.T) {
	props := map[string]interface{}{
		"instance_type": "t3.micro",
		"ami_id":        "ami-12345",
	}
	fp1 := ResourceFingerprint{
		ResourceType: "instance",
		Properties:   props,
	}
	fp2 := ResourceFingerprint{
		ResourceType: "instance",
		Properties:   props,
	}

	result := CompareResources(&fp1, &fp2)
	assert.True(t, result.Match)
	assert.Equal(t, DriftType(""), result.Type)
	assert.Equal(t, SeverityLow, result.Severity)
}

func TestCompareResources_Modified(t *testing.T) {
	props1 := map[string]interface{}{
		"instance_type": "t3.micro",
		"ami_id":        "ami-12345",
	}
	props2 := map[string]interface{}{
		"instance_type": "t3.large",
		"ami_id":        "ami-12345",
		"os":            "linux",
	}

	fp1 := ResourceFingerprint{ResourceType: "instance", Properties: props1}
	fp2 := ResourceFingerprint{ResourceType: "instance", Properties: props2}

	result := CompareResources(&fp1, &fp2)
	assert.False(t, result.Match)
	assert.Equal(t, DriftModified, result.Type)
	assert.NotZero(t, len(result.Differences))
	assert.Contains(t, result.Differences, "instance_type")
	assert.NotZero(t, len(result.Message))
}

func TestCompareResources_NoSensitiveChanges(t *testing.T) {
	props1 := map[string]interface{}{
		"billing_email": "user@example.com",
		"instance_type": "t3.micro",
	}
	// Only type changes - should be low severity
	props2 := map[string]interface{}{
		"instance_type": "t3.large",
		"billing_email": "user@example.com",
	}

	fp1 := ResourceFingerprint{
		ResourceID:   "res-1",
		ResourceType: "instance",
		Properties:   props1,
	}
	fp2 := ResourceFingerprint{
		ResourceID:   "res-2",
		ResourceType: "instance",
		Properties:   props2,
	}

	result := CompareResources(&fp1, &fp2)
	assert.Equal(t, SeverityLow, result.Severity)
	assert.Len(t, result.Differences, 1)
}

func TestCompareResources_SensitiveChanges(t *testing.T) {
	props1 := map[string]interface{}{
		"security_group_id": "sg-123",
	}
	props2 := map[string]interface{}{
		"security_group_id": "sg-456",
	}

	fp1 := ResourceFingerprint{ResourceType: "instance", Properties: props1}
	fp2 := ResourceFingerprint{ResourceType: "instance", Properties: props2}

	result := CompareResources(&fp1, &fp2)
	assert.Equal(t, SeverityMedium, result.Severity)
	assert.NotZero(t, len(result.Differences))
}

func TestCreateDriftItem(t *testing.T) {
	comp := &ResourceComparisonResult{
		Match:    false,
		Type:     DriftModified,
		Severity: SeverityMedium,
		Message:  "Properties changed",
		Differences: map[string]interface{}{
			"instance_type": "t3.large",
		},
	}
	fp := ResourceFingerprint{
		ResourceType: "instance",
		ResourceID:   "res-123",
	}

	item := createDriftItem(comp, &fp, nil, DriftModified)
	assert.Equal(t, DriftModified, item.Type)
	assert.Equal(t, "res-123", item.CRN)
	assert.Equal(t, "instance", item.ResourceType)
	assert.Equal(t, SeverityMedium, item.Severity)
	assert.Equal(t, "Properties changed", item.Message)
	assert.NotEmpty(t, item.Changes)
}

func TestDetectDrift_NoBaseline(t *testing.T) {
	tmpDir := t.TempDir()
	storage := NewBaselineStorage(tmpDir)
	detector := NewDetector(storage, "us-east-1", "account-123", "abc")

	graphInput := graph.NewGraph()
	graphInput.AddNode(crn.New("aws", "us-east-1", "ec2", "instance", "account-123", "i-1234"), map[string]interface{}{
		"instance_type": "t3.micro",
	})
	graphInput.Sync()

	report, err := detector.DetectDrift(graphInput)
	require.NoError(t, err)
	assert.False(t, report.HadDrift)
	assert.Equal(t, 0, report.TotalDrifts)
	assert.Empty(t, report.Items)
}

func TestDetectDrift_DriftDetected(t *testing.T) {
	tmpDir := t.TempDir()
	storage := NewBaselineStorage(tmpDir)

	// Create initial baseline
	now := time.Now()
	baseline := &Baseline{
		ID:           "baseline-1",
		Timestamp:    now,
		Fingerprints: make(map[string]ResourceFingerprint),
	}
	baseline.Fingerprints["fingerprint-1"] = ResourceFingerprint{
		ResourceType: "instance",
		ResourceID:   "res-1",
		Properties:   map[string]interface{}{"instance_type": "t3.micro"},
	}
	storage.SaveBaseline(baseline)

	detector := NewDetector(storage, "us-east-1", "account-123", "abc")

	// Current state has modified resource
	graphInput := graph.NewGraph()
	graphInput.AddNode(crn.New("aws", "us-east-1", "ec2", "instance", "account-123", "i-1234"), map[string]interface{}{
		"instance_type": "t3.large",
	})
	graphInput.Sync()

	report, err := detector.DetectDrift(graphInput)
	require.NoError(t, err)
	assert.True(t, report.HadDrift)
	assert.Equal(t, 1, report.TotalDrifts)
	assert.NotEmpty(t, report.Items)
	assert.Equal(t, DriftModified, report.Items[0].Type)
}

func TestDetectDrift_AddedResource(t *testing.T) {
	tmpDir := t.TempDir()
	storage := NewBaselineStorage(tmpDir)

	// Create initial baseline with one resource
	baseline := &Baseline{
		ID:           "baseline-1",
		Timestamp:    time.Now(),
		Fingerprints: make(map[string]ResourceFingerprint),
	}
	baseline.Fingerprints["fingerprint-1"] = ResourceFingerprint{
		ResourceType: "instance",
		ResourceID:   "res-1",
		Properties:   map[string]interface{}{},
	}
	storage.SaveBaseline(baseline)

	detector := NewDetector(storage, "us-east-1", "account-123", "abc")

	// Current state has two resources (one added)
	graphInput := graph.NewGraph()
	graphInput.AddNode(crn.New("aws", "us-east-1", "ec2", "instance", "account-123", "i-1234"), map[string]interface{}{})
	graphInput.AddNode(crn.New("aws", "us-east-1", "ec2", "instance", "account-123", "i-5678"), map[string]interface{}{})
	graphInput.Sync()

	report, err := detector.DetectDrift(graphInput)
	require.NoError(t, err)
	assert.True(t, report.HadDrift)
	assert.Equal(t, 1, report.TotalDrifts)
	assert.Equal(t, DriftAdded, report.Items[0].Type)
}

func TestUpdateBaseline(t *testing.T) {
	tmpDir := t.TempDir()
	storage := NewBaselineStorage(tmpDir)
	detector := NewDetector(storage, "us-east-1", "account-123", "abc")

	graphInput := graph.NewGraph()
	graphInput.AddNode(crn.New("aws", "us-east-1", "ec2", "instance", "account-123", "i-1234"), map[string]interface{}{
		"instance_type": "t3.micro",
		"tags":          map[string]interface{}{"env": "prod"},
	})
	graphInput.Sync()

	baseline, err := detector.UpdateBaseline(graphInput)
	require.NoError(t, err)
	assert.NotEmpty(t, baseline.ID)
	assert.NotZero(t, baseline.Timestamp)
	assert.Equal(t, 1, baseline.ResourceCount)
	assert.Len(t, baseline.Fingerprints, 1)

	// Verify fingerprints
	var fp ResourceFingerprint
	for _, f := range baseline.Fingerprints {
		fp = f
		break
	}
	assert.Equal(t, "instance", fp.ResourceType)
	assert.Contains(t, fp.Properties, "instance_type")
}

func TestFormatTable_NoDrift(t *testing.T) {
	report := &DriftReport{
		HadDrift: false,
	}

	output := FormatTable(report)
	assert.NotEmpty(t, output)
	assert.Contains(t, output, "No infrastructure drift detected")
}

func TestFormatTable_DriftReport(t *testing.T) {
	report := &DriftReport{
		BaselineID:    "baseline-123",
		Timestamp:     time.Now(),
		HadDrift:      true,
		TotalDrifts:   2,
		CriticalCount: 0,
		HighCount:     1,
		Items: []DriftItem{
			{
				Type:         DriftAdded,
				CRN:          "res-1",
				ResourceType: "instance",
				Severity:     SeverityLow,
				Message:      "New resource added",
			},
			{
				Type:         DriftModified,
				CRN:          "res-2",
				ResourceType: "s3-bucket",
				Severity:     SeverityMedium,
				Message:      "Configuration modified",
				Changes: map[string]interface{}{
					"versioning": "enabled",
				},
			},
		},
	}

	output := FormatTable(report)
	assert.NotEmpty(t, output)
	assert.Contains(t, output, "DRIFT SCAN")
	assert.Contains(t, output, "Baseline: baseline-123")
	assert.Contains(t, output, "Drift Detected: true")
	assert.Contains(t, output, "Total Changes: 2")
	assert.Contains(t, output, "[NEW     ]")  // For ADDED drift
	assert.Contains(t, output, "[MODIFIED ]") // For MODIFIED drift
}

func TestFormatJSON(t *testing.T) {
	report := &DriftReport{
		BaselineID:  "baseline-123",
		HadDrift:    true,
		TotalDrifts: 1,
		Items: []DriftItem{
			{
				Type:     DriftModified,
				CRN:      "res-123",
				Message:  "Configuration changed",
				Severity: SeverityMedium,
			},
		},
	}

	output, err := FormatJSON(report)
	require.NoError(t, err)
	assert.NotEmpty(t, output)
	assert.Contains(t, output, `"had_drift":true`)
}

func TestRetention(t *testing.T) {
	tmpDir := t.TempDir()
	storage := NewBaselineStorage(tmpDir)

	// Save more than MaxRetainedBaselines baselines
	for i := 0; i < 35; i++ {
		baseline := &Baseline{
			ID:           fmt.Sprintf("baseline-%d", i),
			Timestamp:    time.Now().Add(time.Duration(35-i) * time.Minute),
			Fingerprints: make(map[string]ResourceFingerprint),
		}
		storage.SaveBaseline(baseline)
	}

	// Cleanup should prune to MaxRetainedBaselines
	err := storage.cleanupOldBaselines()
	require.NoError(t, err)

	baselines, err := storage.ListBaselines()
	require.NoError(t, err)

	// Should only have 30 baselines (latest 30)
	assert.Len(t, baselines, MaxRetainedBaselines)
}

func TestJsonFileCreation(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.json")

	// Write the json contents by encoding directly to a file
	data := []byte(`{"test":"data"}`)
	err := os.WriteFile(testFile, data, 0644)
	assert.NoError(t, err)

	// Verify file exists and matches
	contents, err := os.ReadFile(testFile)
	assert.NoError(t, err)
	assert.Equal(t, `{"test":"data"}`, string(contents))
}
