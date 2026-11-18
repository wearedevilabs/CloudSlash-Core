# CloudSlash GitLab CI Template Documentation
# ============================================
# Official templates for CloudSlash CI/CD integration
#
# This directory contains production-ready GitLab CI templates with
# reusable job components for CloudSlash scanning and analysis.
#
# 📁 Directory Structure
#   ├── .gitlab/
#   │   └── templates/
#   │       └── gitlab-ci-template.yml      # Main reusable template
#   ├── examples/
#   │   ├── simple/                         # Basic configuration
#   │   │   └── .gitlab-ci.yml
#   │   └── multi-account/                  # Advanced configuration
#   │       └── .gitlab-ci.yml
#   └── README.md                           # This file

---

## 🚀 Quick Start

### 1. Simple Integration (5 minutes)

```yaml
# Add to your repository as .gitlab-ci.yml

include:
  - local: '.gitlab/templates/gitlab-ci-template.yml'

variables:
  CLOUDSLASH_ENVIRONMENT: dev
```

### 2. Parameterized Integration

```yaml
include:
  - local: '.gitlab/templates/gitlab-ci-template.yml'

variables:
  CLOUDSLASH_ENVIRONMENT: dev
  CLOUDSLASH_VERSION: v2.2.0
  COST_THRESHOLD_AMOUNT: "100"
  COST_THRESHOLD_PERCENT: "10"
```

### 3. Custom Job

```yaml
include:
  - local: '.gitlab/templates/gitlab-ci-template.yml'

stages:
  - scan

custom_scan_job:
  extends: .cloudslash_scan
  rules:
    - if: $CI_PIPELINE_SOURCE == "merge_request_event"
  script:
    - |
      cloudslash scan \
        --config .cloudslash/config.yaml \
        --environment ${CLOUDSLASH_ENVIRONMENT} \
        --output sarif \
        --output-file findings.sarif
```

---

## 📋 Available Templates

### Core Templates (`gitlab-ci-template.yml`)

| Template | Purpose | Usage |
|----------|---------|-------|
| `.cloudslash_scan` | Base scan job | `extends: .cloudslash_scan` |
| `.cloudslash_mr_comment` | Posts MR comments | `extends: .cloudslash_mr_comment` |
| `.cloudslash_baseline_update` | Updates baseline | `extends: .cloudslash_baseline_update` |
| `.cloudslash_drift_detection` | Detects drift | `extends: .cloudslash_drift_detection` |

### Execution Counter-Reference
- `.setup_all_environments` (setup_all_environments): Shared YAML anchor that performs cache setup and CloudSlash installation.
- `cloudslash_scan` (gitlab-ci-template.yml base job): Calls `cloudslash_scan` for MR-based cost scanning.
- `dotenv_report` (simple/.gitlab-ci.yml): Generates a dotenv artifact from cloudslash_scan results.
- `aggregate_mr_comments` (multi-account/.gitlab-ci.yml): Posts or prepends MR notes for each environment scan job.

### Pipeline Job Counter-Reference
- `cost_scan_mr` (simple/.gitlab-ci.yml): Puts both cloudslash_scan and dotenv_report in a sequential stage.
- `scan_mr_multi_env` (multi-account/.gitlab-ci.yml): Runs multiple environment scans sequentially, with data passed to aggregate_mr_comments for notes per environment.

---

## 🔧 Configuration Variables

### Required Variables

| Variable | Description | Default | Example |
|----------|-------------|---------|---------|
| `CLOUDSLASH_ENVIRONMENT` | Target environment | - | `dev`, `staging`, `prod` |
| `GITLAB_TOKEN` | GitLab personal access token (api scope) | - | **Set in CI/CD settings** |

### Optional Variables

| Variable | Description | Default | Example |
|----------|-------------|---------|---------|
| `CLOUDSLASH_VERSION` | CloudSlash binary version | Latest stable | `v2.2.0` |
| `COST_THRESHOLD_AMOUNT` | Cost threshold in USD | `100` | `500` |
| `COST_THRESHOLD_PERCENT` | Percentage threshold | `10` | `15` |

---

## 📊 Pipeline Stages

### Stage 1: Setup
- **Purpose**: Download and cache CloudSlash binary
- **Jobs**: `setup_cache` (simple), `setup_all_environments` (multi-account)
- **Duration**: ~30 seconds (only on cache miss)
- **Performance**: 3-5x faster after first run due to caching

### Stage 2: Scan
- **Purpose**: Execute CloudSlash analysis
- **Jobs**: Cost scanning, drift detection, baseline updates
- **Performance**: 2-10 minutes depending on infrastructure size
- **Artifacts**: Results, reports, DOTENV variables

