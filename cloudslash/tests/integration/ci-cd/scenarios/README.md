# Test Scenarios

Definition of all integration test scenarios for CI/CD workflows.

## Scenario Data Structure

```yaml
name: string                    # Human-readable name
scenario_type: string           # Test scenario type
exit_code: int                  # Expected exit code
description: string             # Test description
resource_fixture: string        # Path to resource fixture
baseline_fixture: string        # Path to baseline fixture (optional)
config_fixture: string          # Path to configuration fixture (optional)
timeout: duration               # Test timeout
parallelizable: bool           # Can run in parallel
expected_artifacts: list        # Expected output artifacts
```

## Available Scenarios

### Happy Path
- **Exit Code**: 0
- **Description**: Successful scan with no issues
- **Resource Fixture**: minimal-resources.tfstate
- **Baseline Fixture**: -
- **Config Fixture**: valid-config.yaml
- **Parallelizable**: true
- **Expected Artifacts**:
  - scan-report.json
  - summary.json
  - resource-report.json

### Cost Increase
- **Exit Code**: 1
- **Description**: Cost exceeds threshold
- **Resource Fixture**: multiple-resources.tfstate
- **Baseline Fixture**: baseline.tfstate
- **Cost Threshold**: $2000
- **Parallelizable**: true
- **Expected Artifacts**:
  - cost-alert.json
  - exceeded-resources.json

### Config Error
- **Exit Code**: 2
- **Description**: Invalid configuration provided
- **Resource Fixture**: invalid-config.yaml
- **Baseline Fixture**: -
- **Parallelizable**: false
- **Expected Artifacts**:
  - config-error.log
  - error-report.json

### Drift Detected
- **Exit Code**: 3
- **Description**: Infrastructure changed from baseline
- **Resource Fixture**: drift.tfstate
- **Baseline Fixture**: baseline.tfstate
- **Parallelizable**: true
- **Expected Artifacts**:
  - drift-report.json
  - diff-highlighted.json

### Partial Data
- **Exit Code**: 0
- **Description**: Partial resource information available
- **Resource Fixture**: multiple-resources.tfstate
- **Baseline Fixture**: -
- **Partial Data**: true
- **Parallelizable**: true
- **Expected Artifacts**:
  - partial-report.json
  - resource-summary.json

### Empty State
- **Exit Code**: 0
- **Description**: No resources found
- **Resource Fixture**: empty-terraform.tfstate
- **Baseline Fixture**: -
- **Parallelizable**: true
- **Expected Artifacts**:
  - empty-state-report.json
  - warning-report.json

## Test Execution

### Local Execution

```bash
# Run all scenarios
./tests/integration/ci-cd/run.sh --all

# Run specific scenario
./tests/integration/ci-cd/run.sh --scenario happy-path

# Run with mock provider
MOCK_SEED=12345 ./tests/integration/ci-cd/run.sh --all
```

### CI/CD Execution

Each CI platform workflow runs all scenarios defined in its configuration:
- GitHub Actions: 5 scenarios (happy-path to partial-data)
- GitLab CI: 5 scenarios with matrix execution
- Azure Pipelines: 5 scenarios with parallel execution
- CircleCI: 5 scenarios with parallel execution
- Jenkins: 5 scenarios with matrix execution

### Platform-Specific Notes

- **GitHub Actions**: Uses nested matrix for platform/scenario combinations
- **GitLab CI**: Supports parallel matrix execution with templates
- **Azure Pipelines**: Uses job matrices for parallel execution
- **CircleCI**: Uses orb and matrix for performance
- **Jenkins**: Uses pipeline matrix for comprehensive testing

## Exit Code Mapping

| Exit Code | Meaning | Action Required |
|-----------|---------|-----------------|
| 0 | Success | No action needed |
| 1 | Cost Increase | Review and remediate |
| 2 | Config Error | Fix and retry |
| 3 | Drift Detected | Align with baseline |
| 4 | Warning | Advisory only |
| 5 | Critical | Immediate attention |

## Artifact Generation

Each test scenario generates the following artifacts:

1. **scan-report.json**: Comprehensive scan results
2. **summary.json**: High-level summary
3. **resource-report.json**: Resource details
4. **cost-report.json**: Cost analysis
5. **drift-report.json**: Drift detection results (if applicable)
6. **error-log.txt**: Execution logs (if errors occurred)

## Deterministic Testing

All tests use deterministic mock data:
- **Seed**: Managed via `MOCK_SEED` environment variable
- **Resource Count**: Configurable per scenario
- **Latency**: Simulated via mock provider
- **Pricing**: Calculated deterministically

## Validation

Tests validate:
1. Exit code matches expected value
2. Required artifacts are generated
3. JSON structure is valid
4. Resource counts match expectations
5. Cost calculations are accurate
