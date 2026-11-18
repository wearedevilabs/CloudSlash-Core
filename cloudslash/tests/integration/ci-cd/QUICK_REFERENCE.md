# CloudSlash Integration Tests - Quick Reference

## One-Liners

```bash
# Run all tests
./tests/integration/ci-cd/run.sh --all

# Run specific scenario
./tests/integration/ci-cd/run.sh --scenario happy-path

# List scenarios
./tests/integration/ci-cd/run.sh --list

# Verbose mode
CLOUDSLASH_VERBOSE=true ./tests/integration/ci-cd/run.sh --all
```

## Test Scenarios

| Scenario | Exit Code | Test |
|----------|-----------|------|
| happy-path | ✓ 0 | Successful scan |
| cost-increase | ⚠ 1 | Cost threshold exceeded |
| config-error | ✗ 2 | Invalid configuration |
| drift-detected | ⚠ 3 | Infrastructure changes |
| partial-data | ✓ 0 | Partial data received |

## Artifacts

Generated files in `tests/integration/ci-cd/artifacts/`:
- `scan-report.json` - Full scan results
- `summary.json` - Test summary
- `error-log.txt` - Execution logs

## CI/CD Workflows

| Platform | File | Location |
|----------|------|----------|
| GitHub Actions | `github-actions-test.yml` | `.github/workflows/` |
| GitLab CI | `gitlab-ci-test.yml` | `.gitlab-ci.yml` |
| Azure Pipelines | `azure-pipelines-test.yml` | `azure-pipelines.yml` |
| CircleCI | `circleci-test.yml` | `.circleci/config.yml` |
| Jenkins | `Jenkinsfile` | `tests/integration/ci-cd/jenkins-test/` |

## Docker Compose

```bash
# Start test infrastructure
docker-compose up -d

# View logs
docker-compose logs -f runner

# Run tests
docker-compose run runner

# Stop
docker-compose down
```

## Exit Codes

| Code | Meaning | Action |
|------|---------|--------|
| 0 | ✓ OK | None |
| 1 | ⚠ Cost Increase | Review flagged resources |
| 2 | ✗ Config Error | Fix configuration |
| 3 | ⚠ Drift | Review infrastructure |
| 4 | ⚠ Warning | Advisory |

## Common Commands

```bash
# Setup test environment
./tests/integration/ci-cd/setup.sh

# Check artifacts
ls -la tests/integration/ci-cd/artifacts/

# View JSON artifacts
cat tests/integration/ci-cd/artifacts/*/scan-report.json | jq

# Clean up artifacts
rm -rf tests/integration/ci-cd/artifacts

# Run tests on specific platform (CI only)
# GitHub Actions: `.github/workflows/github-actions-test.yml`
# GitLab CI: `.gitlab-ci.yml`
# Azure Pipelines: `azure-pipelines.yml`
# CircleCI: `.circleci/config.yml`
# Jenkins: `tests/integration/ci-cd/jenkins-test/Jenkinsfile`
```

## Environment Variables

```bash
# Deterministic testing
MOCK_SEED=12345 ./tests/integration/ci-cd/run.sh --all

# Version control
CLOUDSLASH_VERSION=v2.1.0 ./tests/integration/ci-cd/run.sh --all

# Verbose logging
CLOUDSLASH_VERBOSE=true ./tests/integration/ci-cd/run.sh --all
```

## File Locations

```
tests/integration/ci-cd/
├── README.md                  # Main documentation
├── TESTING.md                 # Detailed guide
├── IMPLEMENTATION_SUMMARY.md  # Implementation details
├── run.sh                     # Test runner
├── setup.sh                   # Setup script
├── github-actions-test.yml    # GitHub Actions workflow
├── gitlab-ci-test.yml         # GitLab CI workflow
├── azure-pipelines-test.yml   # Azure Pipelines workflow
├── circleci-test.yml          # CircleCI workflow
├── go-runner.go               # Go test runner
├── fixtures/                  # Test data
│   ├── baseline.tfstate
│   ├── drift.tfstate
│   ├── invalid-config.yaml
│   ├── minimal-resources.tfstate
│   └── multiple-resources.tfstate
├── scenarios/                 # Scenarios
│   └── README.md
└── jenkins-test/
    └── Jenkinsfile            # Jenkins pipeline
```

## Help

```bash
# Get usage information
./tests/integration/ci-cd/run.sh --help
```

## Troubleshooting

```bash
# Build issues
go mod download
go build ./cmd/cloudslash-cli

# Permission issues
chmod +x /tests/integration/ci-cd/run.sh

# Artifact issues
ls -la tests/integration/ci-cd/
```

## Quick Test

```bash
# One test to verify setup
./tests/integration/ci-cd/run.sh --scenario happy-path
```

## CI/CD Integration

```yaml
# Example GitHub Actions
- name: Run Integration Tests
  run: ./tests/integration/ci-cd/run.sh --all
```

## Platform Support Matrix

| Feature | GitHub Actions | GitLab CI | Azure Pipelines | CircleCI | Jenkins |
|---------|----------------|-----------|----------------|----------|---------|
| Matrix execution | ✓ | ✓ | ✓ | ✓ | ✓ |
| Parallel tests | ✓ | ✓ | ✓ | ✓ | ✓ |
| Artifacts | ✓ | ✓ | ✓ | ✓ | ✓ |
| Nightly | ✓ | ✓ | ✓ | ✓ | ✓ |
| PR validation | ✓ | ✓ | ✓ | ✓ | ✓ |
