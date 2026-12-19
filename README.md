<div align="center">

<img src="assets/cloudslash-mark-on-dark.png" alt="CloudSlash Horizon" width="76" height="76" />

# CloudSlash Horizon

**Find unused cloud resources, see exactly what depends on them, and delete them with an undo button.**

Read-only by default. Runs on your machine. Your credentials never leave it.

[![Release](https://img.shields.io/github/v/release/wearedevilabs/CloudSlash-Core?style=flat-square&color=6E9BFF)](https://github.com/wearedevilabs/CloudSlash-Core/releases/latest)
[![Stars](https://img.shields.io/github/stars/wearedevilabs/CloudSlash-Core?style=flat-square&color=E5B567)](https://github.com/wearedevilabs/CloudSlash-Core/stargazers)
[![Core License: AGPLv3](https://img.shields.io/badge/core-AGPLv3-blue?style=flat-square)](cloudslash/LICENSE)
[![SDK License: Apache 2.0](https://img.shields.io/badge/sdk%20%26%20plugins-Apache%202.0-green?style=flat-square)](cloudslash/sdk/LICENSE)

[Website](https://cloudslash.dev) · [Docs](https://docs.cloudslash.dev) · [Plugin Registry](https://registry.cloudslash.dev) · [Web App](https://app.cloudslash.dev)

<br />

<img src="assets/tui-overview.png" alt="CloudSlash Horizon 7-Tab Charm v2 TUI Overview" width="900" />

</div>

---

<table>
  <tr>
    <td align="center" width="50%">
      <img src="assets/tui-resources.png" alt="Resources & Blast Radius Inspector" /><br />
      <sub><b>Tab 2 · Resources &amp; Blast Radius Inspector</b></sub>
    </td>
    <td align="center" width="50%">
      <img src="assets/tui-waste.png" alt="Waste Triage Multi-Select" /><br />
      <sub><b>Tab 3 · Waste Triage (Space Multi-Select)</b></sub>
    </td>
  </tr>
  <tr>
    <td align="center" width="50%">
      <img src="assets/tui-carbon.png" alt="ISO/IEC 21031 Carbon SCI" /><br />
      <sub><b>Tab 4 · Carbon (ISO/IEC 21031:2024 SCI)</b></sub>
    </td>
    <td align="center" width="50%">
      <img src="assets/tui-plugins.png" alt="Plugins & Strict Per-Plugin Env Sandbox" /><br />
      <sub><b>Tab 7 · Plugins, OS Keychain &amp; Env Sandbox</b></sub>
    </td>
  </tr>
</table>

## Why CloudSlash

Most "unused resource" tools hand you a list and leave the risky part to you. CloudSlash answers the two questions that stop people from cleaning up:

1. **What depends on this?** Every resource is placed in a local dependency graph, so you see the blast radius before you touch anything.
2. **Can I undo it?** Deletes are planned, previewed with a dry run, and captured as rollback state, so `cs revert` can restore what a plan removed.

```bash
brew install drskyle/tap/cloudslash
cs plugin install aws && cs scan   # read-only; finds idle resources and estimates monthly savings
cs tui --demo    # no cloud account needed: explore the interface on sample data
```

### What works today

| Platform | Status | Notes |
| :--- | :--- | :--- |
| AWS | **Stable** | Deepest coverage: discovery, cost estimates, dependency edges, reversible remediation |
| Kubernetes | Experimental | Read-only discovery |
| GCP, Azure, Linode, Postgres | Experimental | Read-only starter plugins, contributions welcome |
| Your own system | Plugin SDK | Write a plugin in Go, or in Python/Bash/Node with the [script runtime](plugins/cloudslash-plugin-script/README.md) |

Anything with resources and relationships can become a plugin: Kubernetes, GitHub, databases, SaaS accounts, internal APIs. Core stays free of provider SDKs; every platform runs as an isolated gRPC child process.

### Also included

CloudSlash is built on the same graph, so it also ships:

- **Local MCP server (`cs mcp`)** for read-only, blast-radius-aware access from AI coding agents, with no provider credentials sent to an LLM.
- **CEL policy engine (`cs policy`)** for guardrails evaluated on every scan.
- **Terminal cockpit (`cs tui`)** with resources, waste triage, carbon (ISO/IEC 21031 SCI), topology, plans and plugin management.
- **CI output (`cs scan --format=sarif`)** for pipelines.

```text
  AWS / GCP / GitHub / K8s / Postgres / Custom Internal APIs
                         │  (isolated gRPC plugins — Apache-2.0 SDK)
                         ▼
       ┌───────────────────────────────────────────────┐
       │         CloudSlash Core (SDK-Free Go)         │
       │  BadgerDB Graph · Dinic Min-Cut · cel-go      │
       │  ISO/IEC 21031 SCI · S.A.U. Plan Compiler     │
       └──────┬──────────────────┬────────────────┬────┘
              │                  │                │
              ▼                  ▼                ▼
       7-Tab TUI (`cs tui`)  AI MCP (`cs mcp`)  CI Gates (`cs scan --format=sarif`)
                             Claude · Cursor    GitHub Actions · Drift · Diff
```

## Install

### Homebrew (macOS & Linux — Recommended)

```bash
brew install drskyle/tap/cloudslash
```

### Universal Installer (macOS & Linux, SHA-256 verified)

```bash
curl -fsSL https://cloudslash.dev/install.sh | bash
```

### Windows (experimental)

Download `cloudslash_Windows_x86_64.zip` (or `arm64`) from the [latest release](https://github.com/wearedevilabs/CloudSlash-Core/releases/latest), unzip, and put `cloudslash.exe` on your `PATH`. Use Windows Terminal for the TUI. The Linux-only plugin sandbox (seccomp) and the OS keychain integration are not available on Windows; set credentials through environment variables.

### Build from source (Go 1.25+)

```bash
git clone https://github.com/wearedevilabs/CloudSlash-Core.git
cd CloudSlash-Core/cloudslash
make build-core
# produces bin/cloudslash and bin/cs
```

Upgrade anytime with `cs upgrade` (or `brew upgrade cloudslash`).

## Quickstart

Watch the [CloudSlash AWS demo on YouTube](https://youtu.be/J-7FGFS6YVE?si=kZ1HeLVA94TiOexC) to see how to find unused resources, check what depends on them, and roll back changes.

Explore the 7-tab terminal cockpit immediately offline with the 10,730-node synthetic graph:

```bash
cs tui --demo
```

Scan real infrastructure locally:

```bash
# 1. Initialize ~/.cloudslash config, local stores, and starter CEL policies
cs init

# 2. Install multi-platform provider plugins from the live registry (aws, gcp, github)
cs plugin install aws

# 3. Run a read-only scan + CEL policy evaluation
cs scan

# 4. Open the interactive 7-tab terminal cockpit (press 7 to browse/toggle plugins)
cs tui
```

## Built for the Era of AI: Local MCP Server (`cs mcp`)

Never paste provider credentials or API tokens into an AI prompt, or let an agent run blind destructive CLI commands. Connect Claude Code, Cursor, Windsurf, Antigravity, or Codex directly to your **local, read-only** CloudSlash graph over stdio MCP:

```bash
# Claude Code (one command)
claude mcp add cloudslash -- cs mcp

# Or print ready-to-paste JSON for Cursor, Windsurf, Antigravity & Claude Desktop
cs mcp config
```

```json
{
  "mcpServers": {
    "cloudslash": {
      "command": "cs",
      "args": ["mcp"]
    }
  }
}
```

| MCP Tool | What Your AI Agent Can Do (Read-Only & Safe) |
| :--- | :--- |
| `cloudslash_graph_summary` | Inspect total nodes, edges, providers, monthly spend, waste & active CEL rules |
| `cloudslash_query_resources` | Search/filter any node by provider, region, cost threshold, waste flag, or text |
| `cloudslash_blast_radius` | Compute direct edges + full transitive BFS blast radius before touching a CRN |
| `cloudslash_evaluate_cel` | Compile & run ad-hoc `cel-go` policy queries live against your graph |
| `cloudslash_compile_plan` | Compile a reviewable S.A.U. remediation plan JSON (human confirms via `cs remediate`) |
| `cloudslash_list_plugins` | Inspect installed plugins (active/inactive) and loaded policy packs |

Want to test `cs mcp` before connecting any live infrastructure? Run `cs mcp --demo`!

## Real CEL Policy Engine (`cs policy`)

Policies in `~/.cloudslash/policies/*.yaml` (plus installed packs and `--rules <file>`) compile through real **`cel-go`** and execute automatically on every `cs scan` and `cs tui` scan:

```bash
cs policy init                                      # Create starter CEL policy pack (~/.cloudslash/policies/default.yaml)
cs policy list                                      # List all active policy files & compiled CEL rules
cs policy validate ~/.cloudslash/policies/default.yaml
cs policy test ~/.cloudslash/policies/default.yaml --demo
```

Starter packs for `aws-waste`, `aws-modernization`, `cost-guardrails`, `dev-cleanup`, and `soc2-compliance` live in [`cloudslash-registry/policies/`](cloudslash-registry/policies).

## Reversible by Design: S.A.U. State Capsules & Rollback

Core stays 100% cloud-agnostic while coordinating with every provider plugin to make changes reversible — whether you need to undo one resource, an entire multi-resource plan, or recover from a mid-deployment failure:

```bash
# Apply a plan (automatically unwinds earlier steps in reverse LIFO order if a later step fails)
cs remediate --file plan.json

# List reversible S.A.U. State Capsules (~/.cloudslash/sau/capsules/)
cs revert

# Revert a single resource, an entire plan in LIFO order, or the latest intervention
cs revert <crn>
cs revert --plan <plan_id>
cs revert --last
```

Inside `cs tui`, open **Tab 6 (`Plans & Rollback`)** and press `h` to switch to **`[D] Rollback Capsules`** — press `u` to revert a single resource, `v` to revert an entire plan in reverse LIFO order, `l` to undo the last intervention, or `r` for a dry-run preflight check (also works safely in `cs tui --demo`).

## Build & Publish a Plugin in 60 Seconds (Human & AI-Ready)

Core speaks only generic CRNs (`crn:devi:<provider>:<region>:<service>:<kind>:<account>:<id>`), JSON properties, and graph edges. Run the interactive plugin creator — it scaffolds a compiling Go plugin, unit tests (`main_test.go`), a runnable starter option, and an **`AGENTS.md`** handbook so either you or your AI coding agent can implement `Scan()` for any platform immediately:

```bash
# Interactive wizard: scaffolds, optionally builds & installs, and opens in Cursor / VS Code / Finder
cs plugin create my-platform

# Or one-shot non-interactive with runnable starter + auto-install:
cs plugin create my-platform --yes --starter --install

# See your new plugin live in the 7-tab TUI:
cs tui --allow-unsigned

# Cross-compile all 4 OS/arch targets & publish a GitHub Release:
cd cloudslash-plugin-my-platform
cs plugin publish --version=v0.1.0
```

Anyone can install your published plugin peer-to-peer with `cs plugin install github:<you>/cloudslash-plugin-my-platform`.

## Repository Layout

| Path | Description | License |
| :--- | :--- | :--- |
| [`cloudslash/`](cloudslash/README.md) | Core engine, CLI (`cs`), 7-tab Charm v2 TUI, BadgerDB graph, `cel-go` policy mesh, local MCP server, S.A.U. executor | AGPL-3.0 |
| [`cloudslash/sdk/`](cloudslash/sdk) | Standalone gRPC protobuf contract, CRN parser, and plugin interfaces (`github.com/DrSkyle/cloudslash-plugin-sdk`) | Apache-2.0 |
| [`plugins/`](plugins/README.md) | Reference AWS plugin, starter plugins (`azure`, `gcp`, `k8s`, `Linode`, `postgres`), and script runtime | Apache-2.0 |
| [`cloudslash-registry/`](cloudslash-registry) | Compiled starter CEL policy packs (`aws-waste`, `cost-guardrails`, `soc2-compliance`, `dev-cleanup`, `aws-modernization`) | Apache-2.0 |

## Development & Releasing

```bash
cd cloudslash
go test ./...
make build-core

# Ship a new release (GitHub Releases + Homebrew tap):
make release VERSION=v2.3.5
```

If CloudSlash Horizon is useful to you or your team, consider giving the repo a **Star** — it helps other engineers discover local-first, open infrastructure tooling.

See [`cloudslash/README.md`](cloudslash/README.md), [`cloudslash/CONTRIBUTING.md`](cloudslash/CONTRIBUTING.md), [`cloudslash/LICENSING.md`](cloudslash/LICENSING.md), and [`SECURITY.md`](SECURITY.md).
