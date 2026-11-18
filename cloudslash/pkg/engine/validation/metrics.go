// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package validation

import (
	"sort"
	"sync"
	"time"
)

// ResourceArrival represents the arrival data point for a single resource
type ResourceArrival struct {
	Timestamp    time.Time
	Index        int64 // Resource index (0-based)
	ResourceType string
}

// MetricPoint represents a timestamped metric recording
type MetricPoint struct {
	Timestamp time.Time
	Resources int
	TotalTime time.Duration
}

// StreamingMetrics collects and analyzes streaming performance metrics
type StreamingMetrics struct {
	mu sync.RWMutex

	arrivals           []ResourceArrival
	startTime          time.Time
	endTime            time.Time
	metricPoints       []MetricPoint
	resourceTypesCount map[string]int
	totalResources     int
}

// NewStreamingMetrics creates a new metrics collector
func NewStreamingMetrics() *StreamingMetrics {
	return &StreamingMetrics{
		arrivals:           make([]ResourceArrival, 0, 100000),
		metricPoints:       make([]MetricPoint, 0, 1000),
		resourceTypesCount: make(map[string]int),
	}
}

// RecordArrival records when a resource arrived during streaming
func (sm *StreamingMetrics) RecordArrival(resourceIdx int64, resourceType string) {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	sm.arrivals = append(sm.arrivals, ResourceArrival{
		Timestamp:    time.Now(),
		Index:        resourceIdx,
		ResourceType: resourceType,
	})

	sm.resourceTypesCount[resourceType]++
	sm.totalResources++
}

// RecordMetricPoint records a metric point at current timestamp
func (sm *StreamingMetrics) RecordMetricPoint(resources int, totalDuration time.Duration) {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	sm.metricPoints = append(sm.metricPoints, MetricPoint{
		Timestamp: time.Now(),
		Resources: resources,
		TotalTime: totalDuration,
	})
}

// StartTimer marks the beginning of streaming
func (sm *StreamingMetrics) StartTimer() {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	sm.startTime = time.Now()
}

// EndTimer marks the end of streaming
func (sm *StreamingMetrics) EndTimer() {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	sm.endTime = time.Now()
}

// ToFirstResourceMetric provides time to first resource
func (sm *StreamingMetrics) ToFirstResourceMetric() time.Duration {
	sm.mu.RLock()
	defer sm.mu.RUnlock()

	if len(sm.arrivals) == 0 {
		return 0
	}

	return sm.arrivals[0].Timestamp.Sub(sm.startTime)
}

// ResourceLatencies returns latencies of all resources from start
func (sm *StreamingMetrics) ResourceLatencies() []time.Duration {
	sm.mu.RLock()
	defer sm.mu.RUnlock()

	if len(sm.arrivals) == 0 {
		return []time.Duration{}
	}

	latencies := make([]time.Duration, len(sm.arrivals))
	for i, arrival := range sm.arrivals {
		latencies[i] = arrival.Timestamp.Sub(sm.startTime)
	}

	return latencies
}

// ResourceCountByType returns resource type distribution
func (sm *StreamingMetrics) ResourceCountByType() map[string]int {
	sm.mu.RLock()
	defer sm.mu.RUnlock()

	// Create copy to avoid race conditions
	copy := make(map[string]int)
	for k, v := range sm.resourceTypesCount {
		copy[k] = v
	}
	return copy
}

// TotalResources returns the total number of resources processed
func (sm *StreamingMetrics) TotalResources() int {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	if sm.totalResources > 0 {
		return sm.totalResources
	}
	return len(sm.arrivals)
}

// UpdateTotalResources updates the total resources count
func (sm *StreamingMetrics) UpdateTotalResources(count int) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	sm.totalResources = count
}

// ScanDuration returns the total scan duration
func (sm *StreamingMetrics) ScanDuration() time.Duration {
	sm.mu.RLock()
	defer sm.mu.RUnlock()

	if sm.endTime.IsZero() {
		return sm.endTime.Sub(sm.startTime)
	}
	return sm.endTime.Sub(sm.startTime)
}

