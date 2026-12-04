<div align="center">

<img src="assets/cloudslash-mark-on-dark.png" alt="CloudSlash Horizon" width="76" height="76" />

# CloudSlash Horizon

**An open-source, local-first infrastructure graph and terminal cockpit for mapping any system, inspecting blast radius, and running safe reversible actions via plugins.**

[![Release](https://img.shields.io/github/v/release/wearedevilabs/CloudSlash-Core?style=flat-square&color=6E9BFF)](https://github.com/wearedevilabs/CloudSlash-Core/releases/latest)
[![Core License: AGPLv3](https://img.shields.io/badge/core-AGPLv3-blue?style=flat-square)](cloudslash/LICENSE)
[![SDK License: Apache 2.0](https://img.shields.io/badge/sdk%20%26%20plugins-Apache%202.0-green?style=flat-square)](cloudslash/sdk/LICENSE)

[Website](https://cloudslash.dev) · [Docs](https://docs.cloudslash.dev) · [Plugin Registry](https://registry.cloudslash.dev) · [Web App](https://app.cloudslash.dev)

</div>

---

CloudSlash Horizon builds a local BadgerDB dependency graph of any infrastructure you connect — clouds, clusters, repositories, databases, or internal platforms. On top of that unified graph it runs blast-radius traversal, Dinic min-cut network topology, CEL policy checks, cost & ISO/IEC 21031 carbon analysis, and deterministic, reversible operations through its **Safe Autonomous Unwind (S.A.U.)** engine.

The core binary has **zero cloud-vendor SDK dependencies**. Every target system connects through an isolated gRPC or script plugin built on the Apache-2.0 [Plugin SDK](cloudslash/sdk). Everything runs locally on your machine with zero SaaS IAM keys and no external network calls unless you opt in to [Horizon sync](https://app.cloudslash.dev).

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

# 2. Install a multi-platform provider plugin from the live registry (aws, gcp, github)
cs plugin install aws

# 3. Verify local environment and plugins
cs doctor

# 4. Run a read-only scan
cs scan

# 5. Open the interactive terminal cockpit (press 7 to manage plugins & toggle active/inactive)
cs tui
```

## Build & Publish a Plugin

Core speaks only generic CRNs (`crn:devi:...`), properties, and graph edges. Launch the interactive plugin creator to scaffold a compiling Go gRPC plugin (complete with `main_test.go`, runnable starter option, and an `AGENTS.md` handbook for humans & AI coding assistants):

```bash
# Interactive wizard: scaffolds, optionally builds & installs, and opens the folder
cs plugin create my-platform

# Or non-interactive with a runnable starter scan + auto-install:
cs plugin create my-platform --yes --starter --install

# Inspect your new plugin live in the 7-tab TUI:
cs tui --allow-unsigned

# Cross-compile all 4 OS/arch targets & publish a GitHub Release:
cd cloudslash-plugin-my-platform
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
