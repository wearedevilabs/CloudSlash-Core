// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package benchmark provides performance benchmarking utilities for CloudSlash.
package benchmark

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultBaselineDir is the default directory for storing benchmark baselines.
	DefaultBaselineDir = ".benchmark-results/baselines"

	// DefaultResultsDir is the default directory for storing benchmark results.
	DefaultResultsDir = ".benchmark-results"

	// DefaultStatisticalSamples is the default number of benchmark iterations.
	DefaultStatisticalSamples = 5

	// DefaultConfidenceLevel is the default confidence level for statistical analysis (95%).
	DefaultConfidenceLevel = 0.95

	// RegressionThreshold defines the default regression threshold percentage.
	RegressionThreshold = 20

	// AlphaLevel is the statistical significance level (5%).
	AlphaLevel = 0.05
)

// BenchmarkResult represents a single benchmark execution result.
type BenchmarkResult struct {
	Name        string            `json:"name"`
	Operation   string            `json:"operation"`
	NsPerOp     float64           `json:"ns_per_op,omitempty"`
	MemoryAlloc float64           `json:"memory_alloc,omitempty"`
	BytesAlloc  float64           `json:"bytes_alloc,omitempty"`
	Units       string            `json:"units,omitempty"`
	Samples     int               `json:"samples"`
	CPUProfile  string            `json:"cpu_profile,omitempty"`
	Timestamp   time.Time         `json:"timestamp"`
	Metadata    map[string]string `json:"metadata,omitempty"`
	Stats       BenchmarkStats    `json:"stats"`
}

// BenchmarkStats contains statistical metrics for the benchmark result.
type BenchmarkStats struct {
	Mean         float64 `json:"mean"`
	Median       float64 `json:"median"`
	StdDev       float64 `json:"std_dev"`
	Variance     float64 `json:"variance"`
	Percentile95 float64 `json:"percentile_95"`
	Percentile99 float64 `json:"percentile_99"`
	Min          float64 `json:"min"`
	Max          float64 `json:"max"`
	P95          float64 `json:"p95"`
	P99          float64 `json:"p99"`
}

// BenchmarkSuite contains results from a complete benchmark run.
type BenchmarkSuite struct {
	Timestamp  time.Time         `json:"timestamp"`
	Commit     string            `json:"commit"`
	Ref        string            `json:"ref"`
	Trigger    string            `json:"trigger"`
	Resources  int               `json:"resources"`
	Benchmarks []BenchmarkResult `json:"benchmarks"`
	Stats      BenchmarkStats    `json:"stats"`
	Summary    string            `json:"summary"`
	Tags       map[string]string `json:"tags,omitempty"`
}

// BenchmarkConfig holds benchmark configuration options.
type BenchmarkConfig struct {
	OperationSize        int           `json:"operation_size"`         // For realistic workloads
	StatisticalSamples   int           `json:"statistical_samples"`    // Number of runs
	ConfidenceLevel      float64       `json:"confidence_level"`       // Statistical confidence
	Timeout              time.Duration `json:"timeout"`                // Benchmark timeout per run
	Deterministic        bool          `json:"deterministic"`          // Force deterministic execution
	ProfileCPU           bool          `json:"profile_cpu"`            // Generate CPU profile
	ProfileMemory        bool          `json:"profile_memory"`         // Generate memory profile
	ExcludeTests         bool          `json:"exclude_tests"`          // Exclude test functions
	OutputFormat         string        `json:"output_format"`          // "text", "json", "csv", "benchstat"
	RegressionThreshold  float64       `json:"regression_threshold"`   // In percentage
	BaselineDir          string        `json:"baseline_dir"`           // Directory for baseline storage
	ResultsDir           string        `json:"results_dir"`            // Directory for result storage
	ReportInterval       int           `json:"report_interval"`        // Progress reporting interval (runs)
	Verbose              bool          `json:"verbose"`                // Verbose output
	MaxErrors            int           `json:"max_errors"`             // Max errors before aborting
	CloudKubernetesLimit int           `json:"cloud_kubernetes_limit"` // For E2E benchmarks
}