// ArrivalRate calculates average resources per second
func (sm *StreamingMetrics) ArrivalRate() float64 {
	sm.mu.RLock()
	defer sm.mu.RUnlock()

	dur := sm.ScanDuration()
	if dur == 0 {
		return 0
	}

	rate := float64(len(sm.arrivals)) / dur.Seconds()
	return rate
}

// Percentiles calculates resource latencies at specified percentiles
func (sm *StreamingMetrics) Percentiles(percents []float64) []float64 {
	sm.mu.RLock()
	defer sm.mu.RUnlock()

	if len(sm.arrivals) == 0 {
		return make([]float64, len(percents))
	}

	// Create sorted latencies list
	latencies := make([]time.Duration, len(sm.arrivals))
	for i, arrival := range sm.arrivals {
		latencies[i] = arrival.Timestamp.Sub(sm.startTime)
	}
	sort.Slice(latencies, func(i, j int) bool {
		return latencies[i] < latencies[j]
	})

	result := make([]float64, len(percents))
	for i, p := range percents {
		idx := int(float64(len(latencies)-1) * p)
		if idx < 0 {
			idx = 0
		}
		if idx >= len(latencies) {
			idx = len(latencies) - 1
		}
		result[i] = latencies[idx].Seconds()
	}

	return result
}

// BatchesThreshold returns resources threshold for batch detection (5 seconds per spec)
func (sm *StreamingMetrics) BatchesThreshold() time.Duration {
	return 5 * time.Second
}

// KnownGaps calculates known gaps between arrivals exceeding threshold
func (sm *StreamingMetrics) KnownGaps() []time.Duration {
	sm.mu.RLock()
	defer sm.mu.RUnlock()

	if len(sm.arrivals) < 2 {
		return []time.Duration{}
	}

	gaps := make([]time.Duration, 0)
	threshold := sm.BatchesThreshold()

	for i := 1; i < len(sm.arrivals); i++ {
		gap := sm.arrivals[i].Timestamp.Sub(sm.arrivals[i-1].Timestamp)
		if gap > threshold {
			gaps = append(gaps, gap)
		}
	}

	return gaps
}

// StatSummary provides key statistics about the streaming session
func (sm *StreamingMetrics) StatSummary() StreamingStats {
	sm.mu.RLock()
	defer sm.mu.RUnlock()

	stats := StreamingStats{
		TotalResources:  len(sm.arrivals),
		StartDate:       sm.startTime,
		EndDate:         sm.endTime,
		ScanDuration:    sm.ScanDuration(),
		ToFirstResource: sm.ToFirstResourceMetric(),
		ArrivalRate:     sm.ArrivalRate(),
		Percentiles50:   0,
		Percentiles90:   0,
		Percentiles99:   0,
		MaxGap:          0,
	}

	// Calculate latencies
	latencies := sm.ResourceLatencies()
	if len(latencies) > 0 {
		stats.ResourceTypesCount = sm.ResourceCountByType()

		// Calculate percentiles 50, 90, 99
		sort.Slice(latencies, func(i, j int) bool {
			return latencies[i] < latencies[j]
		})

		if len(latencies) >= 2 {
			stats.Percentiles50 = latencies[int(float64(len(latencies))*0.50)].Seconds()
		}
		if len(latencies) >= 10 {
			stats.Percentiles90 = latencies[int(float64(len(latencies))*0.90)].Seconds()
		}
		if len(latencies) >= 100 {
			stats.Percentiles99 = latencies[int(float64(len(latencies))*0.99)].Seconds()
		}

		// Find max gap
		if len(latencies) >= 2 {
			stats.MaxGap = latencies[len(latencies)-1].Seconds()
		}
	}

	return stats
}

// StreamingStats holds summary statistics for validation checks
type StreamingStats struct {
	TotalResources     int
	StartDate          time.Time
	EndDate            time.Time
	ScanDuration       time.Duration
	ToFirstResource    time.Duration
	ArrivalRate        float64
	Percentiles50      float64
	Percentiles90      float64
	Percentiles99      float64
	MaxGap             float64
	ResourceTypesCount map[string]int
}
