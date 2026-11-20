<div align="center">

<img src="assets/cloudslash-mark-on-dark.png" alt="CloudSlash" width="76" height="76" />

# CloudSlash

**Provider-agnostic infrastructure graph, policy, and remediation engine.**

[![Core License: AGPLv3](https://img.shields.io/badge/core-AGPLv3-blue?style=flat-square)](LICENSE)
[![SDK License: Apache 2.0](https://img.shields.io/badge/sdk-Apache%202.0-green?style=flat-square)](sdk/LICENSE)

</div>

---

CloudSlash discovers resources and dependencies across **any system** — cloud providers, Kubernetes clusters, databases, bare-metal Linux servers, CI pipelines, or internal services — and compiles deterministic, reversible remediation plans.

The core binary has **zero cloud-vendor SDK dependencies**. Every target system is accessed through isolated, out-of-process gRPC plugins built against the Apache-2.0 [Plugin SDK](sdk). Scans, policy checks, and the interactive terminal UI run locally on your machine by default.

## Interactive Terminal UI (`cs tui`)

<div align="center">
  <img src="assets/tui-overview.png" alt="CloudSlash Terminal UI — Overview" width="900" />
</div>

The terminal UI provides seven focused views over your local infrastructure graph:

| Tab | View | Purpose |
|:---:|:---|:---|
| `1` | **Overview** | Inventory totals, monthly spend & waste summary, carbon footprint, and quick health checks |
| `2` | **Resources** | Searchable resource tree with split-pane inspector for properties, tags, and policy verdicts |
| `3` | **Waste** | Ranked idle/orphaned findings with single-key staging into a local remediation plan |
| `4` | **Carbon** | ISO/IEC 21031 Software Carbon Intensity estimates by region and resource |
| `5` | **Topology** | Real dependency edges and Dinic min-cut egress analysis across zones and accounts |
| `6` | **Plans** | Local remediation plans, Horizon signed plan handoffs (with assignees), and local audit ledger (`~/.cloudslash/audit`) |
| `7` | **Plugins** | Installed plugin inventory, runtime health, and developer scaffolding |

### Key Bindings

- `1`–`7` switch views · `/` search · `s` cycle sort · `Tab` toggle inspector focus
- `r` run a fresh live scan · `D` toggle demo dataset
- `p` build local plan · `v` dry-run preflight · `e` execute local remediation · `w` save plan JSON
- `S` sync snapshot to Horizon · `f` fetch signed plans from Horizon · `R` dry-run review selected Horizon plan

## Quickstart

### Installation

```bash
# Build from source (Go 1.25+)
git clone https://github.com/wearedevilabs/CloudSlash-Core.git
cd CloudSlash-Core/cloudslash
make build-core

# Or install directly with Go
go install github.com/DrSkyle/cloudslash/v2/cmd/cloudslash-cli@latest
```

### Run a local scan

```bash
# Initialize ~/.cloudslash config and local store
cs init

# Check environment and installed plugins
cs doctor

# Run a live read-only scan across installed plugins
cs scan

# Output findings as JSON or SARIF for CI gates
cs scan --format=json
cs scan --format=sarif --fail-on=high

# Launch the interactive TUI (or explore with sample data via --demo)
cs tui
cs tui --demo
```

### Plan & Remediate

```bash
# Preview a local plan without changing infrastructure
cs remediate --file plan.json --dry-run

# Apply a local plan (asks for confirmation; logs to ~/.cloudslash/audit)
cs remediate --file plan.json

# Preview or execute a signed Horizon plan handoff
cs remediate --plan-id <plan-id> --dry-run
cs remediate --plan-id <plan-id>

# Roll back an executed plan where supported
cs revert <plan-id>
```

## Authoring a Plugin

Plugins link only against the Apache-2.0 SDK (`github.com/DrSkyle/cloudslash-plugin-sdk v1.0.0`) and communicate with Core over gRPC.

```bash
# Scaffold a compiling Go plugin with both Provider and Remediator registered
cs plugin create my-collector
cd cloudslash-plugin-my-collector

# Build and install into ~/.cloudslash/plugins/my-collector/
cs plugin dev

# Test against Core immediately
cs scan --allow-unsigned --format=json
```

Prefer Python, Bash, or Node.js? Use the script plugin runtime in [`../plugins/cloudslash-plugin-script`](../plugins/cloudslash-plugin-script) or [`cloudslash-plugins`](https://github.com/wearedevilabs/cloudslash-plugins) to emit resource JSON over stdout without writing Go.

## Core Architecture

- **Universal Graph Store (`pkg/graph/`)**: Embedded BadgerDB graph store keyed by canonical CRNs (`crn:devi:<source>:<scope>:<service>:<type>:<account>:<id>`), Patricia CIDR indexing, and topological queries.
- **CEL Policy Engine (`pkg/engine/policy/`)**: Evaluates Common Expression Language rules over plugin-reported properties with hot-reload support.
- **S.A.U. Plan Executor (`pkg/engine/sau/`)**: Deterministic plan compilation, Ed25519 signature verification, exclusive local execution journaling (`~/.cloudslash/planexec`), and rollback orchestration.
- **Optional Horizon Sync (`pkg/ops/`)**: Connect to [app.cloudslash.dev](https://app.cloudslash.dev) (`cs login` / `cs sync`) for shared organization dashboards, blast-radius review, and signed plan handoffs across teammates.

## Licensing

| Component | License | Scope |
| :--- | :--- | :--- |
| **Core Engine, CLI, TUI (`cmd/`, `pkg/`)** | [AGPL-3.0](LICENSE) | Open-source copyleft |
| **Plugin SDK (`sdk/`)** | [Apache-2.0](sdk/LICENSE) | Permissive license for open or proprietary plugins |
| **Commercial Exemption** | Commercial | Contact [support@devilabs.dev](mailto:support@devilabs.dev?subject=CloudSlash%20Commercial%20License) |

See [LICENSING.md](LICENSING.md), [CONTRIBUTING.md](CONTRIBUTING.md), and [../SECURITY.md](../SECURITY.md).