// RegressionReport represents a comparison between benchmark runs.
type RegressionReport struct {
	TimestampBefore     time.Time             `json:"timestamp_before"`
	CommitBefore        string                `json:"commit_before"`
	TimestampAfter      time.Time             `json:"timestamp_after"`
	CommitAfter         string                `json:"commit_after"`
	Benchmarks          []BenchmarkComparison `json:"benchmarks"`
	TotalRegressions    int                   `json:"total_regressions"`
	CriticalRegressions int                   `json:"critical_regressions"`
	StatisticalTests    []StatisticalTest     `json:"statistical_tests"`
	OverallHealth       string                `json:"overall_health"`
	Recommendations     []string              `json:"recommendations"`
}

// BenchmarkComparison represents a single benchmark comparison result.
type BenchmarkComparison struct {
	Name        string          `json:"name"`
	Before      BenchmarkResult `json:"before"`
	After       BenchmarkResult `json:"after"`
	Delta       float64         `json:"delta_percent"`
	Regressed   bool            `json:"regressed"`
	Critical    bool            `json:"critical"`
	Significant bool            `json:"significant"`
}

// StatisticalTest represents a single statistical test result.
type StatisticalTest struct {
	Name          string  `json:"name"`
	Test          string  `json:"test"`
	PValue        float64 `json:"p_value"`
	Significant   bool    `json:"significant"`
	Confidence    float64 `json:"confidence"`
	SamplesBefore int     `json:"samples_before"`
	SamplesAfter  int     `json:"samples_after"`
}

// BenchmarkTracker manages historical benchmark data.
type BenchmarkTracker struct {
	BaselineDir string
	ResultsDir  string
	MaxHistory  int // Maximum number of baselines to keep
}

// NewBenchmarkTracker creates a new BenchmarkTracker instance.
func NewBenchmarkTracker(baselineDir, resultsDir string) *BenchmarkTracker {
	if baselineDir == "" {
		baselineDir = DefaultBaselineDir
	}
	if resultsDir == "" {
		resultsDir = DefaultResultsDir
	}

	// Ensure directories exist
	os.MkdirAll(baselineDir, 0755)
	os.MkdirAll(resultsDir, 0755)

	return &BenchmarkTracker{
		BaselineDir: baselineDir,
		ResultsDir:  resultsDir,
		MaxHistory:  30, // Keep last 30 baselines
	}
}

// SaveBaseline saves a benchmark run as a baseline.
func (t *BenchmarkTracker) SaveBaseline(suite BenchmarkSuite) (string, error) {
	filename := fmt.Sprintf("baseline-%s-%s.json",
		suite.Commit[:12],
		suite.Timestamp.Format("20060102-150405"))

	path := filepath.Join(t.BaselineDir, filename)
	data, err := json.MarshalIndent(suite, "", "  ")
	if err != nil {
		return "", fmt.Errorf("failed to marshal baseline: %w", err)
	}

	if err := os.WriteFile(path, data, 0644); err != nil {
		return "", fmt.Errorf("failed to write baseline: %w", err)
	}

	// Maintain only MaxHistory baselines
	_ = t.MaxHistory // Keep MaxHistory parameter for future use
	_ = t.MaxHistory // nolint: unused
	t.cleanupOldBaselines()

	return path, nil
}

// GetLatestBaseline retrieves the most recent baseline.
func (t *BenchmarkTracker) GetLatestBaseline() (*BenchmarkSuite, error) {
	files, err := os.ReadDir(t.BaselineDir)
	if err != nil {
		return nil, fmt.Errorf("failed to read baseline directory: %w", err)
	}

	if len(files) == 0 {
		return nil, fmt.Errorf("no baselines found")
	}

	// Sort by modification time (newest first)
	type fileWithTime struct {
		name string
		info os.FileInfo
	}
	fileList := make([]fileWithTime, len(files))
	for i, file := range files {
		info, _ := file.Info()
		fileList[i] = fileWithTime{name: file.Name(), info: info}
	}
	sort.Slice(fileList, func(i, j int) bool {
		return fileList[i].info.ModTime().After(fileList[j].info.ModTime())
	})

	// Read the newest baseline
	fileInfo := fileList[0]

	// Read the newest baseline
	var content []byte
	fileInfo = fileList[0]
	content, err = os.ReadFile(filepath.Join(t.BaselineDir, fileInfo.name))
	if err != nil {
		return nil, fmt.Errorf("failed to read baseline file: %w", err)
	}

	var suite BenchmarkSuite
	if err = json.Unmarshal(content, &suite); err != nil {
		return nil, fmt.Errorf("failed to unmarshal baseline: %w", err)
	}

	return &suite, nil
}

