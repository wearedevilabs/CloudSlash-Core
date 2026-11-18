// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package validation

import (
	"fmt"
	"sort"
	"sync"
	"time"
)

// UIUpdate records a UI update event
type UIUpdate struct {
	Timestamp time.Time
	FrameID   int64
	Resources int
}

// ResponsivenessValidator validates UI update behavior during streaming
type ResponsivenessValidator struct {
	mu sync.RWMutex

	updates       []UIUpdate
	startTime     time.Time
	updatesPerSec map[int]int // Updates per second in buckets
}

// NewResponsivenessValidator creates a new UI responsiveness validator
func NewResponsivenessValidator() *ResponsivenessValidator {
	return &ResponsivenessValidator{
		updates:       make([]UIUpdate, 0),
		updatesPerSec: make(map[int]int),
	}
}

// RecordUpdate records a UI frame update
func (rv *ResponsivenessValidator) RecordUpdate(frameID int64, resources int) {
	rv.mu.Lock()
	defer rv.mu.Unlock()

	now := time.Now()
	if rv.startTime.IsZero() {
		rv.startTime = now
	}

	rv.updates = append(rv.updates, UIUpdate{
		Timestamp: now,
		FrameID:   frameID,
		Resources: resources,
	})

	// Buckets at 16ms intervals
	bucketDuration := 16 * time.Millisecond
	bucket := int(now.Sub(rv.startTime) / bucketDuration)
	rv.updatesPerSec[bucket]++
}

// ResponsivenessResult holds validation results for responsiveness checks
type ResponsivenessResult struct {
	Healthy              bool
	AvgFrameTime         float64
	MedianFrameTime      float64
	P95FrameTime         float64
	P99FrameTime         float64
	MinFrameTime         float64
	MaxFrameTime         float64
	TotalFrames          int
	FrameRateHealthy     bool
	CPUExceptionFraction float64 // Fraction of frames exceeding 16ms
	UGHITarget           float64 // Target: <60fps = <16.67ms per frame
}

// ValidatedStreaming represents combined streaming + responsiveness results
type ValidatedStreaming struct {
	StreamingScore         float64
	ResponsivenessScore    float64
	OverallScore           float64
	StreamingProblems      []ValidationProblem
	ResponsivenessProblems []ValidationProblem
}

// ValidateResponsiveness runs all UI responsiveness checks
func (rv *ResponsivenessValidator) ValidateResponsiveness(result *ResponsivenessResult) []*ValidationProblem {
	problems := make([]*ValidationProblem, 0, 10)

	stats := rv.calculateFrameTimes()

	result.AvgFrameTime = stats.Average
	result.MedianFrameTime = stats.Median
	result.P95FrameTime = stats.P95
	result.P99FrameTime = stats.P99
	result.MinFrameTime = stats.Min
	result.MaxFrameTime = stats.Max
	result.TotalFrames = stats.FrameCount

	// Check: Frame rate should be 60fps or higher
	if stats.FrameRateHealthy {
		problems = append(problems, &ValidationProblem{
			Severity: SeverityInfo,
			Problem:  "UI Responsiveness Good",
			Detail:   "Frame updates meeting target (60fps+)",
			Metric:   "frame_rate",
			Value:    "> 60 FPS",
			Limit:    "> 60 FPS",
		})
	} else {
		problems = append(problems, &ValidationProblem{
			Severity: SeverityCritical,
			Problem:  "UI Responsiveness Poor",
			Detail:   "Frame updates below target (60fps+)",
			Metric:   "frame_rate",
			Value:    fmt.Sprintf("%.1f FPS", stats.FrameRate),
			Limit:    "> 60 FPS",
		})
	}

	result.FrameRateHealthy = stats.FrameRateHealthy

	// Check: 95th percentile frame time < 16ms (60fps)
	if stats.P95 > 16.0 {
		problems = append(problems, &ValidationProblem{
			Severity: SeverityWarning,
			Problem:  "P95 Frame Time Exceeded",
			Detail:   fmt.Sprintf("95th percentile of %.2fms exceeds 16ms threshold", stats.P95),
			Metric:   "p95_frame_time",
			Value:    fmt.Sprintf("%.2fms", stats.P95),
			Limit:    "< 16ms",
		})
	}

	// Check: 99th percentile frame time < 50ms (20fps minimum)
	if stats.P99 > 50.0 {
		problems = append(problems, &ValidationProblem{
			Severity: SeverityWarning,
			Problem:  "P99 Frame Time Too High",
			Detail:   fmt.Sprintf("99th percentile of %.2fms is too high", stats.P99),
			Metric:   "p99_frame_time",
			Value:    fmt.Sprintf("%.2fms", stats.P99),
			Limit:    "< 50ms",
		})
	}

	// Check: CPU exception fraction should be small
	result.CPUExceptionFraction = stats.ExceptionFraction
	if stats.ExceptionFraction > 0.05 {
		problems = append(problems, &ValidationProblem{
			Severity: SeverityWarning,
			Problem:  "High CPU Exception Rate",
			Detail:   fmt.Sprintf("%.1f%% of frames took >50ms", stats.ExceptionFraction*100),
			Metric:   "cpu_exception_pct",
			Value:    fmt.Sprintf("%.1f%%", stats.ExceptionFraction*100),
			Limit:    "< 5.0%",
		})
	}

	result.Healthy = len(problems) == 0

	return problems
}

