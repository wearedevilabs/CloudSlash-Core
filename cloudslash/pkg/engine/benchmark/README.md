# CloudSlash Benchmark CI Integration

## Overview

CloudSlash CI Benchmark Integration provides a comprehensive performance monitoring and regression detection system for the CloudSlash codebase. This system ensures that performance stays stable over time and alerts the team to any significant regressions.

## Key Features

### 1. Automated Benchmarking
- **Nightly Run**: Schedule-based benchmarks that process 100,000 mock resources for realistic workload testing
- **PR Triggers**: Benchmarks run on PRs touching `pkg/engine/` or `pkg/tui/` with 10,000 resources
- **Self-hosted Runners**: Consistent environment using self-hosted runners

### 2. Regression Detection
- **20% Threshold**: Critical regressions trigger immediate failure
- **Statistical Analysis**: Benchstat-based statistical significance testing
- **Significance Testing**: Confidence intervals and p-value calculations
- **Deterministic Measurement**: 5 iterations per benchmark for reliable metrics

### 3. Baseline Comparison
- **Dynamic Baselines**: Automatically updated when performance improves
- **Historical Tracking**: Maintains last 30 baselines for trend analysis
- **Multi-format Output**: JSON, CSV, and text formats for different use cases

### 4. Alerting & Notifications
- **Slack Integration**: Real-time alerts for critical failures
- **PR Comments**: Automatic PR updates with performance summary
- **Summary Reports**: Markdown reports for easy sharing

## Exit Codes

| Code | Meaning |
|------|---------|
| 0 | No regression detected - all passed |
| 1 | Critical regression detected (>20% degradation) |
| 2 | Benchmark execution error |

## Workflow

### Nightly Benchmark (100k resources)

```yaml
on:
  schedule:
    - cron: '0 2 * * *'  # 2 AM UTC daily
```

**Purpose**: Comprehensive performance validation
- Tests with realistic workload size (100,000 mock resources)
- Runs full benchmark suite
- Generates statistical analysis
- Compares against latest baseline
- Updates baseline if performance improves

**Failure Impact**:
- Fails CI pipeline if regression detected
- Notifies Slack team
- Keeps regressions for investigation

### PR Benchmark (10k resources)

```yaml
on:
  pull_request:
    paths:
      - 'pkg/engine/**'
      - 'pkg/tui/**'
```

**Purpose**: Early performance regression detection
- Quick validation before merge
- Only tests touched directories
- Processes 10,000 resources
- Posts comments on PRs

**Failure Impact**:
- Fails CI pipeline if regression detected
- Prevents merge of regressed code
- Provides immediate feedback

## Benchmark Results Structure

### Directory Layout

```
.benchmark-results/
├── baselines/                    # Baseline for comparison
│   ├── baseline-abc123def456-20240910-000000.json
│   ├── baseline-abc123def457-20240910-120000.json
│   └── ...
├── nightly-*.txt                # Text format results
├── nightly-*.json               # Full JSON results
├── regressions-*.txt            # Regression reports
└── benchmark-report.md           # Human-readable report
```

### JSON Format

```json
{
  "timestamp": "2024-09-10T02:00:00Z",
  "commit": "abc123def456",
  "ref": "main",
  "trigger": "scheduled",
  "resources": 100000,
  "benchmarks": [
    {
      "name": "BenchmarkScanLarge",
      "operation": "Scan",
      "ns_per_op": 142.5,
      "memory_alloc": 78.3,
      "bytes_alloc": 1576,
      "samples": 5,
      "stats": {
        "mean": 142.5,
        "median": 142.0,
        "std_dev": 2.3,
        "percentile_95": 145.5,
        "percentile_99": 147.2,
        "min": 140.0,
        "max": 145.0
      }
    }
  ]
}
```

## Statistical Analysis

### Benchstat Integration

Uses `benchstat` for statistical comparison:

```bash
benchstat -alpha=0.05 -p 5 baseline.txt current.txt
```

Parameters:
- `-alpha=0.05`: 95% confidence level
- `-p 5`: 5% significance level

### Significance Testing

Statistical significance is calculated using:

```go
// Difficulty (Cohen's d) / Standard Error
effectSize := math.Abs((after - before) / stdError)
```

Significance criteria (simplified):
- Effect size > 1.645 = statistically significant at 90% confidence

### Regression Detection

A regression is flagged when:
1. `after > before` (performance degradation)
2. Additionally, `delta > 20%` (critical threshold)
3. OR `significance > 95%` (statistical difference)

## Using the Benchmark CLI

### Run Benchmarks

