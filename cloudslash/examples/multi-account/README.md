# Multi-Account Enterprise CloudSlash Setup

This example demonstrates how to configure and execute CloudSlash across complex, multi-account enterprise organizations.

## Contents
- `cloudslash.yaml`: High-throughput parallel scanning limits, multi-region filters, and enterprise tagging rules.
- `.gitlab-ci.yml`: Matrix pipeline scanning multiple AWS member accounts and Azure subscriptions in parallel.

## Usage
```bash
# Scan across AWS organization
cloudslash scan --config ./cloudslash.yaml --concurrency 16
```
