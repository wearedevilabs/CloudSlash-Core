# CloudSlash CI/CD Examples

This directory contains production-ready CI/CD workflow examples for CloudSlash cost monitoring and drift detection.

## Quick Start

1. Copy the appropriate workflow file to your repository's `.github/workflows/` directory
2. Add your `CLOUDSLASH_API_KEY` to repository secrets
3. Configure your cloud provider credentials
4. Customize the configuration for your infrastructure

## Workflow Files

### 🛡️ cloudslash-cost-guard.yml

**Full-featured PR cost regression detection.**

**Features:**
- Compares costs between PR and base branch
- Blocks merge on cost regression (> $100 or > 10%)
- Posts detailed PR comments with cost breakdown
- Supports multi-account scanning (dev/staging/prod)
- Uploads CSV reports as artifacts
- Syncs results to CloudSlash SaaS dashboard

**Best for:** Teams wanting strict cost control on infrastructure changes.

**Configuration:**
```yaml
# Required secrets
CLOUDSLASH_API_KEY: Your CloudSlash API key
AWS_ROLE_DEV: IAM role ARN for dev account
AWS_ROLE_STAGING: IAM role ARN for staging account
AWS_ROLE_PROD: IAM role ARN for prod account

# Customizable (via env variables)
COST_THRESHOLD_AMOUNT: "100"    # USD threshold
COST_THRESHOLD_PERCENT: "10"    # Percentage threshold
```

**Exit codes used:**
- `0` — Success, no regression
- `1` — Cost regression detected
- `2` — Scan error

---

### 🔍 cloudslash-drift-detection.yml

**Scheduled infrastructure monitoring.**

**Features:**
- Runs daily (configurable schedule)
- Detects infrastructure drift vs baseline
- Sends Slack alerts on drift detection
- Tracks cost trends over time
- Supports multiple environments
- Keeps 90 days of drift history

**Best for:** Production monitoring and catching unauthorized changes.

**Configuration:**
```yaml
# Required secrets
CLOUDSLASH_API_KEY: Your CloudSlash API key
SLACK_WEBHOOK: Slack webhook URL for alerts
AWS_ROLE_DEV: IAM role for dev
AWS_ROLE_STAGING: IAM role for staging
AWS_ROLE_PROD: IAM role for prod

# Customizable
DRIFT_ALERT_THRESHOLD: "5"      # Resources drifted
COST_ALERT_THRESHOLD: "50"      # Cost delta threshold
SLACK_CHANNEL_CRITICAL: "#alerts"
SLACK_CHANNEL_WARNING: "#warnings"
```

**Exit codes used:**
- `0` — No drift
- `3` — Drift detected
- `4` — Partial data

**Manual trigger:**
```bash
gh workflow run cloudslash-drift-detection.yml -f environment=prod -f full_scan=true
```

---

### 🚀 cloudslash-simple.yml

**Minimal starter template.**

**Features:**
- Basic cost scanning on PRs and pushes
- Simple PR comment with cost summary
- Warns (doesn't block) on cost increases
- Easy to customize

**Best for:** Getting started quickly or smaller projects.

**Configuration:**
```yaml
# Required secrets
CLOUDSLASH_API_KEY: Your CloudSlash API key
AWS_ACCESS_KEY_ID: AWS access key
AWS_SECRET_ACCESS_KEY: AWS secret key
```

---

## Multi-Account Setup

To scan multiple AWS accounts, set up IAM roles in each account:

```hcl
# Terraform: IAM role for CloudSlash
resource "aws_iam_role" "cloudslash" {
  name = "cloudslash-scan-role"
  
  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect = "Allow"
      Principal = {
        Federated = "arn:aws:iam::ACCOUNT_ID:oidc-provider/token.actions.githubusercontent.com"
      }
      Action = "sts:AssumeRoleWithWebIdentity"
      Condition = {
        StringEquals = {
          "token.actions.githubusercontent.com:aud" = "sts.amazonaws.com"
          "token.actions.githubusercontent.com:sub" = "repo:ORG/REPO:ref:refs/heads/main"
        }
      }
    }]
  })
}
```

---

## Configuration File

Create `.cloudslash/config.yaml` in your repository:

```yaml
# CloudSlash configuration
version: "1.0"

# Global settings
defaults:
  regions:
    - us-east-1
    - us-west-2
  output_format: json

# Per-environment configuration
environments:
  dev:
    aws:
      role_arn: "${AWS_ROLE_DEV}"
      regions: [us-east-1]
    threshold:
      amount: 50
      percent: 20
  
  staging:
    aws:
      role_arn: "${AWS_ROLE_STAGING}"
      regions: [us-east-1, us-west-2]
    threshold:
      amount: 100
      percent: 15
  
  prod:
    aws:
      role_arn: "${AWS_ROLE_PROD}"
      regions: [us-east-1, us-west-2, eu-west-1]
    threshold:
      amount: 500
      percent: 10

# Resource filters
filters:
  include:
    - "*"
  exclude:
    - "*.tmp"
    - "*test*"

# Waste detection rules
waste_rules:
  idle_ec2:
    enabled: true
    cpu_threshold: 5  # Alert if CPU < 5% for 7 days
    
  unattached_volumes:
    enabled: true
    
  old_snapshots:
    enabled: true
    age_days: 90
```

---

## Troubleshooting

### "Exit code 2: Scan failed"

- Check `CLOUDSLASH_API_KEY` is set correctly
- Verify cloud provider credentials
- Ensure IAM roles have sufficient permissions

### "Exit code 1: Cost regression"

This is expected! Review the PR comment for details.

### "Exit code 3: Drift detected"

Infrastructure changed outside of your workflow. Review changes in CloudSlash dashboard.

### "Exit code 4: Partial data"

Some providers failed to scan. Check logs for specific errors.

---

## Next Steps

1. **Set up CloudSlash account:** https://cloudslash.io
2. **Get API key:** From your CloudSlash dashboard
3. **Configure IAM roles:** For each AWS account you want to scan
4. **Add secrets:** To your GitHub repository
5. **Customize:** Adjust thresholds and filters for your needs

---

## Other Platforms

See examples for:
- GitLab CI (`.gitlab-ci.yml`)
- Azure DevOps (`azure-pipelines.yml`)
- CircleCI (`.circleci/config.yml`)

---

## Support

- Documentation: https://docs.cloudslash.io
- Issues: https://github.com/DrSkyle/cloudslash/issues
- Slack: https://cloudslash.io/slack
