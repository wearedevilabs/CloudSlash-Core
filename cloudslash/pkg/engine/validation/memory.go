// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package validation

import (
	"context"
	"runtime"
	"sync"
	"time"
)

// MemorySnapshot captures memory usage metrics at a point in time
type MemorySnapshot struct {
	Timestamp   time.Time
	HeapAlloc   uint64
	HeapInuse   uint64
	SystemAlloc uint64
	TotalAlloc  uint64
	Goroutines  int
}

// MemoryValidator tracks and validates memory usage during streaming
type MemoryValidator struct {
	mu sync.RWMutex

	snapshots      []MemorySnapshot
	maxAllocations uint64 // Peak allocations
	startTime      time.Time
	lastSnapshot   time.Time
	metrics        *StreamingMetrics
}

// NewMemoryValidator creates a new memory validator
func NewMemoryValidator(metrics *StreamingMetrics) *MemoryValidator {
	if metrics == nil {
		metrics = NewStreamingMetrics()
	}
	return &MemoryValidator{
		metrics:      metrics,
		snapshots:    make([]MemorySnapshot, 0),
		startTime:    time.Now(),
		lastSnapshot: time.Now(),
	}
}

// TakeSnapshot captures current memory usage
func (mv *MemoryValidator) TakeSnapshot() MemorySnapshot {
	mv.mu.Lock()
	defer mv.mu.Unlock()

	var m runtime.MemStats
	runtime.ReadMemStats(&m)

	snapshot := MemorySnapshot{
		Timestamp:   time.Now(),
		HeapAlloc:   m.HeapAlloc,
		HeapInuse:   m.HeapInuse,
		SystemAlloc: m.Sys,
		TotalAlloc:  m.TotalAlloc,
		Goroutines:  runtime.NumGoroutine(),
	}

	mv.snapshots = append(mv.snapshots, snapshot)

	// Track peak allocation
	if snapshot.HeapAlloc > mv.maxAllocations {
		mv.maxAllocations = snapshot.HeapAlloc
	}

	mv.lastSnapshot = snapshot.Timestamp

	return snapshot
}

// MemoryResult holds memory validation results
type MemoryResult struct {
	PeakHeapUsage    uint64
	PeakHeapMB       float64
	MaxAllowedMB     float64
	MemoryUsageTrend MemoryTrend
	GoroutineCount   int
	LeakSensitive    bool
	MemoryHealthy    bool
}

// MemoryTrend indicates the direction of memory growth
type MemoryTrend string

const (
	TrendNeutral     MemoryTrend = "neutral"
	TrendIncreasing  MemoryTrend = "increasing"
	TrendStable      MemoryTrend = "stable"
	TrendFluctuating MemoryTrend = "fluctuating"
)

// ValidateMemory runs all memory validation checks
func (mv *MemoryValidator) ValidateMemory() *MemoryResult {
	mv.mu.RLock()
	defer mv.mu.RUnlock()

	if len(mv.snapshots) == 0 {
		return &MemoryResult{
			MemoryHealthy: false,
			LeakSensitive: false,
		}
	}

	// Calculate statistics
	heapAllocs := make([]uint64, len(mv.snapshots))
	for i, s := range mv.snapshots {
		heapAllocs[i] = s.HeapAlloc
	}

	// Find peak
	peak := mv.maxAllocations

	// Check for memory leaks
	trend := mv.analyzeMemoryTrend()
	memoryHealthy := mv.totalMemoryUsageMB(peak) < mv.MaxAllowedMB()

	result := &MemoryResult{
		PeakHeapUsage:    peak,
		PeakHeapMB:       float64(peak) / (1024 * 1024),
		MaxAllowedMB:     mv.MaxAllowedMB(),
		MemoryUsageTrend: trend,
		GoroutineCount:   mv.snapshots[len(mv.snapshots)-1].Goroutines,
		LeakSensitive:    mv.isLeakSensitive(trend),
		MemoryHealthy:    memoryHealthy,
	}

	return result
}

