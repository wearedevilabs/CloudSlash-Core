# CloudSlash Examples

Welcome to the CloudSlash examples directory. This directory contains realistic configurations, infrastructure-as-code samples, policy definitions, and extension skeletons to help you get started with CloudSlash.

## Directory Structure

- **[quickstart/](./quickstart/)**: Complete quickstart guide with a realistic `cloudslash.yaml` configuration covering multi-cloud scanning, budget gates, and Slack alerts.
- **[iac-waste-samples/](./iac-waste-samples/)**: Sample Terraform files demonstrating common infrastructure waste patterns (orphaned EBS volumes, unattached Elastic IPs, idle RDS instances, oversized compute).
- **[custom-plugin/](./custom-plugin/)**: A complete skeleton for creating a custom gRPC provider plugin using the CloudSlash Plugin SDK.
- **[cel-policies/](./cel-policies/)**: Common CEL (Common Expression Language) cost and governance policies for automated enforcement.
- **[simple/](./simple/)**: A minimal single-cloud / single-account setup with CI/CD automation.
- **[multi-account/](./multi-account/)**: Multi-account AWS organization and multi-cloud setup with cross-account scanning.

## Quick Run

Scan your infrastructure using the quickstart configuration:
```bash
cloudslash scan --config ./examples/quickstart/cloudslash.yaml
```

Run against Terraform state:
```bash
cloudslash scan --tfstate ./examples/iac-waste-samples/terraform.tfstate
```
