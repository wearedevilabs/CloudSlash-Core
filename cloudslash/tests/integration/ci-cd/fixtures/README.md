# Integration Test Fixtures

Test data, configurations, and expected outputs for CI/CD integration tests.

## Directory Structure

```
fixtures/
├── valid-config.yaml           # Valid CloudSlash configuration
├── invalid-config.yaml         # Invalid configuration (missing fields)
├── empty-terraform.tfstate     # Empty Terraform state (no resources)
├── minimal-resources.tfstate   # Minimal resource set (3 resources)
├── multiple-resources.tfstate  # Multiple resource types (10+ resources)
└── baseline-drift.tfstate      # Resources with drift from baseline
```

## Valid Configuration

```yaml
region: us-east-1
mock: true
required-tags: Environment,Team,CostCenter
rules: test-rules.yaml
output-dir: ./tests/integration/ci-cd/artifacts
json-logs: true
```

## Invalid Configuration

```yaml
region: us-east-1
# Missing: required-tags, rules, output-dir
# This should trigger Exit Code 2
```

## Error Cases

### Empty State
- **Trigger**: No resources found
- **Expected Exit Code**: 0 (graceful handling)
- **Detector**: `detector.go` checks for empty state

### Minimal Resources
- **Resources**: 3 EC2 instances
- **Cost**: ~$100/mo
- **Expected Exit Code**: 0 (happy path)

### Multiple Resources
- **Resources**: 10 EC2, 5 S3, 3 RDS, 2 Lambda
- **Total Cost**: ~$1,000/mo
- **Expected Exit Code**: 0 (no issues)

### Drift from Baseline
- **Resources**: Similar to baseline but 1 dev resource
- **Expected Exit Code**: 3 (drift detected)
- **Detector**: `drift_detector.go` compares with baseline