// calculateFrameTimes calculates frame time statistics
func (rv *ResponsivenessValidator) calculateFrameTimes() FrameTimeStats {
	rv.mu.RLock()
	defer rv.mu.RUnlock()

	if len(rv.updates) < 2 {
		return FrameTimeStats{
			FrameCount: len(rv.updates),
			FrameRate:  0.0,
		}
	}

	// Calculate frame deltas between updates
	frameDeltas := make([]float64, 0, len(rv.updates)-1)
	for i := 1; i < len(rv.updates); i++ {
		delta := rv.updates[i].Timestamp.Sub(rv.updates[i-1].Timestamp)
		frameDeltas = append(frameDeltas, delta.Seconds()*1000) // Convert to milliseconds
	}

	if len(frameDeltas) == 0 {
		return FrameTimeStats{
			FrameCount: len(rv.updates),
			FrameRate:  0.0,
		}
	}

	// Sort for percentile calculations
	sort.Float64s(frameDeltas)

	frameCount := float64(len(frameDeltas))
	var avgFrameTime float64

	// Calculate median
	var median float64
	if len(frameDeltas)%2 == 0 {
		median = (frameDeltas[len(frameDeltas)/2-1] + frameDeltas[len(frameDeltas)/2]) / 2
	} else {
		median = float64(frameDeltas[len(frameDeltas)/2])
	}

	// P95 and P99 percentiles
	var p95, p99 float64
	if len(frameDeltas) >= 20 {
		p95 = frameDeltas[int(float64(len(frameDeltas))*0.95)]
	}
	if len(frameDeltas) >= 100 {
		p99 = frameDeltas[int(float64(len(frameDeltas))*0.99)]
	}

	avgFrameTime = frameDeltas[len(frameDeltas)-1] // Last frame time as approximation

	// Calculate frame rate: frames per second
	totalDuration := rv.updates[len(rv.updates)-1].Timestamp.Sub(rv.updates[0].Timestamp)
	frameRate := frameCount / totalDuration.Seconds()

	// CPU exception fraction (frames exceeding 50ms)
	exceptions := 0
	for _, t := range frameDeltas {
		if t > 50.0 {
			exceptions++
		}
	}
	exceptionFraction := float64(exceptions) / frameCount

	// Healthy check: frame rate > 60 FPS (16.67ms per frame)
	frameRateHealthy := frameRate >= 60.0

	return FrameTimeStats{
		FrameCount:        int(frameCount),
		FrameRate:         frameRate,
		Average:           avgFrameTime,
		Median:            median,
		P95:               p95,
		P99:               p99,
		Min:               frameDeltas[0],
		Max:               frameDeltas[len(frameDeltas)-1],
		FrameRateHealthy:  frameRateHealthy,
		ExceptionFraction: exceptionFraction,
	}
}

