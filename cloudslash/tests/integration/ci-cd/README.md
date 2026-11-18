# CloudSlash Integration Tests

**End-to-end tests for CI/CD workflows and platform integrations**

[![Tests Status](https://github.com/your-org/cloudslash/actions/workflows/github-actions-test.yml/badge.svg)](https://github.com/your-org/cloudslash/actions/workflows/github-actions-test.yml)

## Quick Start

```bash
# Run all tests
./tests/integration/ci-cd/run.sh --all

# Run specific scenario
./tests/integration/ci-cd/run.sh --scenario happy-path

# List scenarios
./tests/integration/ci-cd/run.sh --list
```

## What's Included

### Platform Workflows ✓
- [GitHub Actions](github-actions-test.yml)
- [GitLab CI](gitlab-ci-test.yml)
- [Azure Pipelines](azure-pipelines-test.yml)
- [CircleCI](circleci-test.yml)
- [Jenkins](jenkins-test/Jenkinsfile)

### Test Scenarios ✓
| Scenario | Exit Code | Description |
|----------|-----------|-------------|
| happy-path | ✓ 0 | Successful scan |
| cost-increase | ⚠ 1 | Cost threshold exceeded |
| config-error | ✗ 2 | Invalid configuration |
| drift-detected | ⚠ 3 | Infrastructure changes |
| partial-data | ✓ 0 | Partial data |

### Test Infrastructure ✓
- Deterministic mock provider
- Self-hosted runners configuration
- Docker Compose helpers
- Artifact storage

### Documentation ✓
- [Quick Reference](QUICK_REFERENCE.md) - Command cheat sheet
- [Testing Guide](TESTING.md) - Detailed debugging and troubleshooting
- [Implementation Summary](IMPLEMENTATION_SUMMARY.md) - Architecture details
- [Fixture Docs](fixtures/README.md) - Test data descriptions
- [Scenario Docs](scenarios/README.md) - Test definitions

## Running Tests

### Locally

```bash
# Using shell script (recommended)
./tests/integration/ci-cd/run.sh --all

# Using Go runner
go run ./tests/integration/ci-cd/run.go --all

# With verbose output
CLOUDSLASH_VERBOSE=true ./tests/integration/ci-cd/run.sh --all

# Docker Compose
docker-compose up -d
docker-compose run runner
```

### Environment Variables

```bash
# Deterministic testing (same results every run)
MOCK_SEED=12345 ./tests/integration/ci-cd/run.sh --all

# Version control
CLOUDSLASH_VERSION=v2.1.0 ./tests/integration/ci-cd/run.sh --all
```

### CI/CD Workflows

Each platform runs all 5 test scenarios in parallel:

**GitHub Actions:**
```yaml
# .github/workflows/
- name: Run Integration Tests
  uses: actions/checkout@v4
  with:
    fetch-depth: 0
  run: ./tests/integration/ci-cd/run.sh --all
```

**GitLab CI:**
```yaml
# .gitlab-ci.yml
after_script:
  - ./tests/integration/ci-cd/run.sh --all
```

**Azure Pipelines:**
```yaml
# azure-pipelines.yml
- script: ./tests/integration/ci-cd/run.sh --all
  displayName: 'Run Integration Tests'
```

## Test Artifacts

Test results are stored in:
```
tests/integration/ci-cd/artifacts/
├── happy-path/
│   ├── scan-report.json
│   ├── summary.json
│   └── resources/
├── cost-increase/
│   └── scan-report.json
├── config-error/
│   └── error-log.txt
├── drift-detected/
│   └── drift-report.json
└── partial-data/
    └── partial-report.json
```

## Exit Codes

| Code | Meaning | Action Required | Scope |
|------|---------|-----------------|-------|
| 0 | ✓ Success | None | All scenarios |
| 1 | ⚠ Cost Increase | Review flagged resources | budget-sensitive |
| 2 | ✗ Config Error | Fix configuration | setup phase |
| 3 | ⚠ Drift Detected | Review infrastructure | compliance |
| 4 | ⚠ Warning | Advisory only | best practices |

## CI for CI

### Test Execution Schedule

| Trigger | Schedule | Description |
|---------|----------|-------------|
| Nightly | 2 AM UTC | Full test matrix |
| Pull Request | Every change | PR validation |
| Main Branch | Every merge | regression check |
| Tag Release | Release creation | smoke tests |

### Quality Gates

```yaml
# Example quality gates
coverage: > 60%
test_duration: < 5 minutes
pass_rate: > 95%
parallel_execution: 5x
```

### Alerting

- PagerDuty on 3+ consecutive failures
- Email on critical issues
- Slack notifications to #cloudslash-alerts
- Custom webhook hooks

## Debugging Failures

### Get Detailed Logs

```bash
# Verbose mode
CLOUDSLASH_VERBOSE=true ./tests/integration/ci-cd/run.sh --scenario happy-path

# Save output
./tests/integration/ci-cd/run.sh --scenario happy-path 2>&1 | tee test-output.txt
```

### Inspect Artifacts

```bash
# View all artifacts
ls -la tests/integration/ci-cd/artifacts/

# Check JSON reports
cat tests/integration/ci-cd/artifacts/happy-path/scan-report.json | jq

# View logs
cat tests/integration/ci-cd/artifacts/*/error-log.txt
```

### Isolate Issues

```bash
# Run individual scenario
./tests/integration/ci-cd/run.sh --scenario cost-increase

# With specific seed
MOCK_SEED=99999 ./tests/integration/ci-cd/run.sh --scenario cost-increase
```

### Platform-Specific Debug

**GitHub Actions:**
```bash
gh run view --log
gh run download  # Get artifacts
gh run view [run-id] --web
```

**GitLab CI:**
```bash
cat logs/*.log
gitlab-runner exec docker test-command
```

**Jenkins:**
```bash
# Build locally
./jenkins-test/Jenkinsfile --dry-run
```

## Adding New Test Cases

### Step-by-Step

1. **Define Scenario**
   ```bash
   # Add scenario definition
   nano tests/integration/ci-cd/scenarios/README.md
   ```

2. **Create Fixtures**
   ```bash
   # Create resource fixture
   nano tests/integration/ci-cd/fixtures/my-scenario.tfstate
   ```

3. **Update Runner**
   ```bash
   # Modify run.sh with new scenario
   nano tests/integration/ci-cd/run.sh
   ```

4. **Document**
   ```bash
   # Update fixtures/README.md
   # Add to TESTING.md if needed
   ```

5. **Test Locally**
   ```bash
   ./tests/integration/ci-cd/run.sh --scenario my-scenario
   ```

### Example New Scenario

```yaml
# tests/integration/ci-cd/fixtures/security-test.tfstate
---
terraform_version: "1.0.0"
resources:
  - id: "sec-ec2-1"
    type: "aws_ec2_instance"
    attributes:
      state: "running"
      security_groups: ["restricted"]
    costs:
      monthly: 50.00
---
# Update run.sh
declare -A SCENARIOS=(
    [...existing...]
    ["security-test"]="exit_code:0|fixtures:security-test.tfstate|expected:0"
)
```

## Best Practices

### Deterministic Testing
- Use fixed `MOCK_SEED` for reproducibility
- Disable external dependencies
- Cache downloaded modules

### Performance
- Run tests in parallel (max 5x matrix)
- Use mock provider (sub-second responses)
- Reuse test artifacts when possible

### Quality
- Clear pass/fail criteria
- Comprehensive error messages
- Test isolation (no shared state)
- Fast execution (<5 min per suite)

## Troubleshooting

| Problem | Solution |
|---------|----------|
| Build fails | `go mod download && go build ./cmd/cloudslash-cli` |
| Exit code mismatch | Check CLI arguments and config |
| Permission denied | `chmod +x tests/integration/ci-cd/*.sh` |
| Tests timeout | Check network and Docker connectivity |
| Seeding issues | Verify `MOCK_SEED` environment variable |

## Resources

- [Quick Reference Card](QUICK_REFERENCE.md)
- [Detailed Testing Guide](TESTING.md)
- [Implementation Details](IMPLEMENTATION_SUMMARY.md)
- [Fixture Documentation](fixtures/README.md)
- [Scenario Definitions](scenarios/README.md)

## Contributing

When adding test cases:
1. Add scenario to scenario definitions
2. Create corresponding fixtures
3. Update test runner
4. Document in READMEs
5. Test locally first
6. Run full suite to verify

## License

Copyright 2024-2026 CloudSlash Contributors - AGPL-3.0-or-later
