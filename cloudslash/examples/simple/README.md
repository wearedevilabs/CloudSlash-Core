# Simple Single-Account CloudSlash Setup

This example demonstrates a minimal CloudSlash configuration designed for teams getting started on a single cloud account.

## Contents
- `cloudslash.yaml`: Minimal scan policy and basic waste heuristics.
- `.gitlab-ci.yml`: Automated GitLab CI pipeline integration for nightly cost auditing.

## Usage
```bash
cloudslash scan --config ./cloudslash.yaml
```
