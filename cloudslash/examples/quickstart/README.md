# CloudSlash Quickstart Guide

This guide walks you through scanning your cloud infrastructure using CloudSlash, reviewing the findings, and testing out automated remediations.

## Prerequisites

1. Install CloudSlash:
   ```bash
   go install github.com/DrSkyle/cloudslash/v2/cmd/cloudslash-cli@latest
   # Or build locally:
   go build -o /usr/local/bin/cloudslash ./cmd/cloudslash-cli
   ```
2. Export your cloud provider credentials (e.g. `AWS_PROFILE`, `AZURE_SUBSCRIPTION_ID`, `GOOGLE_APPLICATION_CREDENTIALS`).

## 1. Run Your First Scan

Run a scan using the included configuration:

```bash
cloudslash scan --config ./examples/quickstart/cloudslash.yaml --region us-east-1
```

To run dry-run policy evaluation on static Terraform plans:
```bash
cloudslash scan --plan=tfplan.json
```

## 2. Review Scan Findings

CloudSlash outputs findings grouped by severity:
- **CRITICAL / HIGH**: Expensive orphaned disks, idle databases with high provisioned IOPS, or exposed high-cost resources.
- **MEDIUM**: Unattached static IPs, oversized instances with <5% average CPU over 14 days.
- **LOW**: Untagged non-production resources.

Export results to JSON for automation or ticketing:
```bash
cloudslash scan --config ./examples/quickstart/cloudslash.yaml --json > report.json
```

## 3. Drift Detection & Baselines

Establish an infrastructure cost baseline:
```bash
cloudslash scan --config ./examples/quickstart/cloudslash.yaml --update-baseline
```

Subsequent runs will detect cost or configuration drifts:
```bash
cloudslash scan --config ./examples/quickstart/cloudslash.yaml --baseline
```

## 4. Remediation and Quarantine (SAU)

CloudSlash includes a Safe Action Unit (SAU) framework that supports reversible quarantining before hard deletions:

```bash
# Preview remediation plan
cloudslash plan --finding <finding-id>

# Apply reversible quarantine
cloudslash apply --quarantine <finding-id>

# Revert quarantine if needed
cloudslash revert --sau-id <sau-id>
```