// FrameTimeStats holds frame time statistics
type FrameTimeStats struct {
	FrameCount        int
	FrameRate         float64
	Average           float64 // Average frame time in ms
	Median            float64 // Median frame time in ms
	P95               float64 // 95th percentile frame time in ms
	P99               float64 // 99th percentile frame time in ms
	Min               float64 // Minimum frame time in ms
	Max               float64 // Maximum frame time in ms
	FrameRateHealthy  bool    // Frame rate >= 60 FPS
	ExceptionFraction float64 // Fraction of frames > 50ms
}

// ScoreResponsiveness calculates a 0-100 score for responsiveness
func (rv *ResponsivenessValidator) ScoreResponsiveness() float64 {
	stats := rv.calculateFrameTimes()

	score := 100.0

	// Deduct for low frame rate
	if !stats.FrameRateHealthy {
		// Below 60fps: 10fps = 0/100
		// Below 30fps: 50/100
		// Below 20fps: 70/100
		if stats.FrameRate < 20.0 {
			// 20fps = 70% of score
		} else if stats.FrameRate < 30.0 {
			// 30fps = 50% of score
		} else {
			// Progressive decrease from ~30fps to 20fps
			normalized := (stats.FrameRate - 20.0) / 10.0
			score = 70.0 + (normalized * 20.0)
		}
	}

	// P95 requirement: <16ms
	if stats.P95 > 16.0 {
		score -= (stats.P95 * 0.5) // 2ms late = 1 point deduction per ms above 16ms
		score = max(0, score)
	}

	// Exception fraction: >5% = penalty
	if stats.ExceptionFraction > 0.05 {
		score -= (stats.ExceptionFraction * 300) // Up to 15-point deduction
		score = max(0, score)
	}

	return score
}

// CombineValidations creates a combined validation result
func CombineValidations(
	streaming *StreamingValidator,
	responsive *ResponsivenessValidator,
) *ValidatedStreaming {
	// Run streaming validation
	streamingResult := streaming.ValidateAll()
	streamingScore := calculateStreamingScore(streamingResult)

	// Run responsiveness validation
	responsiveResult := &ResponsivenessResult{}
	responsiveProblems := responsive.ValidateResponsiveness(responsiveResult)
	responsiveScore := responsive.ScoreResponsiveness()

	// Calculate overall weighted score
	// Streaming is more important (60%) compared to responsiveness (40%)
	overallScore := (streamingScore * 0.6) + (responsiveScore * 0.4)

	problems := make([]ValidationProblem, 0, 10)
	for _, p := range responsiveProblems {
		problems = append(problems, *p)
	}

	return &ValidatedStreaming{
		StreamingScore:         streamingScore,
		ResponsivenessScore:    responsiveScore,
		OverallScore:           overallScore,
		StreamingProblems:      streamingResult.Problems,
		ResponsivenessProblems: problems,
	}
}

// calculateStreamingScore converts validation results to score (0-100)
func calculateStreamingScore(vr ValidationResult) float64 {
	score := 100.0

	// Check: Time to first resource < 1s
	if vr.FirstResourceTime > 1.0 {
		score -= 30.0 // Significant penalty
		score = max(0, score)
	}

	// Check: Resources dispersed, not batched
	if vr.Problems != nil && isProblem(vr.Problems, "Heavy Batch Processing") {
		score -= 10.0
		score = max(0, score)
	}

	// Check: No fragmentation gaps
	if vr.Problems != nil && isProblem(vr.Problems, "Resource Delivery Gap Exceeded") {
		score -= 15.0
		score = max(0, score)
	}

	// Throughput check (higher is better)
	// At 100k resources, need ~333 rps for <5min
	if vr.ThroughputFPS > 0 {
		target := 333.0
		if vr.ResourcesProcessed >= 100000 {
			fmt.Printf("Target throughput for %d resources: %f rps\n", vr.ResourcesProcessed, target)
		}

		// Bonus for exceeding target
		if vr.ThroughputFPS > target {
			bonus := (vr.ThroughputFPS - target) * 0.1
			score += bonus
			score = min(100, score)
		}
	}

	// Memory constraint: <512MB
	if vr.MaxMemoryUsageMB > 512.0 {
		score -= 20.0
		score = max(0, score)
	}

	return score
}

func isProblem(problems []ValidationProblem, problem string) bool {
	for _, p := range problems {
		if p.Problem == problem {
			return true
		}
	}
	return false
}

func max(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func min(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
