# CloudSlash GitHub Action

[![GitHub Marketplace](https://img.shields.io/badge/marketplace-cloudslash-blue)](https://github.com/marketplace/actions/cloudslash)
[![Actions Status](https://github.com/cloudslash/action/workflows/test-action.yml/badge.svg)](https://github.com/cloudslash/action/actions)
[![License](https://img.shields.io/badge/license-Apache--2.0-green.svg)](LICENSE)

Scan your cloud infrastructure costs and detect cost regressions before they impact your budget. CloudSlash integrates with your existing cloud providers to provide comprehensive cost monitoring for AWS, Azure, GCP, and Kubernetes.

## Features

- **Multi-Cloud Support**: AWS, Azure, GCP, Kubernetes
- **Cost Regression Detection**: Automated alerts for unexpected cost increases
- **Pull Request Analysis**: Get cost impact insights on every PR
- **Multi-Account Support**: Scan across multiple cloud accounts
- **Artifact Reporting**: Download detailed scan reports
- **SaaS Integration**: Sync results to CloudSlash platform for collaboration

## Prerequisites

- A GitHub repository with cloud infrastructure (AWS, Azure, GCP, or Kubernetes)
- Terraform or IaC configurations enabled in your environment
- API credentials configured in your CloudSlash config file

## Quick Start

### Basic Usage

Add this to your workflow file:

```yaml
name: Cost Scan
on: [push, pull_request]
jobs:
  scan:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: cloudslash/action@v1
        with:
          environment: 'production'
          compare-to: 'main'
```

### Complete Example

```yaml
name: CloudCost Monitor
on:
  pull_request:
    branches: [ main ]
  workflow_dispatch:
    inputs:
      environment:
        description: 'Environment to scan'
        required: true
        default: 'production'
        type: choice
        options:
          - development
          - staging
          - production

jobs:
  cloudslash-scan:
    name: Infrastructure Cost Scan
    runs-on: ubuntu-latest
    permissions:
      id-token: write
      contents: read
    
    steps:
      - name: Checkout code
        uses: actions/checkout@v4
        with:
          fetch-depth: 2

      - name: Run CloudSlash Scan
        uses: cloudslash/action@v1
        id: cloudslash
        with:
          config: .cloudslash/config.yml
          environment: ${{ github.event.inputs.environment || github.ref_name }}
          compare-to: 'main'
          fail-on-regression: 'true'
          threshold-amount: '100'
          threshold-percent: '10'
          sync-to-saas: 'true'

      - name: Check scan results
        if: steps.cloudslash.outputs.cost-delta != '0.00'
        run: |
          echo "Cost change detected: ${{ steps.cloudslash.outputs.cost-delta }}"

      - name: Download scan report
        uses: actions/download-artifact@v4
        with:
          name: cloudslash-scan-results-${{ github.sha }}

      - name: View full report
        run: |
          ls -la *.html *.json *.csv
```

## Input Configuration

| Input | Required | Default | Description |
|-------|----------|---------|-------------|
| `config` | No | `.cloudslash/config.yml` | Path to CloudSlash configuration file |
| `environment` | No | - | Environment to scan (dev, staging, prod, etc.) |
| `compare-to` | No | - | Base branch to compare against for PRs |
| `fail-on-regression` | No | `true` | Fail the workflow if cost regression exceeds threshold |
| `threshold-amount` | No | - | Dollar amount threshold for warnings |
| `threshold-percent` | No | - | Percentage threshold for warnings |
| `sync-to-saas` | No | `true` | Sync scans to CloudSlash SaaS platform |

## Output Configuration

The action sets the following outputs:

| Output | Description |
|--------|-------------|
| `exit-code` | Exit code from the CloudSlash scan |
| `cost-delta` | Cost difference compared to base branch (dollars) |
| `cost-change-percent` | Percentage change in cost |
| `report-url` | URL to the full scan report (when available) |

## Configuration File

Create a CloudSlash config file at `.cloudslash/config.yml`:

```yaml
# CloudSlash Configuration
providers:
  aws:
    region: us-east-1
    accounts:
      - id: "123456789012"
    role_arn: arn:aws:iam::123456789012:role/OIDCRole

  azure:
    subscription_ids:
      - "00000000-0000-0000-0000-000000000000"

  gcp:
    project_ids:
      - "your-project-id"
   organization: "your-org-id"

  kubernetes:
    contexts:
      - name: "cluster-name"
        kubeconfig: "~/.kube/config"

# Reporting
report:
  format: "json"  # json, csv, html
  include: ["costs", "usage", "resources"]

# Cost thresholds (optional)
thresholds:
  alert_on: ["increase", "regression"]
  max_increase_percent: 20
  max_increase_amount: 1000
```

## Advanced Usage

### Pull Request Comments

The action automatically comments cost analysis on pull requests when `compare-to` is specified:

```yaml
- uses: cloudslash/action@v1
  with:
    compare-to: 'main'
```

This triggers a comment like:

```
**Cost Regression Analysis**

• Cost Change: $+150.00
• Percentage Change: +12.5%

Full report available in artifacts.
```

### Multi-Account Cloud Cutting

The action supports scanning across multiple cloud accounts automatically:

```yaml
- uses: cloudslash/action@v1
  with:
    environment: 'production'
```

No additional configuration needed - CloudSlash will automatically handle multi-account scenarios.

### Cost Thresholds

Configure thresholds to trigger warnings or failures:

```yaml
- uses: cloudslash/action@v1
  with:
    threshold-amount: '500'    # $500 warning threshold
    threshold-percent: '15'    # 15% increase warning
    fail-on-regression: 'true' # Fail on major regressions
```

### SaaS Integration

Sync scan results to the CloudSlash platform for team collaboration:

```yaml
- uses: cloudslash/action@v1
  with:
    sync-to-saas: 'true'
```

Push to get your SaaS API key. The sync automatically:
- Stores scan history
- Enables cost trend analysis
- Provides team access
- Supports cost optimization insights

### Manual Workflow Dispatch

Run scans on-demand from GitHub Actions UI:

```yaml
on:
  workflow_dispatch:
    inputs:
      environment:
        description: 'Environment to scan'
        required: true
        default: 'production'
        type: choice
        options:
          - development
          - staging
          - production

jobs:
  scan:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: cloudslash/action@v1
        with:
          environment: ${{ github.event.inputs.environment }}
```

## Where to Find Reports

After the action runs:

1. **Artifacts**: Download artifacts named `cloudslash-scan-results-{sha}`
2. **PR Comments**: Check the pull request for automated cost analysis
3. **SaaS**: View reports in CloudSlash dashboard (with sync enabled)

Supported formats:
- **JSON**: Machine-readable for CI/CD integration
- **CSV**: Spreadsheet-compatible for analysis
- **HTML**: Human-readable with visualizations

## Security Considerations

This action uses composite workflows with pre-built binaries. Security best practices:

- Uses official GitHub Actions
- Minimal dependencies
- No code execution from user content
- Self-contained binary
- Reads only from repository

### Credentials Management

- Store API credentials in CloudSlash config file (gitignored)
- Use GitHub Secrets for sensitive data if needed
- Enable IAM best practices in cloud providers

### Access Control

Requires appropriate permissions:
- `id-token: write` for SaaS sync
- `contents: read` for repository access

## Troubleshooting

### Common Issues

#### Config file not found
```
warning::Config file .cloudslash/config.yml not found. Using default configuration.
```
**Solution**: Create a CloudSlash config file at the specified path

#### Permission denied
```
Error: failed to list VPCs: Access Denied
```
**Solution**: Ensure IAM role has correct permissions configured

#### Cost comparison unavailable
```
Running initial scan (no comparison available)
```
**Solution**: Add `compare-to` input for cost regression analysis

### Getting Help

- Check [CloudSlash Documentation](https://docs.cloudslash.io/)
- Open an issue on [GitHub](https://github.com/cloudslash/action/issues)
- Join [Discord Community](https://discord.gg/cloudslash)

## License

Apache License 2.0 - See [LICENSE](https://github.com/your-org/cloudslash-action/blob/main/LICENSE) for details

## Contributing

Contributions are welcome! Please see [CONTRIBUTING.md](https://github.com/your-org/cloudslash-action/blob/main/CONTRIBUTING.md)

## Changelog

### v1.0.0 (2024-01-15)
- Initial release for GitHub Marketplace
- Multi-cloud support (AWS, Azure, GCP, Kubernetes)
- Cost regression detection
- PR comments
- Artifact reporting
- SaaS integration

## Related Projects

- [CloudSlash CLI](https://github.com/your-org/cloudslash)
- [Terraform Provider](https://github.com/your-org/terraform-provider-cloudslash)
- [SaaS Platform](https://saas.cloudslash.io)
