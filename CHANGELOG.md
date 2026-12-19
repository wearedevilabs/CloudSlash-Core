# Changelog

All notable changes to CloudSlash Core are documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Removed
- **Synthetic demo and mock modes**: removed the fake-data generator, `--mock`, `cs tui --demo`, `cs policy test --demo`, `cs mcp --demo` and the TUI demo sandbox. Every finding now comes from a real scan.

### Fixed
- Findings are now graded by the severity their policy rule declares. They were graded only by the resource's risk score, so a `severity: critical` rule printed as `info` and `--fail-on=critical` never failed on it.

### Added
- **Plugin detail panes and action menus in the TUI**: selecting a resource starts the plugin that owns it and shows that plugin's own pane and its declared actions (previously nothing registered a renderer, so the pane always said no renderer). The action menu lists the plugin's actions instead of a fixed Stop/Start/Delete. `RenderDetailRequest` gains a `properties` map so a plugin can build its pane from scan data without calling the cloud.
- Read-only form fields in plugin panes now show their label and value (they were rendered as `<readonly>`).
- **SDK `v1.1.0-beta.1`**: first-party plugins and `cs plugin create` output now depend on the published SDK tag instead of a local path.
- **Plugin conformance kit and scan helpers (SDK)**: `shared/plugintest` checks honest metadata, no fake quarantine or reversibility success, preflight rules and a well-formed, cancellable scan stream; every first-party plugin and the `cs plugin create` output run it. `shared/scankit` provides bounded, awaited background enrichment and batched streaming. `scripts/release-sdk.sh` prepares a tagged SDK release (dry run by default).
- **TUI plugin focus**: with more than one plugin loaded, `Shift+P` cycles the focused plugin (all, then each plugin) across Overview, Resources, Waste and Carbon. The header shows the focus and any plugin that failed in the last scan, the action menu names the plugin that runs the action, and the waste table keeps the owner visible on narrow terminals.
- **Generic plugin settings**: plugins declare scan settings in their manifest (`settings:` with key, optional env variable, required flag). Users pass them with `--set <plugin>.<key>=<value>` (for example `--set aws.profile=sandbox`); Core validates them against the manifest, sends them in the scan config and exports declared env variables to the plugin process. `--project-id` and `--subscription-id` are deprecated aliases, and the hard-coded provider keys are gone from the engine.
- **Real preflight**: Core calls each plugin's `PreflightCheck` before scanning and skips a plugin whose credentials fail, reporting the plugin's own guidance. Plugins that do not implement it are assumed ready. The AWS plugin implements it with a read-only `sts:GetCallerIdentity`.
- **7-Tab Terminal UI (`cs tui`)**: Overview, Resources & Inspector, Waste, Carbon Intensity (SCI), Dinic Min-Cut Topology, Plans & Local Audit Ledger, and Plugin Manager.
- **Live scans in TUI**: Runs live, read-only plugin scans with `[r]` in-place rescan.
- **Horizon Sync & Signed Plan Handoff**: Sync local snapshots (`cs sync` / `[S]`), fetch signed plans (`[f]`), preview dry-runs (`[R]`), and execute v2 signed plans via `planexec` with local execution journaling (`~/.cloudslash/planexec`) and tamper-evident audit logging (`~/.cloudslash/audit`).
- **Complete Plugin Scaffolder (`cs plugin create`)**: Scaffolds compiling Go plugins wired to the in-repo `github.com/DrSkyle/cloudslash-plugin-sdk` through a local `replace` directive with both `Provider` and `Remediator` registered, plus hyphenated-name support and `cs plugin dev` local installation.
- **Script Plugin Runtime**: Run discovery plugins written in Python, Bash, or Node.js via `plugins/cloudslash-plugin-script`.

### Changed
- **Strictly Provider-Agnostic Core**: Core engine (`cloudslash/`) carries zero cloud-provider SDK dependencies. Provider implementations live exclusively in out-of-process Apache-2.0 plugins under `plugins/`.
- **Optional AWS Storage Backend**: S3/DynamoDB storage adapters moved into the standalone `cloudslash/backend-aws` companion module behind core interfaces.
- **Property-Driven Policy & TUI Checks**: Compliance, residency, provider validation, and topology views rely strictly on plugin-emitted properties and generic CRNs rather than hardcoded vendor logic.

### Security
- Out-of-process gRPC plugin isolation with seccomp-BPF sandboxing support on Linux.
- Ed25519 signature verification and digest binding for executable remediation plans.
- Tamper-evident local audit ledger for remediation actions.

## [2.2.0] - 2026-09-08

### Added
- Parallel scanning engine with AIMD concurrency control.
- Multi-provider graph linking across CRNs.
- CEL policy mesh with hot-reload and O(1) indexed lookups.
- S.A.U. (Sequential Atomic Unwind) deterministic planning and rollback (`cs revert`).
- CI/CD output formats (JSON, SARIF 2.1.0) with severity and cost thresholds.

---

See [`cloudslash/LICENSING.md`](cloudslash/LICENSING.md) for license boundaries and [`cloudslash/CONTRIBUTING.md`](cloudslash/CONTRIBUTING.md) for contribution guidelines.
