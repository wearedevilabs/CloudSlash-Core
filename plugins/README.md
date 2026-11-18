# CloudSlash Plugins

Plugins are **completely independent, out-of-process binaries** that communicate with the CloudSlash core engine exclusively via gRPC over the SDK contract.

CloudSlash's engine operates over a generic, universal resource graph (`crn:<domain>:<region>:<account>:<type>:<id>`). Anyone can write a plugin for **any domain** — not just hyperscaler clouds:
- **Cloud Providers**: AWS, Azure, GCP, Linode, DigitalOcean, Hetzner, Scaleway
- **Infrastructure & Orchestration**: Kubernetes, Docker, Nomad, Proxmox, VMware
- **Databases & Storage**: PostgreSQL, MySQL, Redis, ClickHouse, Snowflake, MongoDB
- **SaaS & Identity**: Okta, GitHub, GitLab, Datadog, Slack, Zitadel
- **FinOps & Environmental**: Carbon footprint estimators, SaaS seat auditing, custom internal APIs

The core engine does **not** know or care what technology a plugin targets. As long as a binary implements the gRPC SDK contract and declares its `manifest.yaml`, CloudSlash will discover, scan, evaluate graph policies, and orchestrate actions on it.

## Reference & Starter Plugins in This Directory

This directory provides reference implementations:

| Directory | Target Domain | Capabilities | Manifest | SDK Contract |
| :--- | :--- | :--- | :--- | :--- |
| [`cloudslash-plugin-aws`](./cloudslash-plugin-aws) | AWS Cloud | `scan`, `quarantine`, `remediation`, `permissions`, `render` | `manifest.yaml` | SDK v2 |
| [`cloudslash-plugin-azure`](./cloudslash-plugin-azure) | Microsoft Azure | `scan`, `quarantine`, `remediation` | `manifest.yaml` | SDK v2 |
| [`cloudslash-plugin-gcp`](./cloudslash-plugin-gcp) | Google Cloud | `scan`, `quarantine`, `remediation` | `manifest.yaml` | SDK v2 |
| [`cloudslash-plugin-k8s`](./cloudslash-plugin-k8s) | Kubernetes Clusters | `scan`, `quarantine`, `remediation` | `manifest.yaml` | SDK v2 |
| [`cloudslash-plugin-Linode`](./cloudslash-plugin-Linode) | Linode / Akamai | `scan`, `quarantine` | `manifest.yaml` | SDK v1 |

## Building and Installing Locally

Each plugin is a self-contained Go module:

```bash
cd plugins/cloudslash-plugin-aws
go build -o cloudslash-plugin-aws .

# Install to CloudSlash local plugin directory
mkdir -p ~/.cloudslash/plugins
cp cloudslash-plugin-aws manifest.yaml ~/.cloudslash/plugins/
```
