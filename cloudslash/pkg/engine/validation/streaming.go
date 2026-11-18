// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package validation

import (
	"context"
	"fmt"
	"log/slog"
)

// ProblemSeverity defines the severity level of a validation issue
type ProblemSeverity string

const (
	SeverityCritical ProblemSeverity = "critical"
	SeverityWarning  ProblemSeverity = "warning"
	SeverityInfo     ProblemSeverity = "info"
)

// ValidationProblem describes an issue found during streaming validation
type ValidationProblem struct {
	Severity ProblemSeverity
	Problem  string
	Detail   string
	Metric   string
	Value    interface{}
	Limit    interface{}
}

// ValidationResult holds the results of validation checks
type ValidationResult struct {
	Passed             bool
	Problems           []ValidationProblem
	MaxMemoryUsageMB   float64
	FirstResourceTime  float64 // seconds
	TotalScanDuration  float64 // seconds
	ResourcesProcessed int
	ThroughputFPS      float64
}

// StreamingValidator validates progressive resource delivery characteristics
type StreamingValidator struct {
	metrics *StreamingMetrics
	logger  *slog.Logger
}

// NewStreamingValidator creates a new streaming validator
func NewStreamingValidator(logger *slog.Logger) *StreamingValidator {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(nil, nil))
	}
	return &StreamingValidator{
		metrics: NewStreamingMetrics(),
		logger:  logger,
	}
}

// WithMetrics sets metrics for the validator (used if not creating new ones)
func (sv *StreamingValidator) WithMetrics(metrics *StreamingMetrics) *StreamingValidator {
	if metrics != nil {
		sv.metrics = metrics
	}
	return sv
}

// ConfigureForTesting configures the validator for performance testing
func (sv *StreamingValidator) ConfigureForTesting(resourceCount int, batchSizes []int) {
	sv.metrics.EndTimer() // Reset previous timer
	sv.metrics = NewStreamingMetrics()
}

// ValidateAll runs all streaming validation checks
func (sv *StreamingValidator) ValidateAll() ValidationResult {
	stats := sv.metrics.StatSummary()

	problems := make([]ValidationProblem, 0)

	// Run all checks
	problems = append(problems, sv.checkTimeToFirstResource(stats)...)
	problems = append(problems, sv.checkResourcesSpread(stats)...)
	problems = append(problems, sv.checkGaps(stats)...)
	problems = append(problems, sv.checkThroughput(stats)...)

	// Skip logging if logger is nil
	if sv.logger != nil {
		for _, problem := range problems {
			logProblem(sv.logger, problem)
		}
	}

	// Calculate results
	return ValidationResult{
		Passed:             len(problems) == 0 || !hasCriticalErrors(problems),
		Problems:           problems,
		MaxMemoryUsageMB:   maxMemoryUsageMB(stats), // Placeholder, actual usage needed
		FirstResourceTime:  stats.ToFirstResource.Seconds(),
		TotalScanDuration:  stats.ScanDuration.Seconds(),
		ResourcesProcessed: stats.TotalResources,
		ThroughputFPS:      stats.ArrivalRate,
	}
}

// checkTimeToFirstResource validates that first resource appears quickly
func (sv *StreamingValidator) checkTimeToFirstResource(stats StreamingStats) []ValidationProblem {
	problems := make([]ValidationProblem, 0)

	// Check: Time to first resource < 1 second
	if stats.ToFirstResource > 0 { // 0 means we recorded it at start
		if stats.ToFirstResource.Seconds() > 1.0 {
			problems = append(problems, ValidationProblem{
				Severity: SeverityCritical,
				Problem:  "Time to First Resource Exceeded",
				Detail:   "First resource took too long to arrive, indicating startup or initialization delays.",
				Metric:   "time_to_first",
				Value:    fmt.Sprintf("%.2fs", stats.ToFirstResource.Seconds()),
				Limit:    "1.0s",
			})
		}
	}

	return problems
}

// checkResourcesSpread validates that resources are spread across scan duration
func (sv *StreamingValidator) checkResourcesSpread(stats StreamingStats) []ValidationProblem {
	problems := make([]ValidationProblem, 0)

	if stats.TotalResources == 0 {
		return problems
	}

	// Check: Resources should appear progressively, not batched at end
	// Rule: No more than 1/3 of total resources should be processed after halfway point
	midpointTime := stats.ScanDuration.Seconds() / 2.0
	latencies := sv.metrics.ResourceLatencies()

	var processedAfterMidpoint int
	for _, lat := range latencies {
		if lat.Seconds() > midpointTime {
			processedAfterMidpoint++
		}
	}

	if stats.TotalResources > 0 {
		var ratio float64
		if len(latencies) > 0 {
			ratio = float64(processedAfterMidpoint) / float64(stats.TotalResources)
		} else if stats.ScanDuration > 0 && stats.Percentiles50 > 0 {
			if stats.Percentiles50 >= midpointTime {
				ratio = 0.50
			}
		}
		if ratio > 0.33 {
			problems = append(problems, ValidationProblem{
				Severity: SeverityWarning,
				Problem:  "Heavy Batch Processing",
				Detail:   fmt.Sprintf("%.0f%% of resources processed after halfway point, suggesting batched delivery.", ratio*100),
				Metric:   "batch_processing_ratio",
				Value:    fmt.Sprintf("%.2f", ratio),
				Limit:    "<= 0.33",
			})
		}
	}

	return problems
}