// analyzeMemoryTrend determines if memory is growing steadily
func (mv *MemoryValidator) analyzeMemoryTrend() MemoryTrend {
	n := len(mv.snapshots)
	if n < 5 {
		return TrendStable
	}

	// Sample first 4 and last 4 snapshots to avoid index errors
	firstSample := mv.snapshots[:4]
	lastSample := mv.snapshots[n-4 : n]

	// Calculate average heap allocation
	var firstAvg, lastAvg uint64
	sampleSize := len(firstSample)
	for _, s := range firstSample {
		firstAvg += s.HeapAlloc
	}
	firstAvg = firstAvg / uint64(sampleSize)

	sampleSize = len(lastSample)
	for _, s := range lastSample {
		lastAvg += s.HeapAlloc
	}
	lastAvg = lastAvg / uint64(sampleSize)

	// If last samples are significantly higher, trend is increasing
	if lastAvg > uint64(float64(firstAvg)*1.5) {
		return TrendIncreasing
	} else if lastAvg > uint64(float64(firstAvg)*1.2) {
		return TrendFluctuating
	}

	// Check variance
	variance := mv.calcVariance()
	if variance > 0.2 { // 20% variance indicates volatility
		return TrendFluctuating
	}

	return TrendStable
}

// isLeakSensitive determines if memory trend suggests a leak
func (mv *MemoryValidator) isLeakSensitive(trend MemoryTrend) bool {
	// Leaks are typically identified by linear growth over time
	// Count samples with increasing memory
	increasingCount := 0
	for i := 1; i < len(mv.snapshots); i++ {
		if mv.snapshots[i].HeapAlloc > mv.snapshots[i-1].HeapAlloc {
			increasingCount++
		}
	}

	increasingRatio := float64(increasingCount) / float64(len(mv.snapshots)-1)

	// If > 70% of samples show increase, likely a leak
	return increasingRatio > 0.7
}

// calcVariance calculates the variance of memory usage
func (mv *MemoryValidator) calcVariance() float64 {
	if len(mv.snapshots) == 0 {
		return 0
	}

	// Calculate mean
	var sum uint64
	for _, s := range mv.snapshots {
		sum += s.HeapAlloc
	}
	mean := float64(sum) / float64(len(mv.snapshots))

	// Calculate variance
	variance := 0.0
	for _, s := range mv.snapshots {
		deviation := float64(s.HeapAlloc) - mean
		variance += deviation * deviation
	}

	variance /= float64(len(mv.snapshots))
	return variance / (mean * mean)
}

// totalMemoryUsageMB returns total memory usage in MB
func (mv *MemoryValidator) totalMemoryUsageMB(heapUsage uint64) float64 {
	return float64(heapUsage) / (1024 * 1024)
}

// MemoryGrowthRate estimates growth rate per 100 resources
func (mv *MemoryValidator) MemoryGrowthRate() float64 {
	mv.mu.RLock()
	defer mv.mu.RUnlock()

	if len(mv.snapshots) < 2 {
		return 0
	}

	// Get number of resources processed
	totalResources := mv.metrics.TotalResources()

	// Get durations
	duration := mv.snapshots[len(mv.snapshots)-1].Timestamp.Sub(mv.snapshots[0].Timestamp)
	if duration.Seconds() == 0 {
		return 0
	}

	// Calculate resources per second
	_ = float64(totalResources) / duration.Seconds()

	// Estimate memory growth (MB/s * resources/s)
	// Note: This is an estimate based on the provided metrics
	return 0 // Placeholder - need to integrate with actual memory tracking
}

// checkMemoryConstraint validates memory is under 512MB
func (mv *MemoryValidator) MaxAllowedMB() float64 {
	return 512.0
}

// ValidateCombined runs all streaming validations with memory tracking (stub for integration)
func (mv *MemoryValidator) ValidateCombined() *CombinedValidationResult {
	// Create validator components
	streamingValidator := NewStreamingValidator(nil)
	// responsiveValidator := NewResponsivenessValidator()

	// Attach metrics
	streamingValidator = streamingValidator.WithMetrics(mv.metrics)

	// Track memory over time at intervals
	_ = time.NewTicker(500 * time.Millisecond)

	_ = streamingValidator

	return nil
}

// CombinedValidationResult holds all validation results
type CombinedValidationResult struct {
	StreamingResult  *StreamingValidator
	MemoryResult     *MemoryResult
	ResponsiveResult *ResponsivenessResult
	Passed           bool
	OverallScore     float64
}

// CleanupIfNeeded suggests memory cleanup if needed (stub)
func (mv *MemoryValidator) CleanupIfNeeded(ctx *context.Context) bool {
	result := mv.ValidateMemory()

	// EW impetus dunused
	if result.MemoryUsageTrend == TrendIncreasing &&
		result.PeakHeapMB > 350.0 {
		return false // Suggest forcing GC
	}

	return true
}
