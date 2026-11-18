<div align="center">

<img src="assets/cloudslash-mark-on-dark.png" alt="CloudSlash Mark" width="80" height="80" />

```
   _____ _                 _  _____ _           _       
  / ____| |               | |/ ____| |         | |      
 | |    | | ___  _   _  __| | (___ | | __ _ ___| |__    
 | |    | |/ _ \| | | |/ _` |\___ \| |/ _` / __| '_ \   
 | |____| | (_) | |_| | (_| |____) | | (_| \__ \ | | |  
  \_____|_|\___/ \__,_|\__,_|_____/|_|\__,_|___/_| |_|  
                       HORIZON                          
```

> **The universal, system-agnostic visibility, governance, and waste remediation engine.**

[![Go Version](https://img.shields.io/badge/go-1.23+-00ADD8?style=flat-square&logo=go)](https://golang.org)
[![Core License: AGPLv3](https://img.shields.io/badge/core_license-AGPLv3-blue?style=flat-square)](LICENSE)
[![SDK License: Apache 2.0](https://img.shields.io/badge/sdk_license-Apache_2.0-green?style=flat-square)](sdk/LICENSE)
[![Docs](https://img.shields.io/badge/docs-docs.cloudslash.dev-5BA899?style=flat-square)](https://docs.cloudslash.dev)
[![Registry](https://img.shields.io/badge/registry-registry.cloudslash.dev-3A7D6F?style=flat-square)](https://registry.cloudslash.dev)
[![Horizon SaaS](https://img.shields.io/badge/horizon-app.cloudslash.dev-1F2421?style=flat-square)](https://app.cloudslash.dev)

</div>

---

CloudSlash discovers, connects, and optimizes resources across **any system** — bare-metal Linux nodes, PostgreSQL and database clusters, Kubernetes workloads, Git pipelines, cloud infrastructure (AWS, GCP, Azure, Linode), and SaaS subscriptions.

The core engine is **strictly system-agnostic**: zero cloud-SDK dependencies exist in the core binary. Every target system is scanned through decoupled, isolated plugins communicating over gRPC. Everything runs on your machine by default with zero external data transfer unless you explicitly sync to CloudSlash Horizon.

---

## Interactive Interfaces

<div align="center">
  <img src="assets/tui-overview.png" alt="CloudSlash Horizon TUI — Overview Dashboard" width="900" />
</div>

<p align="center">
  <em>The CloudSlash 7-Tab Terminal TUI — Overview Dashboard, Resource Deck, Waste Finder, SCI Carbon Table, Min-Cut Topology, S.A.U. Ledger, and Plugin Manager</em>
</p>

### Terminal Modes & Viewpoints

CloudSlash provides 7 dedicated interactive viewpoints directly inside your terminal, requiring zero local servers, browser tabs, or external network requests:

| Mode | Name | Key | Description |
|:---:|:---|:---:|:---|
| **1** | **Overview Dashboard** | `1` | High-level FinOps KPIs, monthly spend breakdown, identified waste, carbon footprint, and multi-vector telemetry |
| **2** | **Resource Deck & Inspector** | `2` | Split-pane browser: universal resource tree on the left, live metadata, tags, and CEL policy verdicts on the right |
| **3** | **Waste & Sprawl Engine** | `3` | Ranked idle capacity, orphaned storage volumes, unattached IPs, and zombie compute with single-key remediation staging |
| **4** | **Carbon Intensity (SCI)** | `4` | ISO/IEC 21031:2024 Software Carbon Intensity tracking real-time regional grid emission factor indexing ($gCO_2eq/kWh$) |
| **5** | **Network & Topology** | `5` | Dinic Min-Cut graph algorithm identifying cross-zone egress friction, inter-cloud data flows, and transit cost anchors |
| **6** | **S.A.U. Ledger** | `6` | Cryptographic verification log recording state digests and preflight proofs for reversible decommissioning |
| **7** | **Plugin Architecture** | `7` | Installed runtime manager with hot-reloading, health checks, and one-command plugin compilation |

---

### TUI Gallery

#### [2] Universal Resource Hierarchy & Deep Inspector
<div align="center">
  <img src="assets/tui-resources.png" alt="CloudSlash Horizon TUI — Universal Resource Hierarchy & Deep Inspector" width="900" />
</div>

#### [3] FinOps Waste & Resource Sprawl Engine
<div align="center">
  <img src="assets/tui-waste.png" alt="CloudSlash Horizon TUI — Waste & Sprawl Engine" width="900" />
</div>

#### [4] GreenOps · ISO/IEC 21031 Software Carbon Intensity
<div align="center">
  <img src="assets/tui-carbon.png" alt="CloudSlash Horizon TUI — Green Computing Carbon Intensity" width="900" />
</div>

#### [5] Dinic Min-Cut Topology & Cross-Zone Egress Friction
<div align="center">
  <img src="assets/tui-topology.png" alt="CloudSlash Horizon TUI — Network Topology & Egress Friction" width="900" />
</div>

#### [6] S.A.U. Cryptographic Verification Ledger
<div align="center">
  <img src="assets/tui-ledger.png" alt="CloudSlash Horizon TUI — S.A.U. Ledger" width="900" />
</div>

---

## Core Capabilities

- **Universal Topology Graph** — Construct cross-system dependency graphs streaming from gRPC plugins into local BadgerDB storage with Patricia CIDR IP triage.
- **CEL Policy Mesh** — Evaluate custom and built-in Common Expression Language (CEL) compliance and cost rules in O(1) inverted index lookups.
- **S.A.U. Safe Decommissioning** — Sequential Atomic Unwind (S.A.U.) compiles deterministic, cryptographically signed Ed25519 remediation plans with topological reverse DAG unwind (DAG^T) and instant rollback (`cs revert`).
- **Continuous Monitoring & Drift** — Single-command drift detection (`cs drift`), snapshot diffing (`cs diff`), and daemon change watch (`cs watch`).
- **FinOps Chargeback & Audits** — Generate 3-sheet Excel (`.xlsx`) cost-center attribution reports (`cs chargeback`) and M&A executive audit summaries (`cs audit`).
- **CI/CD Quality Gates** — Native SARIF 2.1.0 and GitHub Actions annotations with `--fail-on=critical` and `--cost-threshold` exit code triggers.

---

## Quickstart

### 1. Installation

```bash
# Homebrew (provides both 'cloudslash' and 'cs' commands)
brew tap drskyle/tap && brew install cloudslash

# Go 1.26+
go install github.com/DrSkyle/cloudslash/v2/cmd/cloudslash-cli@latest

# Build from source
git clone https://github.com/wearedevilabs/CloudSlash-Core.git
cd CloudSlash-Core/cloudslash
make build-core
```

### 2. Discover & Scan

```bash
# Interactive setup wizard (~/.cloudslash/cloudslash.yaml + local storage)
cs init

# Check credentials, socket health, and plugin integrity
cs doctor

# Install plugins for your target systems
cs plugin install postgres
cs plugin install k8s
cs plugin install aws

# Run a live scan across all connected systems
cs scan

# Rank idle capacity and orphaned resources by monthly waste
cs scan --waste

# Launch the interactive terminal UI
cs tui
```

### 3. CI/CD Governance Gate

Add CloudSlash directly into your GitHub Actions or GitLab CI pipeline:

```yaml
- name: CloudSlash Policy & Cost Gate
  run: |
    cs scan \
      --format=sarif \
      --output=results.sarif \
      --fail-on=critical \
      --cost-threshold=500
```

---

## CLI Command Reference

| Command | Description |
|---|---|
| `cs scan` | Execute system scans via installed plugins (`--format`, `--waste`, `--fail-on`, `--parallel`) |
| `cs tui` | Launch the interactive quad-pane terminal dashboard |
| `cs diff` | Compare two scan snapshots to inspect newly introduced waste, resolved items, and cost deltas |
| `cs drift` | Run a live scan and diff against the baseline snapshot to flag unmanaged resource additions |
| `cs watch` | Continuous scanning on a scheduled interval with change alerts |
| `cs trend` | Display cost run-rate and capacity trends over time with terminal sparklines |
| `cs plan` | Generate a deterministic S.A.U. remediation plan from the latest scan |
| `cs remediate` | Execute a signed remediation plan locally with pre-action state preservation |
| `cs revert` | Roll back previous remediations using inverse DAG topological execution |
| `cs approval` | Manage quorum approval requests for staged remediation plans |
| `cs chargeback` | Generate finance-ready multi-sheet Excel (`.xlsx`) chargeback workbooks |
| `cs audit` | Produce structured M&A due-diligence audit memos across target infrastructure |
| `cs policy` | Author, validate, and lint CEL rules against fixture snapshots |
| `cs permissions` | Render least-privilege IAM or service account declarations for installed plugins |
| `cs doctor` | Diagnose credentials, plugin sockets, and storage health with `--fix` auto-repair |
| `cs sync` | Push scan snapshots to CloudSlash Horizon for shared team collaboration |

---

## Plugin Architecture

Plugins run as isolated subprocesses communicating over gRPC using HashiCorp's `go-plugin`. Plugins depend strictly on the Apache 2.0 [`sdk`](sdk/) module — never on the AGPLv3 core.

```
 Target Systems (PostgreSQL, Linux, K8s, Git, Clouds)
        |
        v (gRPC Stream)
  +-----------------------------------------------+
  |              Provider Plugins                 |
  +-----------------------+-----------------------+
                          |
                          v
  +-----------------------------------------------+
  |         Pure Core Engine (AGPLv3)             |
  | * In-Memory Topology Graph (BadgerDB Store)   |
  | * CEL Inverted Index Rule Evaluator           |
  | * S.A.U. Kahn Topological Remediation Planner |
  +-----------------------+-----------------------+
                          |
          +---------------+---------------+
          v                               v
   Terminal CLI & 7-Tab TUI       CloudSlash Horizon SaaS
   (100% Local & Offline)         (Read-Only Team Workspace)
```

### Authoring a Custom Plugin

```bash
# Scaffold a new plugin project
cs plugin create my-collector

# Directory layout created:
# |-- main.go           # gRPC server implementation
# |-- plugin.json       # Manifest v2 declaration (capabilities, scopes, assets)
# |-- Makefile          # Multi-architecture cross-compiler
# \-- README.md
```

Example `plugin.json` manifest:

```json
{
  "$schema": "https://registry.cloudslash.dev/schemas/manifest-v2.json",
  "name": "postgres-collector",
  "version": "1.0.0",
  "type": "source",
  "description": "Collects database table metrics, unindexed foreign keys, and idle replicas",
  "entrypoints": {
    "binary": { "command": "cloudslash-plugin-postgres", "protocol": "grpc+goplugin" }
  },
  "capabilities": {
    "read_inventory": {
      "role": "source",
      "effect": "read",
      "environments": ["local", "hosted"]
    }
  }
}
```

Publish your plugin using `cs plugin publish --version=v1.0.0`: automatically builds cross-compiled binaries, computes SHA-256 checksums, and publishes directly to GitHub Releases or the CloudSlash Registry.

---

## CloudSlash Horizon Roadmap

```
             /\_/\  
            ( o.o )   "Visibility everywhere, waste nowhere."
             > ^ <           -- CloudSlash Mascot (:3)
```

Our goal and vision is simple: **give engineers and FinOps teams complete, sovereign visibility across their entire technological footprint without vendor lock-in, proprietary agent tax, or privacy compromises.**

```
+---------------------------------------------------------------------------------------+
| MILESTONE 1: Sovereign Core & Offline TUI                            [Status: Active] |
+---------------------------------------------------------------------------------------+
| [x] 100% system-agnostic core engine (zero cloud-SDK dependencies in binary)         |
| [x] Fast 6-mode terminal dashboard (Bubble Tea quad-pane, topology & finding detail)   |
| [x] O(1) CEL policy mesh with inverted-index attribute matching                       |
| [x] S.A.U. deterministic remediation planning with Ed25519 signatures & DAG rollback  |
| [x] Local embedded BadgerDB event, snapshot, and audit store                          |
+---------------------------------------------------------------------------------------+
                                           |
                                           v
+---------------------------------------------------------------------------------------+
| MILESTONE 2: CloudSlash Horizon Web Control Plane                    [Status: Testing]|
+---------------------------------------------------------------------------------------+
| [x] Instant local scan import (~/.cloudslash/state/latest.json & cs sync)             |
| [x] Multi-source hosted read-only connectors across Linux, K8s, DBs, and clouds       |
| [x] Real-time FinOps chargeback Excel generator & executive M&A due-diligence memos   |
| [x] Signed remediation handoff: DevOps runs locally verified Ed25519 execution plans   |
| [ ] Automated plugin verification & Cosign signature badge in Horizon Registry        |
+---------------------------------------------------------------------------------------+
                                           |
                                           v
+---------------------------------------------------------------------------------------+
| MILESTONE 3: Distributed Policy Mesh & Multi-Cluster Fabric          [Status: Planned]|
+---------------------------------------------------------------------------------------+
| [ ] Peer-to-peer gossip topology synchronization across edge clusters & VPCs          |
| [ ] eBPF socket & kernel telemetry plugin for sub-millisecond network cost tracing    |
| [ ] Community-contributed curated policy library (100+ standard FinOps rules)         |
| [ ] GitOps automated remediation PR generator for Terraform, Pulumi, and OpenTofu     |
+---------------------------------------------------------------------------------------+
                                           |
                                           v
+---------------------------------------------------------------------------------------+
| MILESTONE 4: Sovereign Air-Gapped Appliances                         [Status: Vision] |
+---------------------------------------------------------------------------------------+
| [ ] Fully air-gapped self-hosted Horizon container with zero external telemetry       |
| [ ] Hardware Security Module (HSM) PKCS#11 key support for enterprise plan signing    |
| [ ] Autonomous self-healing infrastructure policies with automated safety circuit-    |
|     breakers                                                                          |
+---------------------------------------------------------------------------------------+
```

---

## Ecosystem & Surfaces

CloudSlash delivers a unified experience across three primary surfaces:

1. **Pure Core Engine & CLI (AGPLv3)** — Fast, autonomous terminal workflow on your own machine. Unlimited local scans, local policy enforcement, S.A.U. planning, and instant rollback.
2. **7-Tab Interactive Horizon TUI (AGPLv3)** — Terminal user interface built with Bubble Tea and Lip Gloss. Features Overview Dashboard, Resource Deck, FinOps Waste Explorer, ISO/IEC 21031 Carbon Table, Dinic Min-Cut Topology, S.A.U. Reversible Ledger, and Universal Plugin Manager.
3. **CloudSlash Horizon (Team Control Plane)** — Shared web control plane at [app.cloudslash.dev](https://app.cloudslash.dev). Inspect graphs in the browser, review team chargeback allocations, and compile signed S.A.U. plans for engineering handoff.

---

## Community & Support

- **Documentation**: [docs.cloudslash.dev](https://docs.cloudslash.dev)
- **Plugin Registry**: [registry.cloudslash.dev](https://registry.cloudslash.dev)
- **Team Workspace**: [app.cloudslash.dev](https://app.cloudslash.dev)
- **Issues & Discussions**: [GitHub Issues](https://github.com/wearedevilabs/CloudSlash-Core/issues)

---

## Licensing

CloudSlash is distributed under a dual-license architecture:

| Component | License | Details |
|---|---|---|
| **Core Engine, CLI, TUI (`pkg/`, `cmd/`)** | [AGPLv3](LICENSE) | Free and open source copyleft. |
| **Plugin SDK (`sdk/`)** | [Apache 2.0](sdk/LICENSE) | Permissive license for building and distributing proprietary or open plugins. |
| **Commercial Exemption & Enterprise** | Commercial | Proprietary license for embedding CloudSlash into enterprise platforms without AGPLv3 copyleft obligations. Contact [support@devilabs.dev](mailto:support@devilabs.dev?subject=CloudSlash%20Commercial%20License). |

Copyright 2024-2026 CloudSlash Contributors. Maintained by DeviLabs.
