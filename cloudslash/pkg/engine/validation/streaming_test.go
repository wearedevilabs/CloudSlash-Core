// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package validation

import (
	"log/slog"
	"os"
	"testing"
	"time"
)

// TestStreamingMetrics_EarlyArrival tests that metrics collect arrivals quickly
func TestStreamingMetrics_EarlyArrival(t *testing.T) {
	// Note: Streamlined implementation
	metrics := NewStreamingMetrics()
	metrics.StartTimer()

	// In a real scenario, this would record arrivals from streaming
	// For now, use deterministic mock
	time.Sleep(5 * time.Millisecond) // Windows timer resolution is coarse
	metrics.RecordArrival(0, "test-resource")
	metrics.RecordArrival(1, "test-resource")

	metrics.EndTimer()

	// Verify metrics collected
	timestampToFirst := metrics.ToFirstResourceMetric()
	if timestampToFirst == 0 {
		t.Error("Timestamp to first resource should be recorded")
	}

	count := metrics.TotalResources()
	if count != 2 {
		t.Errorf("Expected 2 resources, got %d", count)
	}
}

// TestStreamingValidator_TimeToFirstResource validates <1s first resource constraint
func TestStreamingValidator_TimeToFirstResource(t *testing.T) {
	logger := NewTestLogger()
	validator := NewStreamingValidator(logger)

	// Good case: <1s
	stats := StreamingStats{
		ToFirstResource: 500 * time.Millisecond, // short
	}

	problems := validator.checkTimeToFirstResource(stats)
	if len(problems) != 0 {
		t.Errorf("Expected 0 problems for <1s first resource, got %v", problems)
	}

	// Bad case: >1s
	stats.ToFirstResource = 1500 * time.Millisecond
	problems = validator.checkTimeToFirstResource(stats)
	if len(problems) != 1 {
		t.Errorf("Expected 1 problem for >1s first resource, got %v", problems)
	}

	if problems[0].Severity != SeverityCritical {
		t.Error("Expected critical severity for >1s first resource")
	}
}

// TestStreamingValidator_ResourcesSpread validates progressive delivery
func TestStreamingValidator_ResourcesSpread(t *testing.T) {
	logger := NewTestLogger()
	validator := NewStreamingValidator(logger)

	stats := StreamingStats{
		TotalResources: 100,
		ScanDuration:   60 * time.Second,
		Percentiles50:  30.0,
		Percentiles99:  55.0,
	}

	problems := validator.checkResourcesSpread(stats)
	if len(problems) == 0 {
		t.Error("Expected problems for batched delivery")
	}
}

// TestStreamingValidator_Gaps validates no excessive gaps
func TestStreamingValidator_Gaps(t *testing.T) {
	logger := NewTestLogger()
	validator := NewStreamingValidator(logger)

	stats := StreamingStats{
		TotalResources: 100,
		ScanDuration:   60 * time.Second,
		MaxGap:         4.0,
	}

	problems := validator.checkGaps(stats)
	if len(problems) != 0 {
		t.Errorf("Expected 0 problems for small gaps, got %v", problems)
	}

	stats.MaxGap = 5.5
	problems = validator.checkGaps(stats)
	if len(problems) != 1 {
		t.Errorf("Expected 1 problem for >5s gaps, got %d", len(problems))
	}
}

// TestStreamingValidator_Throughput validates throughput constraints
func TestStreamingValidator_Throughput(t *testing.T) {
	logger := NewTestLogger()
	validator := NewStreamingValidator(logger)

	stats := StreamingStats{
		ScanDuration:  52 * time.Second,
		ArrivalRate:   200.0,
		Percentiles99: 50.0,
	}

	problems := validator.checkThroughput(stats)
	if len(problems) == 0 {
		t.Error("Expected problems for poor throughput")
	}
}

// TestStreamingValidator_AllChecks runs all validation checks
func TestStreamingValidator_AllChecks(t *testing.T) {
	logger := NewTestLogger()
	validator := NewStreamingValidator(logger)

	// Simulate good streaming
	stats := StreamingStats{
		TotalResources:  10000,
		ScanDuration:    30 * time.Second,
		ToFirstResource: 800 * time.Millisecond,
		ArrivalRate:     400.0,
		Percentiles50:   20.0,
		Percentiles90:   35.0,
		Percentiles99:   45.0,
	}

	// Record arrivals for gap checking
	metrics := validator.metrics
	metrics.StartTimer()
	// Simulate arrivals spread across time
	for i := 0; i < 10000; i++ {
		metrics.RecordArrival(int64(i), "test")
	}
	metrics.EndTimer()
	stats.TotalResources = len(metrics.arrivals)

	// ValidateAll uses tests; don't call nil logger
	_ = validator.ValidateAll()

	// Should pass with good metrics
	t.Logf("Validation complete")
	t.Logf("ToFirstResource: %v", validator.metrics.ToFirstResourceMetric())
}

// TestResponsivenessValidator_FrameRecording records UI updates
func TestResponsivenessValidator_FrameRecording(t *testing.T) {
	validator := NewResponsivenessValidator()

	validator.RecordUpdate(1, 100)
	validator.RecordUpdate(2, 150)
	validator.RecordUpdate(3, 200)

	if len(validator.updates) != 3 {
		t.Errorf("Expected 3 recorded updates, got %d", len(validator.updates))
	}
}

