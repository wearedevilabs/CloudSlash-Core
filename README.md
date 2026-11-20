<div align="center">

<img src="assets/cloudslash-mark-on-dark.png" alt="CloudSlash" width="76" height="76" />

# CloudSlash Core

**Local-first, provider-agnostic infrastructure graph, policy, and remediation engine.**

[![Core License: AGPLv3](https://img.shields.io/badge/core-AGPLv3-blue?style=flat-square)](cloudslash/LICENSE)
[![SDK License: Apache 2.0](https://img.shields.io/badge/sdk%20%26%20plugins-Apache%202.0-green?style=flat-square)](cloudslash/sdk/LICENSE)

</div>

---

CloudSlash builds a local dependency graph of your infrastructure, evaluates cost and governance policies against it, and compiles deterministic, cryptographically signed remediation plans with rollback support.

The core engine has **zero cloud-vendor SDK dependencies**. Every target system — clouds, Kubernetes clusters, databases, Linux hosts, CI pipelines, or internal APIs — is connected through out-of-process gRPC plugins built on the Apache-2.0 [Plugin SDK](cloudslash/sdk). Everything runs locally by default with no external network calls unless you choose to sync to a team workspace.

## Quickstart

### Build from source

Requires Go 1.25+.

```bash
git clone https://github.com/wearedevilabs/CloudSlash-Core.git
cd CloudSlash-Core/cloudslash
make build-core
```

This produces `bin/cloudslash` and the shorthand symlink `bin/cs`.

### Scan and explore locally

```bash
# Initialize ~/.cloudslash config and local store
./bin/cs init

# Verify local environment and installed plugins
./bin/cs doctor

# Run a read-only scan across installed plugins
./bin/cs scan

# Launch the interactive 7-tab terminal UI (use --demo to explore sample data first)
./bin/cs tui --demo
```

## Build a Plugin in Minutes

Core only speaks generic resources (`crn:devi:...`), properties, and graph edges. You can connect any platform in Go or in any scripting language:

### Go plugin (gRPC Provider + Remediator)

```bash
# Scaffold a complete plugin project pinned to cloudslash-plugin-sdk v1.0.0
cs plugin create my-platform
cd cloudslash-plugin-my-platform

# Build and install into ~/.cloudslash/plugins/ for local development
cs plugin dev

# Scan with your plugin
cs scan --allow-unsigned
```

### Reference & community plugins

See [`plugins/`](plugins/README.md) (and the standalone [`cloudslash-plugins`](https://github.com/wearedevilabs/cloudslash-plugins) repository):

- **`cloudslash-plugin-aws`** — Full reference plugin (discovery, IAM least-privilege manifest, and real remediation).
- **`cloudslash-plugin-azure`**, **`cloudslash-plugin-gcp`**, **`cloudslash-plugin-k8s`**, **`cloudslash-plugin-Linode`** — Read-only discovery starters; contributions for remediation and deeper coverage are welcome.
- **`cloudslash-plugin-script`** — Script runtime for writing discovery plugins in Python, Bash, or Node.js without compiling Go.

## Repository Layout

| Path | Description | License |
| :--- | :--- | :--- |
| [`cloudslash/`](cloudslash/README.md) | Core engine, CLI (`cs`), 7-tab Bubble Tea TUI, BadgerDB graph store, CEL policy mesh, S.A.U. plan executor | AGPL-3.0 |
| [`cloudslash/sdk/`](cloudslash/sdk) | Standalone gRPC protobuf contract, CRN parser, and plugin interfaces (`github.com/DrSkyle/cloudslash-plugin-sdk`) | Apache-2.0 |
| [`plugins/`](plugins/README.md) | Reference AWS plugin, read-only starter plugins, and script plugin runtime | Apache-2.0 |
| [`cloudslash-registry/`](cloudslash-registry) | Starter CEL policy packs | Apache-2.0 |

## Development

```bash
cd cloudslash
go test ./...
go vet ./...
make build-core
```

See [`cloudslash/CONTRIBUTING.md`](cloudslash/CONTRIBUTING.md), [`cloudslash/LICENSING.md`](cloudslash/LICENSING.md), and [`SECURITY.md`](SECURITY.md).