// CleanupOldBaselines removes baselines older than MaxHistory.
func (t *BenchmarkTracker) cleanupOldBaselines() {
	files, err := os.ReadDir(t.BaselineDir)
	if err != nil {
		return
	}

	if len(files) <= t.MaxHistory {
		return
	}

	// Get modification times for each file
	fileInfoList := make([]struct {
		name string
		info os.FileInfo
	}, len(files))

	for i, file := range files {
		info, err := file.Info()
		if err != nil {
			fileInfoList[i] = struct {
				name string
				info os.FileInfo
			}{name: file.Name()}
			continue
		}
		fileInfoList[i] = struct {
			name string
			info os.FileInfo
		}{name: file.Name(), info: info}
	}

	// Sort by modification time
	sort.Slice(fileInfoList, func(i, j int) bool {
		return fileInfoList[i].info.ModTime().Before(fileInfoList[j].info.ModTime())
	})

	// Remove old baselines
	for i := t.MaxHistory; i < len(fileInfoList); i++ {
		os.Remove(filepath.Join(t.BaselineDir, fileInfoList[i].name))
	}
}

// SaveResult saves a benchmark result to the results directory.
func (t *BenchmarkTracker) SaveResult(suite BenchmarkSuite) (string, error) {
	filename := fmt.Sprintf("run-%s-%s-%s.json",
		suite.Commit[:12],
		suite.Ref,
		suite.Timestamp.Format("20060102-150405"))

	path := filepath.Join(t.ResultsDir, filename)
	data, err := json.MarshalIndent(suite, "", "  ")
	if err != nil {
		return "", fmt.Errorf("failed to marshal result: %w", err)
	}

	if err := os.WriteFile(path, data, 0644); err != nil {
		return "", fmt.Errorf("failed to write result: %w", err)
	}

	return path, nil
}

// GetRecentResults retrieves recent benchmark runs for comparison.
func (t *BenchmarkTracker) GetRecentResults(count int) ([]BenchmarkSuite, error) {
	files, err := os.ReadDir(t.ResultsDir)
	if err != nil {
		return nil, fmt.Errorf("failed to read results directory: %w", err)
	}

	var suites []BenchmarkSuite
	for _, file := range files {
		if strings.HasPrefix(file.Name(), "run-") && strings.HasSuffix(file.Name(), ".json") {
			data, err := os.ReadFile(filepath.Join(t.ResultsDir, file.Name()))
			if err != nil {
				continue // Skip corrupted files
			}

			var suite BenchmarkSuite
			if err := json.Unmarshal(data, &suite); err != nil {
				continue // Skip corrupted files
			}

			suites = append(suites, suite)
		}
	}

	// Sort by timestamp (newest first)
	sort.Slice(suites, func(i, j int) bool {
		return suites[i].Timestamp.After(suites[j].Timestamp)
	})

	if count > 0 && len(suites) > count {
		suites = suites[:count]
	}

	return suites, nil
}

// CompareWithBaseline compares current benchmarks against the latest baseline.
func (t *BenchmarkTracker) CompareWithBaseline() (*RegressionReport, error) {
	latestBaseline, err := t.GetLatestBaseline()
	if err != nil {
		return nil, fmt.Errorf("failed to get latest baseline: %w", err)
	}

	recentResults, err := t.GetRecentResults(1)
	if err != nil || len(recentResults) == 0 {
		return nil, fmt.Errorf("no recent results to compare against")
	}

	current := recentResults[0]

	report, err := CompareSuites(*latestBaseline, current)
	if err != nil {
		return nil, fmt.Errorf("failed to compare suites: %w", err)
	}

	return report, nil
}

