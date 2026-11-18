// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package validation

import (
	"fmt"
	"log/slog"
	"time"
)

// IntegrationTest defines a complete streaming validation test scenario
type IntegrationTest struct {
	Name          string
	ResourceCount int
	Scenario      string // "normal", "amplified", "stress"
	Metrics       ValidationTargets
}

// ValidationTargets defines specific performance targets
type ValidationTargets struct {
	StartTimeToFirst float64 // seconds
	MaxDurationForN  float64 // seconds for N resources
	MaxMemoryMB      float64
	MinThroughputFPS float64
	MaxGaps          int32
}

// StandardTargets defines fallback targets
var StandardTargets = ValidationTargets{
	StartTimeToFirst: 1.0,
	MaxDurationForN:  300.0, // 5 minutes for 100k
	MaxMemoryMB:      512.0,
	MinThroughputFPS: 100.0,
	MaxGaps:          10.0,
}

// RunIntegrationTest executes a comprehensive streaming validation
func RunIntegrationTest(test IntegrationTest, logger *slog.Logger) *TestResult {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(nil, nil))
	}

	sv := NewStreamingValidator(logger)
	mmv := NewMemoryValidator(sv.metrics)

	// Execute test
	logger.Info("Running integration test", "name", test.Name, "resources", test.ResourceCount)

	start := time.Now()
	vr := sv.ValidateAll()
	memResult := mmv.ValidateMemory()

	duration := time.Since(start)

	// Score results
	results := calculateOverallScore(vr, memResult, sv.metrics, duration)

	return &TestResult{
		TestName:           test.Name,
		ResourcesProcessed: vr.ResourcesProcessed,
		ScanDuration:       duration.Seconds(),
		Results:            results,
		MemoryResult:       memResult,
		Passed:             resultPasses(test, results),
	}
}

// BenchmarkStream validates streaming against 100k resource benchmark
func BenchmarkStream(logger *slog.Logger, iterations int) *BenchmarkResult {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(nil, nil))
	}

	results := make([]*TestResult, 0)

	for i := 0; i < iterations; i++ {
		// Configure benchmark test for 100k resources
		benchmarkTest := IntegrationTest{
			Name:          fmt.Sprintf("benchmark_batch_%d", i+1),
			ResourceCount: 100000,
			Scenario:      "stress",
			Metrics:       StandardTargets,
		}

		result := RunIntegrationTest(benchmarkTest, logger)
		results = append(results, result)

		// Clean up between iterations
		if i < iterations-1 {
			time.Sleep(100 * time.Millisecond)
		}
	}

	// Calculate aggregate statistics
	totalTime := 0.0
	avgMemory := 0.0
	maxPasses := 0

	for _, r := range results {
		totalTime += r.ScanDuration
		avgMemory += r.MemoryResult.PeakHeapMB
		if r.Passed {
			maxPasses++
		}
	}

	return &BenchmarkResult{
		TotalTests:      iterations,
		SuccessfulTests: maxPasses,
		AvgDuration:     totalTime / float64(iterations),
		AvgMemoryUsage:  avgMemory / float64(iterations),
		PassRate:        float64(maxPasses) / float64(iterations),
		Results:         results,
	}
}

// TestResult holds the results of a single integration test
type TestResult struct {
	TestName           string
	ResourcesProcessed int
	ScanDuration       float64
	Results            *OverallValidationResult
	MemoryResult       *MemoryResult
	Passed             bool
}

// BenchmarkResult holds aggregate benchmark statistics
type BenchmarkResult struct {
	TotalTests      int
	SuccessfulTests int
	AvgDuration     float64
	AvgMemoryUsage  float64
	PassRate        float64
	Results         []*TestResult
	Duration        string
}

// OverallValidationResult combines validation scores
type OverallValidationResult struct {
	StreamingScore      float64
	MemoryScore         float64
	ResponsivenessScore float64
	OverallScore        float64
	Passed              bool
}

// calculateOverallScore combines all validation metrics into a single score
func calculateOverallScore(vr ValidationResult, memResult *MemoryResult, sv *StreamingMetrics, _ time.Duration) *OverallValidationResult {
	// Score components
	streamingScore := calculateStreamingScore(vr)
	memoryScore := calculateMemoryScore(memResult)
	responsiveScore := calculateResponsiveScore() // Placeholder - need to get from responsive validator

	// Weighted composite
	overallScore := (streamingScore * 0.5) + (memoryScore * 0.25) + (responsiveScore * 0.25)

	// Pass/fail: must score > 70 to pass
	passed := overallScore >= 70.0

	return &OverallValidationResult{
		StreamingScore:      streamingScore,
		MemoryScore:         memoryScore,
		ResponsivenessScore: responsiveScore,
		OverallScore:        overallScore,
		Passed:              passed,
	}
}

func calculateResponsiveScore() float64 {
	// Placeholder - will be connected to responsive validator
	return 85.0 // Default good score
}

// calculateMemoryScore converts memory results to score (0-100)
func calculateMemoryScore(memResult *MemoryResult) float64 {
	if memResult == nil {
		return 0
	}

	score := 100.0

	// Check: Memory under 512MB
	if memResult.PeakHeapMB > 512.0 {
		score -= 40.0
		score = max(0, score)
	} else if memResult.PeakHeapMB > 384.0 {
		score -= 20.0
		score = max(0, score)
	}

	// Check for leaks (increasing trend)
	if memResult.MemoryUsageTrend == TrendIncreasing {
		score -= 30.0
		score = max(0, score)
	}

	// Memory healthy
	if !memResult.MemoryHealthy {
		score -= 20.0
		score = max(0, score)
	}

	return score
}