### Stage 3: Notify
- **Purpose**: Post results to GitLab
- **Jobs**: MR comments, email alerts (uncomment for production)
- **Performance**: ~5 seconds

---

## 🎯 Use Cases

### Use Case 1: Basic Cost Scanning

**Goal**: Detect cost regressions on every merge request

```yaml
include:
  - local: '.gitlab/templates/gitlab-ci-template.yml'

variables:
  CLOUDSLASH_ENVIRONMENT: dev

stages:
  - scan

cost_scan_job:
  extends: .cloudslash_scan
  rules:
    - if: $CI_PIPELINE_SOURCE == "merge_request_event"
```

### Use Case 2: Multi-Environment Scanning

**Goal**: Scan multiple environments in parallel

```yaml
include:
  - local: '.gitlab/templates/gitlab-ci-template.yml'

variables:
  CLOUDSLASH_ENVIRONMENT: dev
  COST_THRESHOLD_AMOUNT: "100"

stages:
  - scan

# Runs for dev, staging, prod
cost_scan_dev:
  extends: .cloudslash_scan
  rules:
    - if: $CI_PIPELINE_SOURCE == "merge_request_event"
  variables:
    CLOUDSLASH_ENVIRONMENT: dev

cost_scan_staging:
  extends: .cloudslash_scan
  rules:
    - if: $CI_PIPELINE_SOURCE == "merge_request_event"
  variables:
    CLOUDSLASH_ENVIRONMENT: staging

cost_scan_prod:
  extends: .cloudslash_scan
  rules:
    - if: $CI_PIPELINE_SOURCE == "merge_request_event"
  variables:
    CLOUDSLASH_ENVIRONMENT: prod
    COST_THRESHOLD_AMOUNT: "500"
```

### Use Case 3: Scheduled Drift Detection

**Goal**: Automatically detect infrastructure drift daily

```yaml
include:
  - local: '.gitlab/templates/gitlab-ci-template.yml'

# Setup schedule in GitLab UI (crons like: 0 2 * * *)
schedule_drift_check:
  extends: .cloudslash_drift_detection
  rules:
    - if: $CI_PIPELINE_SOURCE == "schedule"
  variables:
    CLOUDSLASH_ENVIRONMENT: prod
```

### Use Case 4: Baseline Management

**Goal**: Automatically update baselines on main branch

```yaml
include:
  - local: '.gitlab/templates/gitlab-ci-template.yml'

baseline_update_job:
  extends: .cloudslash_baseline_update
  rules:
    - if: $CI_COMMIT_BRANCH == "main"
```

---

## 🔐 Security Best Practices

### 1. Token Management

```yaml
# ❌ BAD: Hardcoded in YAML
variables:
  GITLAB_TOKEN: "glpat-xxxxxxxxxxxx"

# ✅ GOOD: Use CI/CD variables (masked)
variables:
  GITLAB_TOKEN: $GITLAB_TOKEN  # configured in Settings > CI/CD
```

### 2. Protected Branches

```yaml
# Protect variant update jobs
baseline_update_prod:
  extends: .cloudslash_baseline_update
  rules:
    - if: $CI_COMMIT_BRANCH == "main"
      when: on_success
      allow_failure: false
  only:
    - main
```

### 3. Minimal Permissions

Create a token with only necessary permissions:
- **Minimal**: Read access to projects
- **For MR comments**: `api` scope (minimal subset)

### 4. Cache Write Safety

```yaml
# Use separate cache for production to prevent overwrites
cache:
  key: cloudslash-${CI_COMMIT_REF_NAME}
  paths:
    - .cloudslash-cache/
```

---

## 📈 Performance Optimization

### 1. Caching Strategy

```yaml
# Global cache with file-based key
cache:
  key:
    files:
      - .gitlab/templates/gitlab-ci-template.yml
  paths:
    - .cloudslash-cache/
  policy: push-pull
```

### 2. Parallel Scanning

```yaml
# Scan multiple regions in parallel
parallel:
  matrix:
    - ENVIRONMENT: [dev, staging, prod]
    - REGION: [us-east-1, us-west-2, eu-west-1]
```

### 3. Smart Triggers

```yaml
rules:
  # Only scan on MRs affecting cloud resources
  - if: '$CI_MERGE_REQUEST_COMMITS.length > 0'
  # Skip on documentation-only changes
  - if: '$CI_MERGE_REQUEST_TITLE =~ /^docs:/'
    when: never
```

---

## 🛠️ Troubleshooting

### Issue: "GITLAB_TOKEN not set"