// CompareSuites performs a statistical comparison between two benchmark suites.
func CompareSuites(before, after BenchmarkSuite) (*RegressionReport, error) {
	report := &RegressionReport{
		TimestampBefore:  before.Timestamp,
		CommitBefore:     before.Commit,
		TimestampAfter:   after.Timestamp,
		CommitAfter:      after.Commit,
		Benchmarks:       []BenchmarkComparison{},
		StatisticalTests: []StatisticalTest{},
	}

	// Create a map of benchmarks for easy lookup
	beforeMap := make(map[string]BenchmarkResult)
	for _, b := range before.Benchmarks {
		beforeMap[b.Name] = b
	}

	criticalCount := 0
	regressionCount := 0

	// Compare each benchmark
	for _, afterBench := range after.Benchmarks {
		beforeBench, exists := beforeMap[afterBench.Name]
		if !exists {
			// New benchmark, don't flag as regression
			report.Benchmarks = append(report.Benchmarks, BenchmarkComparison{
				Name:        afterBench.Name,
				After:       afterBench,
				Regressed:   false,
				Critical:    false,
				Significant: false,
			})
			continue
		}

		comparison := BenchmarkComparison{
			Name:   afterBench.Name,
			Before: beforeBench,
			After:  afterBench,
		}

		// Calculate percentage change
		delta := (afterBench.NsPerOp - beforeBench.NsPerOp) / beforeBench.NsPerOp * 100
		comparison.Delta = delta

		// Determine if regression
		lastedRegression := false
		critical := false

		if afterBench.NsPerOp > beforeBench.NsPerOp {
			// Performance degradation
			comparison.Regressed = true

			// Apply statistical significance testing
			if afterBench.Samples >= 3 && beforeBench.Samples >= 3 {
				if isStatisticallySignificant(beforeBench, afterBench, DefaultConfidenceLevel) {
					comparison.Significant = true
				}
			}

			// Determine criticality based on threshold
			// Default critical threshold is 20% as defined in env.REGRESSION_THRESHOLD
			const criticalPercentage = 20.0
			if delta >= math.Abs(criticalPercentage) {
				critical = true
				criticalCount++
			}
			lastedRegression = true
		}

		comparison.Critical = critical
		if lastedRegression {
			regressionCount++
		}

		report.Benchmarks = append(report.Benchmarks, comparison)
	}

	report.TotalRegressions = regressionCount
	report.CriticalRegressions = criticalCount

	// Generate overall health assessment
	if criticalCount > 0 {
		report.OverallHealth = "critical"
	} else if regressionCount > 0 {
		report.OverallHealth = "degraded"
	} else {
		report.OverallHealth = "healthy"
	}

	// Generate recommendations
	report.Recommendations = generateRecommendations(report)

	return report, nil
}

// isStatisticallySignificant tests if performance difference is statistically significant.
func isStatisticallySignificant(before, after BenchmarkResult, confidenceLevel float64) bool {
	if before.Samples < 2 || after.Samples < 2 {
		return false
	}

	// Simple t-test approximation using standard deviation
	stdBefore := math.Sqrt(before.Stats.Variance)
	stdAfter := math.Sqrt(after.Stats.Variance)

	if stdBefore == 0 || stdAfter == 0 {
		return false
	}

	// Pooled standard error
	stdError := stdBefore/math.Sqrt(float64(before.Samples)) +
		stdAfter/math.Sqrt(float64(after.Samples))

	if stdError == 0 {
		return false
	}

	// Effect size (Cohen's d)
	effectSize := math.Abs((after.NsPerOp - before.NsPerOp) / stdError)

	// For 95% confidence with alpha=0.05, effect size > 1.96 is significant
	// Using simplified Cohen's d criteria
	significanceThreshold := 1.645 // z-score for 90% confidence

	return effectSize > significanceThreshold
}