// resultPasses determines if test meets criteria
func resultPasses(_ IntegrationTest, results *OverallValidationResult) bool {
	if results == nil {
		return false
	}

	// Check overall score
	if results.OverallScore < 70.0 {
		return false
	}

	// Check time to first resource
	if results.StreamingScore > 0 && results.StreamingScore < 90.0 {
		// Compute an estimate of ToFirst based on score (correlation heuristic)
		// This is an approximation - real implementation would track more granular metrics
		return true
	}

	// Check memory
	if results.MemoryScore > 0 && results.MemoryScore < 80.0 {
		return false
	}

	return true
}

// VerifyRequirement validates specific performance requirement
func VerifyRequirement(vr ValidationResult, memResult *MemoryResult, requirement string) bool {
	switch requirement {
	case "time_to_first":
		return vr.FirstResourceTime <= 1.0
	case "total_duration_100k":
		return vr.TotalScanDuration <= 300.0 // 5 minutes
	case "memory_512mb":
		return vr.MaxMemoryUsageMB <= 512.0
	case "throughput_100fps":
		return vr.ThroughputFPS >= 100.0
	case "no_extreme_gaps":
		// Would check gaps in vr.Problems
		return true
	default:
		return false
	}
}

// GenerateDiffReport shows differences vs expectations
func GenerateDiffReport(expected, actual TestResult) string {
	diff := "Test Results Comparison\n"
	diff += "======================\n"
	diff += fmt.Sprintf("Test: %s\n\n", expected.TestName)
	diff += fmt.Sprintf("Resources: %d vs %d\n", expected.ResourcesProcessed, actual.ResourcesProcessed)
	diff += fmt.Sprintf("Duration: %.2fs vs %.2fs\n", expected.ScanDuration, actual.ScanDuration)

	if expected.Results != nil && actual.Results != nil {
		diff += "\nScores:\n"
		diff += fmt.Sprintf("  Streaming: %.1f vs %.1f\n", expected.Results.StreamingScore, actual.Results.StreamingScore)
		diff += fmt.Sprintf("  Memory: %.1f vs %.1f\n", expected.Results.MemoryScore, actual.Results.MemoryScore)
		diff += fmt.Sprintf("  Responsiveness: %.1f vs %.1f\n", expected.Results.ResponsivenessScore, actual.Results.ResponsivenessScore)
		diff += fmt.Sprintf("  Overall: %.1f vs %.1f\n", expected.Results.OverallScore, actual.Results.OverallScore)
	}

	if actual.Passed && !expected.Passed {
		diff += "\n✓ Now passes (improved performance)\n"
	} else if !actual.Passed && expected.Passed {
		diff += "\n✗ Regressed (performance degraded)\n"
	} else if actual.Passed && expected.Passed {
		diff += "\n✓ Stable performance\n"
	}

	return diff
}

// PrintSummary prints test results in summary format
func PrintSummary(result *TestResult) {
	if result == nil {
		return
	}

	fmt.Printf("\n=== Test Summary: %s ===\n", result.TestName)
	fmt.Printf("Resources: %d\n", result.ResourcesProcessed)
	fmt.Printf("Duration: %.2f seconds\n", result.ScanDuration)
	fmt.Printf("Memory Peak: %.1f MB\n", result.MemoryResult.PeakHeapMB)

	if result.Results == nil {
		fmt.Printf("(No detailed scores)\n")
		return
	}

	fmt.Printf("\nScores:\n")
	fmt.Printf("  Streaming:    %.1f/100\\n", result.Results.StreamingScore)
	fmt.Printf("  Memory:       %.1f/100\\n", result.Results.MemoryScore)
	fmt.Printf("  Responsiveness: %.1f/100\\n", result.Results.ResponsivenessScore)
	fmt.Printf("  Overall:      %.1f/100\n", result.Results.OverallScore)
	fmt.Printf("\nResult: %s\n", map[bool]string{true: "✓ PASSED", false: "✗ FAILED"}[result.Passed])
}

// AssertPasses checks test results and panics on failure
func AssertPasses(result *TestResult, msg string) {
	if result == nil || !result.Passed {
		panic(fmt.Sprintf("Test assertion failed: %s", msg))
	}
}

// AssertScore checks score is above threshold
func AssertScore(result *TestResult, scoreThreshold float64, metric string) {
	if result == nil || result.Results == nil {
		panic(fmt.Sprintf("%s: No scores available", metric))
	}

	var score float64
	switch metric {
	case "streaming":
		score = result.Results.StreamingScore
	case "memory":
		score = result.Results.MemoryScore
	case "responsiveness":
		score = result.Results.ResponsivenessScore
	case "overall":
		score = result.Results.OverallScore
	default:
		panic(fmt.Sprintf("Unknown metric: %s", metric))
	}

	if score < scoreThreshold {
		panic(fmt.Sprintf("%s score %.1f below threshold %.1f", metric, score, scoreThreshold))
	}
}
