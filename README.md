<div align="center">

<img src="assets/cloudslash-mark-on-dark.png" alt="CloudSlash Horizon" width="76" height="76" />

# CloudSlash Horizon

**Find zombie cloud & Kubernetes spend from your terminal in 30 seconds — local-first, read-only, zero SaaS IAM keys required.**

[![Release](https://img.shields.io/github/v/release/wearedevilabs/CloudSlash-Core?style=flat-square&color=6E9BFF)](https://github.com/wearedevilabs/CloudSlash-Core/releases/latest)
[![Core License: AGPLv3](https://img.shields.io/badge/core-AGPLv3-blue?style=flat-square)](cloudslash/LICENSE)
[![SDK License: Apache 2.0](https://img.shields.io/badge/sdk%20%26%20plugins-Apache%202.0-green?style=flat-square)](cloudslash/sdk/LICENSE)

[Website](https://cloudslash.dev) · [Docs](https://docs.cloudslash.dev) · [Plugin Registry](https://registry.cloudslash.dev) · [Web App](https://app.cloudslash.dev)

</div>

---

CloudSlash Horizon builds a local BadgerDB dependency graph of your infrastructure, detects waste and ISO/IEC 21031 carbon hotspots, and compiles deterministic, cryptographically verified remediation plans through its **Safe Autonomous Unwind (S.A.U.)** engine.

The core binary has **zero cloud-vendor SDK dependencies**. Every target system — AWS, GCP, Azure, Kubernetes, Postgres, Linux hosts, or internal APIs — connects through isolated gRPC or script plugins built on the Apache-2.0 [Plugin SDK](cloudslash/sdk). Everything runs locally on your machine with no external network calls unless you opt in to [Horizon sync](https://app.cloudslash.dev).

## Install

### Homebrew (macOS & Linux — Recommended)

```bash
brew install drskyle/tap/cloudslash
```

### Universal Installer (macOS & Linux)

```bash
curl -fsSL https://cloudslash.dev/install.sh | bash
```

### Build from source (Go 1.25+)

```bash
git clone https://github.com/wearedevilabs/CloudSlash-Core.git
cd CloudSlash-Core/cloudslash
make build-core
# produces bin/cloudslash and bin/cs
```

### Upgrading

```bash
cs upgrade
# or with Homebrew:
brew upgrade cloudslash
```

## 30-Second Quickstart

Try the 7-mode terminal cockpit immediately with synthetic data — no cloud credentials required:

```bash
cs tui --demo
```

Scan real infrastructure locally:

```bash
# 1. Initialize ~/.cloudslash config and local store
cs init

# 2. Install a provider plugin from the live registry (e.g. aws, gcp)
cs plugin install gcp

# 3. Verify local environment and plugins
cs doctor

# 4. Run a read-only scan
cs scan

# 5. Open the interactive terminal cockpit
cs tui
```

## Build & Publish a Plugin

Core speaks only generic CRNs (`crn:devi:...`), properties, and graph edges. Scaffold, test, and publish your own plugin in Go (or Python/Bash/Node via `cloudslash-plugin-script`):

```bash
# Scaffold a plugin pinned to cloudslash-plugin-sdk v1.0.0
cs plugin create my-platform
cd cloudslash-plugin-my-platform

# Sync dependencies, build, and install into ~/.cloudslash/plugins/
cs plugin dev

# Test live against Core
cs scan --allow-unsigned

# Publish to the CloudSlash Registry (https://registry.cloudslash.dev/publish)
cs plugin publish --version=v0.1.0
```

## Repository Layout

| Path | Description | License |
| :--- | :--- | :--- |
| [`cloudslash/`](cloudslash/README.md) | Core engine, CLI (`cs`), Charm v2 7-mode cockpit TUI, BadgerDB graph, CEL policy mesh, S.A.U. executor | AGPL-3.0 |
| [`cloudslash/sdk/`](cloudslash/sdk) | Standalone gRPC protobuf contract, CRN parser, and plugin interfaces (`github.com/DrSkyle/cloudslash-plugin-sdk`) | Apache-2.0 |
| [`plugins/`](plugins/README.md) | Reference AWS plugin, starter plugins (`azure`, `gcp`, `k8s`, `Linode`, `postgres`), and script plugin runtime | Apache-2.0 |
| [`cloudslash-registry/`](cloudslash-registry) | Starter CEL policy packs | Apache-2.0 |

## Development & Releasing

```bash
cd cloudslash
go test ./...
make build-core

# Ship a new release (GitHub Releases + Homebrew tap):
make release VERSION=v2.3.1
```

See [`cloudslash/README.md`](cloudslash/README.md), [`cloudslash/CONTRIBUTING.md`](cloudslash/CONTRIBUTING.md), [`cloudslash/LICENSING.md`](cloudslash/LICENSING.md), and [`SECURITY.md`](SECURITY.md).