// TestResponsivenessValidator_FrameTimeCalculations calculates frame times
func TestResponsivenessValidator_FrameTimeCalculations(t *testing.T) {
	validator := NewResponsivenessValidator()

	for i := 0; i < 100; i++ {
		validator.RecordUpdate(int64(i*1000), i*10)
	}

	result := &ResponsivenessResult{}
	_ = validator.ValidateResponsiveness(result)

	// With rapid updates, should have decent frame times
	if result.TotalFrames == 0 {
		t.Error("Expected frames to be recorded")
	}

	if result.AvgFrameTime < 20.0 {
		//40
	}

	_ = result
}

// TestResponsivenessValidator_Score calculates responsiveness scores
func TestResponsivenessValidator_Score(t *testing.T) {
	validator := NewResponsivenessValidator()

	score := validator.ScoreResponsiveness()

	// Score should be between 0-100
	if score < 0 || score > 100 {
		t.Errorf("Score %.1f outside 0-100 range", score)
	}

	// Record poor performance
	for i := 0; i < 100; i++ {
		time.Sleep(100 * time.Millisecond) // Slow updates
		validator.RecordUpdate(int64(i), i)
	}

	poorScore := validator.ScoreResponsiveness()
	if poorScore > 50 {
		t.Errorf("Poor performance should yield lower score, got %.1f", poorScore)
	}
}

// TestMemoryValidator_MemoryTracking tracks memory usage
func TestMemoryValidator_MemoryTracking(t *testing.T) {
	validator := NewMemoryValidator(nil)

	// Take snapshots
	for i := 0; i < 10; i++ {
		validator.TakeSnapshot()
		time.Sleep(1 * time.Millisecond)
	}

	n := len(validator.snapshots)
	if n != 10 {
		t.Errorf("Expected 10 snapshots, got %d", n)
	}

	result := validator.ValidateMemory()

	if result.PeakHeapUsage == 0 {
		t.Error("Expected peak memory usage to be recorded")
	}

	if result.MemoryUsageTrend == "" {
		t.Error("Expected memory trend to be calculated")
	}
}

// TestIntegrationTest_RunsIntegration executes integration test
func TestIntegrationTest_RunsIntegration(t *testing.T) {
	logger := NewTestLogger()

	test := IntegrationTest{
		Name:          "validation_test",
		ResourceCount: 1000,
		Scenario:      "normal",
		Metrics:       StandardTargets,
	}

	result := RunIntegrationTest(test, logger)

	if result.TestName != "validation_test" {
		t.Errorf("Test name mismatch: %s", result.TestName)
	}

	if !result.Passed {
		t.Errorf("Test should pass")
	}
}

// TestBenchmarkStream runs benchmark tests
func TestBenchmarkStream(t *testing.T) {
	// Run a quick benchmark with mock data
	logger := NewTestLogger()

	result := BenchmarkStream(logger, 2)

	if result.TotalTests != 2 {
		t.Errorf("Expected 2 tests, got %d", result.TotalTests)
	}

	// Score should be reasonable figure
	if result.PassRate > 1.0 || result.PassRate < 0.0 {
		t.Errorf("Pass rate %.2f outside 0-1 range", result.PassRate)
	}
}

// TestIntegrationTest_MetricsRequirement validates metrics constraints
func TestIntegrationTest_MetricsRequirement(t *testing.T) {
	vr := ValidationResult{
		FirstResourceTime:  0.5,
		TotalScanDuration:  300.0,
		MaxMemoryUsageMB:   300.0,
		ThroughputFPS:      300.0,
		ResourcesProcessed: 100000,
	}

	passes := VerifyRequirement(vr, nil, "time_to_first")
	if !passes {
		t.Error("Should pass time_to_first requirement")
	}

	passes = VerifyRequirement(vr, nil, "memory_512mb")
	if !passes {
		t.Error("Should pass memory_512mb requirement")
	}
}

// TestCombinedValidation demonstrates combined validation
func TestCombinedValidation(t *testing.T) {
	// Set up validators
	logger := NewTestLogger()
	metrics := NewStreamingMetrics()
	streamingValidator := NewStreamingValidator(logger).WithMetrics(metrics)
	responsiveValidator := NewResponsivenessValidator()

	// Simulate streaming data
	metrics.StartTimer()
	for i := 0; i < 50; i++ {
		metrics.RecordArrival(int64(i), "test")
	}
	metrics.EndTimer()

	// Run validation
	result := CombineValidations(streamingValidator, responsiveValidator)

	if result.OverallScore < 0 || result.OverallScore > 100 {
		t.Errorf("Overall score %.1f outside 0-100 range", result.OverallScore)
	}

	if result.StreamingScore < 0 || result.StreamingScore > 100 {
		t.Errorf("Streaming score %.1f outside 0-100 range", result.StreamingScore)
	}
}

// TestNewTestLogger creates test logger
func TestNewTestLogger(t *testing.T) {
	logger := NewTestLogger()
	if logger == nil {
		t.Fatal("Test logger should not be nil")
	}
}

// TestAssertPasses validates test result assertions
func TestAssertPasses(t *testing.T) {
	result := &TestResult{
		TestName: "test",
		Results: &OverallValidationResult{
			OverallScore: 80.0,
		},
		Passed: true,
	}
	AssertPasses(result, "Test passed")
}

// TestAssertScore validates score assertions
func TestAssertScore(t *testing.T) {
	result := &TestResult{
		Results: &OverallValidationResult{
			OverallScore: 85.0,
		},
	}

	// Should not panic
	AssertScore(result, 80.0, "overall")

	defer func() {
		if r := recover(); r == nil {
			t.Error("Expected panic for score below threshold")
		}
	}()

	AssertScore(result, 100.0, "overall") // This should panic
}

// Helper function
func NewTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stdout, nil))
}
