# CloudSlash Streaming Validation Framework

Validates progressive resource delivery during large-scale cloud infrastructure scans (100k+ resources).

## Features

- **Streaming Metrics**: Tracks resource arrivals, timestamps, and latency
- **Progressive Validation**: Ensures resources appear progressively, not batched at end
- **UI Responsiveness**: Validates 60fps UI updates during streaming
- **Memory Tracking**: Monitors allocations up to 512MB limit
- **Integration Tests**: Deterministic tests with statistical analysis

## Metrics

| Metric | Target | Validation |
|--------|--------|------------|
| Time to First Resource | < 1s | Critical |
| Total Scan Duration (100k) | < 5 min | Warning |
| Memory Usage | < 512MB | Critical |
| Throughput | > 100 rps (100k) | Info |
| UI Updates | 60fps | Warning |

## Performance Targets

- ✓ **First Resource**: Under 1 second
- ✓ **Memory**: Under 512MB
- ✓ **Throughput**: > 333 rps for 100k resources in < 5 minutes
- ✓ **UI Responsiveness**: 60fps updates (≤16ms per frame)
- ✓ **No Excessive Gaps**: None > 5 seconds between batches

## Usage

### Basic Validation

```go
package main

import (
    "log/slog"
    validation "github.com/DrSkyle/cloudslash/v2/pkg/engine/validation"
)

func main() {
    // Create validators
    streaming := validation.NewStreamingValidator(slog.Default())
    responsive := validation.NewResponsivenessValidator()

    // Run validation
    result := streaming.ValidateAll()

    // Check results
    if result.Passed {
        log.Println("Streaming validation passed!")
    } else {
        for _, problem := range result.Problems {
            log.Printf("Warning: %s - %s", problem.Severity, problem.Problem)
        }
    }
}
```

### Integration Testing

```go
// Run integration test
test := validation.IntegrationTest{
    Name:       "production_scan",
    ResourceCount: 100000,
    Scenario:   "stress",
    Metrics:    validation.StandardTargets,
}

result := validation.RunIntegrationTest(test, logger)

if result.Passed {
    fmt.Println("Test passed!")
} else {
    fmt.Printf("Failed: score=%.1f/100\n", result.Results.OverallScore)
}
```

### Combined Validation

```go
// Combine streaming + responsiveness + memory
metrics := validation.NewStreamingMetrics()
streaming := validation.NewStreamingValidator(nil).WithMetrics(metrics)
responsive := validation.NewResponsivenessValidator()
memory := validation.NewMemoryValidator(metrics)

// Run all validations
combined := validation.CombineValidations(streaming, responsive)
score := combined.OverallScore

if score >= 70.0 {
    fmt.Printf("Overall score: %.1f/100 - PASSED\n", score)
} else {
    fmt.Printf("Overall score: %.1f/100 - FAILED\n", score)
}
```

## Core Components

### StreamingValidator (`streaming.go`)

Validates progressive resource delivery characteristics:

```go
validator := NewStreamingValidator(logger)
vr := validator.ValidateAll()

// Check specific metrics
if vr.FirstResourceTime > 1.0 {
    // Handle early arrival failure
}
```

Key checks:
- Time to first resource < 1s
- Resources spread across duration (not batched)
- No gaps > 5 seconds between batches
- Throughput meets requirements

### ResponsivenessValidator (`responsive.go`)

Validates UI frame updates during streaming:

```go
validator := NewResponsivenessValidator()
validator.RecordUpdate(frameID, resourceCount)
result := validator.ValidateResponsiveness(&result)
```

Key checks:
- Frame rate ≥ 60fps (≤16ms per frame)
- P95 frame time < 16ms
- P99 frame time < 50ms
- CPU exception fraction < 5%

### MemoryValidator (`memory.go`)

Tracks and validates memory usage:

```go
metrics := NewStreamingMetrics()
validator := NewMemoryValidator(metrics)

// Periodically capture snapshots
validator.TakeSnapshot()

result := validator.ValidateMemory()
if result.PeakHeapMB > 512.0 {
    // Handle memory leak or high usage
}
```

Key checks:
- Peak memory < 512MB
- No significant memory growth (trend analysis)
- No memory leak detection

## Integration Tests

### Unit Tests

```bash
# Run streaming validator tests
go test -v ./pkg/engine/validation -run TestStreaming

# Run responsiveness tests
go test -v ./pkg/engine/validation -run TestResponsiveness

# Run memory tests
go test -v ./pkg/engine/validation -run TestMemory
```

### Integration Tests

```bash
# Run integration tests
go test -v ./pkg/engine/validation -run TestIntegration

# Run benchmark tests
go test -v ./pkg/engine/validation -run TestBenchmark
```

### Coverage

```bash
# Generate coverage report
go test -coverprofile=coverage.out ./pkg/engine/validation
go tool cover -html=coverage.out
```

## Architecture

```
pkg/engine/validation/
├── streaming.go          # Progressive delivery validation
├── metrics.go            # Streaming metrics collector
├── responsive.go         # UI responsiveness validator
├── memory.go             # Memory tracking and validation
├── integration.go        # Integration testing framework
└── streaming_test.go     # Comprehensive test suite
```

## Scoring

| Component | Weight |
|-----------|--------|
| Streaming + progressive delivery | 50% |
| Memory efficiency | 25% |
| UI responsiveness | 25% |

**Pass Criteria**: Overall score ≥ 70/100

## Implementation Notes

- Uses lock-free metrics collection where possible
- Statistical percentile calculations for latency analysis
- Deterministic tests for reproducible results
- Thread-safe validators for concurrent production use
- Compatible with FAANG-grade test patterns

## Future Enhancements

- Real-time monitoring dashboard integration
- Performance regression baseline tracking
- Real-world AWS/Azure/GCP provider integration
- Automated CI regression testing
