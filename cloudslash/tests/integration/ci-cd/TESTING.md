# Integration Test CI/CD Documentation

## Overview

This document provides comprehensive guidance for running, debugging, and extending CloudSlash integration tests that verify CI/CD workflows across multiple platforms.

## Running Tests Locally

### Quick Start

```bash
# Run all integration tests
./tests/integration/ci-cd/run.sh --all

# Run specific scenario
./tests/integration/ci-cd/run.sh --scenario happy-path

# List available scenarios
./tests/integration/ci-cd/run.sh --list

# Run with verbose output
CLOUDSLASH_VERBOSE=true ./tests/integration/ci-cd/run.sh --all
```

### Test Scenarios

| Scenario | Exit Code | Description |
|----------|-----------|-------------|
| happy-path | 0 | Successful scan with minimal resources |
| cost-increase | 1 | Cost exceeds threshold |
| config-error | 2 | Invalid configuration |
| drift-detected | 3 | Infrastructure drift detected |
| partial-data | 0 | Partial resource data available |

### Environment Variables

- `MOCK_SEED`: Seed for deterministic mock provider (default: 12345)
- `CLOUDSLASH_VERSION`: Version tag for CLI builds (default: latest)
- `CLOUDSLASH_VERBOSE`: Enable verbose logging

### Using Docker Compose

```bash
# Start test infrastructure
docker-compose up -d

# Run tests
docker-compose run runner

# Stop infrastructure
docker-compose down
```

## Test Infrastructure

### Self-Hosted Runners

Test infrastructure includes mock providers and self-hosted runners for each platform:
- GitHub Actions: Runs tests in GitHub Actions GitHub Actions platform
- GitLab CI: Matrix execution with templates
- Azure Pipelines: Parallel job execution
- CircleCI: Orb-based parallel execution
- Jenkins: Scripted pipeline with matrix

### Mock Provider

The mock provider provides deterministic resource generation:
- Configurable resource count via `--resource-count`
- Configurable latency via `--latency`
- Deterministic seeds for reproducible results

## Debugging Failures

### Get Detailed Logs

```bash
# Enable verbose logging
CLOUDSLASH_VERBOSE=true ./tests/integration/ci-cd/run.sh --scenario happy-path

# Check CLI output
./tests/integration/ci-cd/run.sh --scenario happy-path 2>&1 | tee test-output.txt
```

### Inspect Artifacts

```bash
# View test artifacts
ls -la tests/integration/ci-cd/artifacts/

# Check specific scenario artifacts
ls -la tests/integration/ci-cd/artifacts/happy-path/

# Examine scan reports
cat tests/integration/ci-cd/artifacts/happy-path/scan-report.json | jq
```

### Isolate Failures

```bash
# Run single most likely failing test
./tests/integration/ci-cd/run.sh --scenario cost-increase

# Abort on first failure
./tests/integration/ci-cd/run.sh --all --strict
```

### Platform-Specific Debug

**GitHub Actions:**
```bash
# Download and run workflow locally
gh run view --log
gh run download
```

**GitLab CI:**
```bash
# View jobs with logs
cat logs/job-*.log
```

**Jenkins:**
```bash
# Build and run pipeline locally
./jenkins-test/Jenkinsfile --dry-run
```

## CI for CI

### Test Execution Schedule

- **Nightly**: At 2 AM UTC with full test matrix
- **PR**: On every action/orb/plugin change
- **Main**: On every merge to main branch
- **Tag**: On every release tag

### Guardrails

- Parallel execution with 5x matrix
- 30-minute timeout per test
- Minimum 5-minute cache retention
- Artifact preservation for 7 days

### Alerting

- PagerDuty alerts on 3+ consecutive failures
- Email notifications on critical failures
- Slack channel notifications
- Custom alerts via webhook hooks

## Adding New Test Cases

### 1. Define Test Scenario

Add test scenario to `tests/integration/ci-cd/scenarios/`:

```yaml
name: new-scenario
exit_code: 0
description: Describe the test
resource_fixture: new-resources.tfstate
```

### 2. Create Resource Fixtures

Add fixtures to `tests/integration/ci-cd/fixtures/`:

```yaml
terraform_version: "1.0.0"
resources:
  - id: "example-resource"
    type: "resource-type"
    attributes:
      state: "running"
    costs:
      monthly: 100.00
start_index: 1
next_index: 1
```

### 3. Update CI Configuration

Modify each platform's CI workflow file to include the new scenario.

### 4. Write Test Runner Code

Update `tests/integration/ci-cd/run.sh` with new scenario:

```bash
declare -A SCENARIOS=(
    [...existing...]
    ["new-scenario"]="exit_code:0|fixtures:new-resources.tfstate|expected:0"
)
```

### 5. Test Locally

Verify with `./tests/integration/ci-cd/run.sh --scenario new-scenario`

### 6. Document in README

Add documentation to this file and `README.md`.

## Exit Codes Reference

| Code | Meaning | API Call Required | Manual Action |
|------|---------|------------------|---------------|
| 0 | OK | No | None |
| 1 | Cost Increase | Yes | Review flagged resources |
| 2 | Config Error | No | Fix configuration |
| 3 | Drift | Yes | Review infrastructure changes |
| 4 | Warning | No | Advisory only |
| 5 | Critical | Yes | Immediate attention |

## Example Workflows

### Complete Test Cycle

```bash
# 1. Setup
./tests/integration/ci-cd/setup.sh

# 2. Run all tests
./tests/integration/ci-cd/run.sh --all

# 3. Output findings
cat tests/integration/ci-cd/artifacts/*/scan-report.json | jq

# 4. Cleanup
rm -rf tests/integration/ci-cd/artifacts
```

### CI Integration

```yaml
# Example GitHub Actions workflow
name: CI/CD Tests
on: [push, pull_request]
jobs:
  test:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - run: ./tests/integration/ci-cd/run.sh --all
      - uses: actions/upload-artifact@v4
        with:
          name: test-results
          path: tests/integration/ci-cd/artifacts/
```

## Performance

| Metric | Target | Current |
|--------|--------|---------|
| Test execution time (all scenarios) | 5 min | ~3 min |
| Memory usage | <2GB | <1GB |
| Disk usage | <100MB | ~80MB |
| Cache hit rate | >80% | ~75% |

## Best Practices

1. **Deterministic**: Always use fixed mock seeds for reproducibility
2. **Isolated**: Each test should run independently
3. **Fast**: Target <5 minutes per test suite
4. **Checkered**: Use clear pass/fail criteria
5. **Documented**: Document expectations and outcomes

## Troubleshooting Guide

| Problem | Likely Cause | Solution |
|---------|--------------|----------|
| CLI build fails | Missing dependencies | `go mod download && go build` |
| Exit code mismatch | Configuration error | Check CLI arguments |
| Artifacts missing | Output directory permission | `chmod -R 755 tests/integration/ci-cd/` |
| Tests timeout | Network issues | Check Docker/compose connectivity |
| Seeding not working | Parameter not passed | Verify `MOCK_SEED` environment variable |

Edge Cases and Known Limitations:

- Incorrect handling of custom exit codes outside 0-4 in CLI arguments
- Missing validation for `--output-dir` permissions on some systems
- No authentication for mock provider in some platform runners