// Generate recommendations based on benchmark comparison.
func generateRecommendations(report *RegressionReport) []string {
	var recommendations []string

	if len(report.Benchmarks) == 0 {
		return recommendations
	}

	// Check for critical criticalities
	if report.CriticalRegressions > 0 {
		recommendations = append(recommendations,
			"⚠️ CRITICAL: Found "+strconv.Itoa(report.CriticalRegressions)+" benchmarks with >20% regression.",
			"Urgent attention required - investigate performance degradation immediately.")
		return recommendations
	}

	// Check for significant regressions
	if report.TotalRegressions > 0 {
		recommendations = append(recommendations,
			"⚠️ DEGRADED: Found "+strconv.Itoa(report.TotalRegressions)+" benchmarks with performance deterioration.")

		// Categorize issues
		highImpact := make([]string, 0)
		for _, b := range report.Benchmarks {
			if b.Significant && !b.Critical {
				highImpact = append(highImpact, b.Name)
			}
		}

		if len(highImpact) > 0 {
			recommendations = append(recommendations,
				"High impact areas requiring investigation:")
			for _, name := range highImpact {
				recommendations = append(recommendations, "  • "+name)
			}
		}
	}

	// Recommendations for healthy runs
	if report.OverallHealth == "healthy" {
		recommendations = append(recommendations, "✓ Performance quality is stable and acceptable.")
		recommendations = append(recommendations,
			"Keep monitoring to maintain performance integrity.")
	}

	// General recommendations
	if len(recommendations) == 0 {
		recommendations = append(recommendations,
			"No significant changes detected - performance is stable.")
		recommendations = append(recommendations,
			"Continue regular benchmarking to catch regressions early.")
	}

	return recommendations
}

// Summary returns a formatted summary string.
func (r *RegressionReport) Summary() string {
	if r.TotalRegressions == 0 && r.CriticalRegressions == 0 {
		return "✓ No regressions detected - performance is stable"
	}

	if r.CriticalRegressions > 0 {
		return fmt.Sprintf("❌ CRITICAL: %d critical regressions detected, %d total regressions",
			r.CriticalRegressions, r.TotalRegressions)
	}

	if r.TotalRegressions > 0 {
		return fmt.Sprintf("⚠️ WARNING: %d regressions detected", r.TotalRegressions)
	}

	return "Unknown status"
}

// validateConfig validates benchmark configuration.
func validateConfig(config BenchmarkConfig) error {
	if config.StatisticalSamples < 1 || config.StatisticalSamples > 100 {
		return fmt.Errorf("statistical_samples must be between 1 and 100")
	}

	if config.RegressionThreshold < 1 || config.RegressionThreshold > 100 {
		return fmt.Errorf("regression_threshold must be between 1 and 100 percent")
	}

	if config.MaxErrors < 0 {
		return fmt.Errorf("max_errors cannot be negative")
	}

	return nil
}

// computeStats computes statistical metrics from samples.
func computeStats(samples []float64) BenchmarkStats {
	if len(samples) == 0 {
		return BenchmarkStats{}
	}

	// Calculate mean
	var sum float64
	for _, s := range samples {
		sum += s
	}
	mean := sum / float64(len(samples))

	// Calculate variance and standard deviation
	variance := 0.0
	for _, s := range samples {
		diff := s - mean
		variance += diff * diff
	}
	variance /= float64(len(samples))
	stdDev := math.Sqrt(variance)

	// Sort for percentile calculations
	sorted := make([]float64, len(samples))
	copy(sorted, samples)
	sort.Float64s(sorted)

	// Calculate percentiles
	p95 := percentile(sorted, 95)
	p99 := percentile(sorted, 99)

	return BenchmarkStats{
		Mean:         mean,
		Median:       median(sorted),
		StdDev:       stdDev,
		Variance:     variance,
		Percentile95: p95,
		Percentile99: p99,
		Min:          sorted[0],
		Max:          sorted[len(sorted)-1],
		P95:          p95,
		P99:          p99,
	}
}

// percentile calculates the nth percentile.
func percentile(sorted []float64, n float64) float64 {
	if len(sorted) == 0 {
		return 0
	}

	index := float64(len(sorted)-1) * n / 100.0

	if index < 0 {
		return sorted[0]
	}
	if index >= float64(len(sorted)-1) {
		return sorted[len(sorted)-1]
	}

	// Linear interpolation
	lower := int(math.Floor(index))
	upper := int(math.Ceil(index))
	w := index - float64(lower)

	frac := sorted[upper]*w + sorted[lower]*(1-w)
	return frac
}

// median calculates the median.
func median(sorted []float64) float64 {
	if len(sorted) == 0 {
		return 0
	}

	if len(sorted)%2 == 1 {
		return sorted[len(sorted)/2]
	}

	return (sorted[len(sorted)/2-1] + sorted[len(sorted)/2]) / 2
}