```bash
# Run with default settings
cloudslash benchmark run

# Run with custom configuration
cloudslash benchmark run \
  --statistical-samples=10 \
  --regression-threshold=15 \
  --output=json

# Run specific benchmark suite
cloudslash benchmark run --bench-path=./pkg/engine
```

### Compare Results

```bash
# Compare with latest baseline
cloudslash benchmark compare

# Compare specific runs
cloudslash benchmark compare \
  --before Baseline.json \
  --after Current.json

# Generate detailed report
cloudslash benchmark report --output=markdown
```

### View History

```bash
# List recent benchmarks
cloudslash benchmark history --count=10

# View specific benchmark
cloudslash benchmark view --id=abc123def

# Export CSV for analysis
cloudslash benchmark export --format=csv --output=benchmark-data.csv
```

## Integration Setup

### Prerequisites

1. **Self-hosted Runners**: Setup runners in GitHub Actions settings
2. **Benchmark Dependencies**:
   ```bash
   go install github.com/google/benchmark/cmd/benchstat@latest
   go install github.com/aws/aws-sdk-go-v2/... @latest
   ```

3. **Slack Webhook**: Configure `SLACK_WEBHOOK_URL` secret

### GitHub Secrets Required

```
NOTIFY_SLACK_CHANNEL: #channel-name (e.g., landscapes-alert)
SLACK_WEBHOOK_URL: https://hooks.slack.com/services/...
```

### Runner Configuration

Ensure runners have sufficient resources:
- **CPU**: 4+ cores
- **Memory**: 8GB+ RAM
- **Disk**: 50GB+ free space
- **Network**: Stable connection

## Files

### GitHub Actions Workflow

`.github/workflows/benchmark.yml`:
- Defines nightly and PR benchmark jobs
- Handles result storage and comparison
- Generates reports and notifications

### Benchmark Package

`pkg/engine/benchmark/benchmark.go`:
- Main benchmark logic
- Statistical analysis
- Comparison algorithms
- Result management

### CLI Tool

`cmd/cloudslash-benchmark/`:
- Command-line interface
- Local benchmark execution
- Manual comparison
- Result reading

## Best Practices

### Writing Benchmarks

1. **Be Deterministic**
   ```go
   // Good: Deterministic
   loadRandomData()

   // Bad: Non-deterministic
   randomSeed = rand.Int()
   ```

2. **Measure Real Workloads**
   ```go
   // Include realistic data sizes
   for i := 0; i < 10000; i++ {
       // Process realistic data
   }
   ```

3. **Run Enough Iterations**
   ```go
   // Good: Multiple iterations
   BenchmarkYield(b *testing.B) {
       for i := 0; i < b.N; i++ {
           // ...
       }
   }

   // Good: Statistical significance
   -count=5 iterations
   ```

4. **Clean State**
   ```go
   BenchmarkOperation(b *testing.B) {
       Reset(b)
       for i := 0; i < b.N; i++ {
           // ...
       }
   }
   ```

### Git Commit Rules

Don't commit baseline files to repo:

```gitignore
# .gitignore
.benchmark-results/
```

### Reviewing Benchmarks

When code changes trigger benchmarks:

1. Check the full report
2. Verify statistical significance
3. Check affected benchmarks
4. Prioritize fixing critical regressions
5. Update baselines if truly improved

## FAQ

**Q: What resources should I use for benchmarks?**
A:
- PRs: 10,000 resources (quick validation)
- Nightly: 100,000 resources (production scale)
- Adjust based on your use case

**Q: How do I know if a change is significant?**
A:
- Look at `delta_percent` in comparison
- Check if `significant` is true
- Verify statistical significance (95% confidence)

**Q: Can I disable benchmarks for specific PRs?**
A:
Yes, use advance conditionals in the workflow file or comment out that section temporarily.

**Q: How often should baselines be updated?**
A:
Automatically whenever performance improves. Only update manually if you'llfully want to reset.

**Q: What should I do if benchmarks fail?**
A:
1. Review the benchmark report
2. Check if the change is expected
3. Optimize the code
4. Update the baseline if justified
5. Re-run to verify fix

## References

- [testing package docs](https://pkg.go.dev/testing)
- [benchstat tool](https://github.com/google/benchmark/blob/main/README.md#benchstat)
- [statistical significance](https://en.wikipedia.org/wiki/Statistical_significance)
- [GitHub Actions workflows](https://docs.github.com/en/actions/using-workflows)

---

**Maintained by**: CloudSlash Engineering Team
**Last Updated**: 2024-09-10