**Solution**: Add variable in GitLab UI
1. Navigate to **Settings > CI/CD > Variables**
2. Add `GITLAB_TOKEN` with mask enabled
3. Pick API scope token (not deploy token)

### Issue: "Scan failed: unable to download CloudSlash"

**Solution**:
```yaml
# Verify download URL
variables:
  CLOUDSLASH_VERSION: v2.2.0
```

### Issue: "Cache miss on every run"

**Solution**:
```yaml
# Test cache manually
setup_cache:
  stage: setup
  script:
    - ls -lh .cloudslash-cache/cloudslash
  cache:
    - key: cloudslash-binary
      paths:
        - .cloudslash-cache/
```

### Issue: "Artifacts not passed to downstream jobs"

**Solution**: Ensure `.needs` directive is set
```yaml
downstream_job:
  extends: job A
  needs:
    - job: job A
      artifacts: true
```

---

## 🔄 Customization Guide

### Adding Your Analysis

```yaml
custom_analysis:
  extends: .cloudslash_scan
  script:
    - |
      # Run CloudSlash
      cloudslash scan \
        --config .cloudslash/config.yaml \
        --environment ${CLOUDSLASH_ENVIRONMENT} \
        --output json \
        --output-file custom-results.json

      # Add your analysis
      python analyze_results.py custom-results.json
```

### Output Formats

```yaml
output_formats:
  - json      # Structured output for automation
  - csv       # Excel-compatible reports
  - sarif     # GitHub/SARIF for security tools
  - table     # Human-readable text output
  - github-pr # MR-integrated output
```

### Extending Templates

```yaml
my_extended_scan:
  extends:
    - .cloudslash_scan
    - .cloudslash_mr_comment
  rules:
    - if: $CI_PIPELINE_SOURCE == "merge_request_event"
  script:
    - |
      cloudslash scan \
        --config .cloudslash/config.yaml \
        --environment ${CLOUDSLASH_ENVIRONMENT} \
        --output json \
        --output-file extended-results.json
```

---

## 📖 Advanced Examples

### Example: Tiered Environment Thresholds

```yaml
include:
  - local: '.gitlab/templates/gitlab-ci-template.yml'

stages:
  - scan

# Different thresholds per environment
tiered_scanning:
  extends: .cloudslash_scan
  parallel:
    matrix:
      - ENVIRONMENT: [dev, staging, prod]
        THRESHOLD: [50, 200, 1000]
  rules:
    - if: $CI_PIPELINE_SOURCE == "merge_request_event"
  script:
    - |
      cloudslash scan \
        --config .cloudslash/config.yaml \
        --environment ${ENVIRONMENT} \
        --threshold-amount ${THRESHOLD} \
        --output json \
        --output-file results-${ENVIRONMENT}.json
```

### Example: Side-by-Side Comparison

```yaml
side_by_side:
  extends: .cloudslash_scan
  rules:
    - if: $CI_PIPELINE_SOURCE == "merge_request_event"
  script:
    - |
      # Compare against multiple branches
      for branch in main develop; do
        cloudslash scan \
          --config .cloudslash/config.yaml \
          --environment ${CLOUDSLASH_ENVIRONMENT} \
          --compare-to ${branch} \
          --output json \
          --output-file comparison-${branch}.json
      done
```

### Example: Policy Enforcement

```yaml
policy_check:
  extends: .cloudslash_scan
  rules:
    - if: $CI_PIPELINE_SOURCE == "merge_request_event"
  script:
    - |
      cloudslash scan \
        --config .cloudslash/config.yaml \
        --environment ${CLOUDSLASH_ENVIRONMENT} \
        --output json \
        --fail-on-violation \
        --output-file policy-results.json

      # Exit non-zero if violations exceed threshold
      VIOS=$(jq -r '.policyViolations // [] | length' policy-results.json)
      if [ "$VIOS" -gt 10 ]; then
        echo "Too many policy violations: $VIOS"
        exit 1
      fi
```

---

## 📚 Related Resources

- **CloudSlash Documentation**: https://docs.cloudslash.dev
- **GitLab CI Documentation**: https://docs.gitlab.com/ee/ci/yaml/
- **CloudSlash Registry**: https://registry.cloudslash.dev
- **Cloud Slash Cloud**: https://app.cloudslash.dev

---

## 🤝 Contributing

Templates are maintained as part of the CloudSlash project. For issues:
1. Check existing documentation
2. Review CloudSlash GitHub discussions
3. Open an issue with template details

---

## 📄 License

**Part of CloudSlash                                   ★**

See [LICENSE](../../../LICENSE) for CloudSlash core engine.
See [sdk/LICENSE](../../sdk/LICENSE) for plugin SDK.
