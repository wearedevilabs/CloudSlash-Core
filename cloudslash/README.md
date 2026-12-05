<div align="center">

<img src="assets/cloudslash-mark-on-dark.png" alt="CloudSlash Horizon" width="76" height="76" />

# CloudSlash Horizon — Core CLI & Terminal Cockpit

**SDK-free, local-first infrastructure graph, blast-radius topology, CEL policy mesh, cost/carbon intelligence, and Safe Autonomous Unwind (S.A.U.) engine.**

[![Release](https://img.shields.io/github/v/release/wearedevilabs/CloudSlash-Core?style=flat-square&color=6E9BFF)](https://github.com/wearedevilabs/CloudSlash-Core/releases/latest)
[![Core License: AGPLv3](https://img.shields.io/badge/core-AGPLv3-blue?style=flat-square)](LICENSE)
[![SDK License: Apache 2.0](https://img.shields.io/badge/sdk-Apache%202.0-green?style=flat-square)](sdk/LICENSE)

[Website](https://cloudslash.dev) · [Docs](https://docs.cloudslash.dev) · [Plugin Registry](https://registry.cloudslash.dev) · [Horizon App](https://app.cloudslash.dev)

</div>

---

## Install

```bash
# Homebrew (macOS & Linux — installs `cloudslash` and `cs`)
brew install drskyle/tap/cloudslash

# Or universal curl installer (SHA-256 verified)
curl -fsSL https://cloudslash.dev/install.sh | bash

# Or build from source (Go 1.25+)
make build-core
```

Upgrade anytime with `cs upgrade` or `brew upgrade cloudslash`.

## The 7-Mode Terminal Cockpit (`cs tui`)

Built on **Bubble Tea v2** and **Lip Gloss v2** with adaptive light/dark detection, `NO_COLOR` support, `--ascii` 1-cell glyph mode, responsive breakpoints (`80×24` splits up to `160×48+` monitors), full mouse + wheel support, and hermetic TTY/log isolation (`~/.cloudslash/logs/tui.log`).

```bash
cs tui --demo          # Explore immediately with sample multi-cloud data
cs tui                 # Run against your local installed plugins
cs tui --ascii         # Pure 1-cell ASCII glyphs for legacy terminals
```

| Mode | View | What It Does |
| :---: | :--- | :--- |
| `1` | **Overview** | Borderless 4-column Metric Ribbon, live Provider → Service → Resource tree, Provider Allocation bars, Top Waste Drivers, and Remediation/Audit pulse |
| `2` | **Resources** | Master-Detail Explorer with unbroken CRNs, 4-strata FinOps/Carbon/Blast-Radius Inspector, BadgerDB edge safety, and `[1]`–`[9]` actions |
| `3` | **Waste** | High-velocity triage workbench with `/` live filter, clickable action facets (`DELETE` / `SHRINK` / `RECLAIM` / `BLOCK`), `g` grouping, `[b]` Autonomous S.A.U. Batch, and 6-row Contextual Preview Drawer |
| `4` | **Carbon** | ISO/IEC 21031:2024 Software Carbon Intensity (`SCI = (O + M) / R`) ranking with 10-cell grid intensity gauges and SCI Transparency Drawer |
| `5` | **Topology** | Cross-scope network segments, `Enter` BadgerDB Link Drill-Down pane, and `e` Interactive Egress & Transfer Calculator |
| `6` | **Plans** | Segmented Cockpit (`[A] Local Staged \| [B] Horizon Handoffs \| [C] Audit Ledger`) with Ed25519 verification, S.A.U. preflight, and 1-row Ambient Pulse Bar |
| `7` | **Plugins** | `[A] Installed \| [B] Live Registry` (`registry.cloudslash.dev`), one-key `Space`/`Enter` Active↔Inactive toggle or install, `o` update checks, `u` upgrades, and `l` stderr log ring buffer |

### Key Bindings (Case-Insensitive)

All single-letter commands work identically in lowercase and uppercase:

- **Modes & Panes:** `1`–`7` (or `[` / `]`) switch modes · `Tab` switches panes *inside* the current mode · `h` switches sections (`[A]`/`[B]`/`[C]`) in Plans & Plugins
- **Navigation & Triage:** `j`/`k` (or mouse wheel) move · `Space` fold/expand · `Enter` inspect/drill-down · `/` live filter · `s` sort (or sync in Mode 6) · `g` group findings (Mode 3)
- **Remediation (S.A.U.):** `a` stage action · `b` **Let CloudSlash Decide** (compile & execute all unblocked waste in one guarded batch) · `p` build local plan · `r` dry-run (Mode 6) or rescan · `x` apply plan (Mode 6) / export CSV (Mode 3) / uninstall plugin (Mode 7)
- **Overlays & System:** `:` or `Ctrl+P` Command Palette · `?` Contextual Help · `d` or `m` toggle Demo/Live · `Esc` step back · `q` or `Ctrl+C` quit

## CLI Workflows

### Local Scan & CI Gates

```bash
cs init                                    # Initialize ~/.cloudslash
cs doctor                                  # Verify config, BadgerDB, and plugins
cs scan                                    # Read-only scan across installed plugins
cs scan --format=json                      # Machine-readable JSON graph & findings
cs scan --format=sarif --fail-on=high      # SARIF output for GitHub Code Scanning / CI
```

### Safe Autonomous Unwind (S.A.U.) Remediation

```bash
# Dry-run preflight (zero cloud mutations)
cs remediate --file plan.json --dry-run

# Execute a local plan (requires confirmation; appends to ~/.cloudslash/audit)
cs remediate --file plan.json

# Dry-run or execute an Ed25519-signed Horizon plan handoff
cs remediate --plan-id <plan-id> --dry-run
cs remediate --plan-id <plan-id>

# Review recent destructive interventions from the audit ledger for reversal
cs revert
```

### CEL Policy Engine

Policies in `~/.cloudslash/policies/*.yaml` (plus installed policy packs and `--rules <file>`) are automatically compiled and evaluated by `cel-go` on every `cs scan` and `cs tui` scan:

```bash
cs policy init                             # Create starter CEL policy pack (~/.cloudslash/policies/default.yaml)
cs policy list                             # List all active policy files and compiled CEL rules
cs policy validate rules.yaml              # Compile & type-check CEL expressions
cs policy test rules.yaml                  # Dry-run compiled CEL rules against latest scan snapshot
cs policy test rules.yaml --demo           # Dry-run compiled CEL rules against 10,730-node synthetic graph
```

### Plugins & Live Registry

```bash
cs plugin search                           # Browse live registry.cloudslash.dev catalog
cs plugin install gcp                      # Download, SHA-256 verify, and install
cs plugin list                             # Show installed plugins
cs plugin update                           # Check and update installed plugins

# Author & publish your own plugin (interactive wizard + AGENTS.md + main_test.go)
cs plugin create my-collector
cd cloudslash-plugin-my-collector
cs plugin dev                              # Runs go mod tidy, builds, installs locally
cs tui --allow-unsigned                    # Inspect your plugin live in the TUI
cs plugin publish --version=v0.1.0         # Cross-compile all 4 platforms & publish GitHub Release
```

## Architecture

- **Universal Graph Store (`pkg/graph/`)**: Embedded BadgerDB store keyed by Canonical Resource Names (`crn:devi:<source>:<scope>:<service>:<type>:<account>:<id>`), Patricia CIDR index, and blast-radius edge traversal.
- **CEL Policy Engine (`pkg/engine/policy/`)**: Evaluates Common Expression Language rules over plugin properties with hot-reload support.
- **S.A.U. Plan Executor (`pkg/engine/sau/`)**: Deterministic plan compilation, Ed25519 verification, append-only SHA-256 audit log (`~/.cloudslash/audit`), and rollback orchestration.
- **Optional Horizon Sync (`pkg/ops/`)**: Connect to [app.cloudslash.dev](https://app.cloudslash.dev) (`cs login` / `cs sync`) for team dashboards and signed plan handoffs — completely free and open.

## Licensing

| Component | License |
| :--- | :--- |
| **Core Engine, CLI, TUI (`cmd/`, `pkg/`)** | [AGPL-3.0](LICENSE) |
| **Plugin SDK (`sdk/`)** | [Apache-2.0](sdk/LICENSE) |

See [LICENSING.md](LICENSING.md), [CONTRIBUTING.md](CONTRIBUTING.md), and [../SECURITY.md](../SECURITY.md).