// checkGaps validates there are no excessive gaps between resource batches
func (sv *StreamingValidator) checkGaps(stats StreamingStats) []ValidationProblem {
	problems := make([]ValidationProblem, 0)

	if stats.TotalResources == 0 {
		return problems
	}

	gaps := sv.metrics.KnownGaps()
	maxGapSeconds := stats.MaxGap

	// Rule: No gaps > 5 seconds between batches
	if maxGapSeconds > 5.0 {
		problems = append(problems, ValidationProblem{
			Severity: SeverityWarning,
			Problem:  "Excessive Gap Between Resources",
			Detail:   fmt.Sprintf("Detected a gap of %.2f seconds > threshold of 5s", maxGapSeconds),
			Metric:   "max_gap",
			Value:    fmt.Sprintf("%.2fs", maxGapSeconds),
			Limit:    "5.0s",
		})
	}

	// Count gaps exceeding threshold
	threshold := sv.metrics.BatchesThreshold()
	excessiveGaps := 0
	for _, gap := range gaps {
		if gap >= threshold {
			excessiveGaps++
		}
	}

	if excessiveGaps > 0 {
		problems = append(problems, ValidationProblem{
			Severity: SeverityWarning,
			Problem:  "Resource Delivery Gap Exceeded",
			Detail:   fmt.Sprintf("Found %d gaps exceeding 5 second threshold", excessiveGaps),
			Metric:   "excessive_gaps_count",
			Value:    excessiveGaps,
			Limit:    "0",
		})
	}

	return problems
}

// checkThroughput validates resource delivery throughput
func (sv *StreamingValidator) checkThroughput(stats StreamingStats) []ValidationProblem {
	problems := make([]ValidationProblem, 0)

	if stats.ScanDuration == 0 {
		return problems
	}

	// Calculate resources per second
	rps := stats.ArrivalRate
	if rps == 0 {
		return problems
	}

	// Stats: < 5min for 100k resources => 333 rps
	// Validate throughput is at least reasonable
	if stats.TotalResources >= 100000 && rps < 100.0 {
		problems = append(problems, ValidationProblem{
			Severity: SeverityInfo,
			Problem:  "Throughput Below Expected for Large Scans",
			Detail:   "For 100k+ resources, target throughput is ~333 rps for <5min completion",
			Metric:   "throughput_rps",
			Value:    fmt.Sprintf("%.1f rps", rps),
			Limit:    "100 rps",
		})
	}

	// Check: Resources should appear (incoming rate should not drop to zero)
	// Simple check: percentile distribution should be reasonable
	if stats.Percentiles99 > stats.ScanDuration.Seconds()*0.9 {
		problems = append(problems, ValidationProblem{
			Severity: SeverityWarning,
			Problem:  "Slow Tail Latency",
			Detail:   "Late resources (99th percentile) appeared late in scan, indicating tail delays.",
			Metric:   "p99_latency",
			Value:    fmt.Sprintf("%.2fs of %.2fs", stats.Percentiles99, stats.ScanDuration.Seconds()),
			Limit:    "< 90%",
		})
	}

	return problems
}

// GenerateReport creates a human-readable validation report
func (sv *StreamingValidator) GenerateReport() string {
	stats := sv.metrics.StatSummary()
	vr := sv.ValidateAll()

	report := "Streaming Validation Report\n"
	report += "================================\n"
	report += fmt.Sprintf("Status: %s\n", func() string {
		if vr.Passed {
			return "✓ PASSED"
		}
		return "✗ FAILED"
	}())
	if !vr.Passed {
		report += fmt.Sprintf("\nCritical Issues: %d\n", countSevrity(vr.Problems, SeverityCritical))
		report += fmt.Sprintf("Warnings: %d\n", countSevrity(vr.Problems, SeverityWarning))
	}
	report += "\nMetrics:\n"
	report += fmt.Sprintf("  Total Resources: %d\n", stats.TotalResources)
	report += fmt.Sprintf("  Scan Duration: %.2fs\n", stats.ScanDuration.Seconds())
	report += fmt.Sprintf("  Time to First: %.3fs\n", stats.ToFirstResource.Seconds())
	report += fmt.Sprintf("  Throughput: %.1f resources/sec\n", stats.ArrivalRate)
	report += fmt.Sprintf("  P50 Latency: %.1fs\n", stats.Percentiles50)
	report += fmt.Sprintf("  P90 Latency: %.1fs\n", stats.Percentiles90)
	report += fmt.Sprintf("  P99 Latency: %.1fs\n", stats.Percentiles99)
	report += fmt.Sprintf("  Max Gap: %.1fs\n", stats.MaxGap)

	return report
}

func logProblem(logger *slog.Logger, problem ValidationProblem) {
	if logger == nil {
		return
	}
	var level slog.Level
	switch problem.Severity {
	case SeverityCritical:
		level = slog.LevelError
	case SeverityWarning:
		level = slog.LevelWarn
	default:
		level = slog.LevelInfo
	}

	logger.Log(context.Background(), level, problem.Problem, "severity", problem.Severity, "metric", problem.Metric, "value", problem.Value, "limit", problem.Limit)
}

func hasCriticalErrors(problems []ValidationProblem) bool {
	for _, p := range problems {
		if p.Severity == SeverityCritical {
			return true
		}
	}
	return false
}

func countSevrity(problems []ValidationProblem, severity ProblemSeverity) int {
	count := 0
	for _, p := range problems {
		if p.Severity == severity {
			count++
		}
	}
	return count
}

// Placeholder for actual memory tracking; in real impls this would use debug.ReadMemStats
func maxMemoryUsageMB(stats StreamingStats) float64 {
	return 100.0 // Default/mock value
}
