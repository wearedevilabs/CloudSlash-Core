# Changelog

All notable changes to CloudSlash will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Changed
- **v3.0 Pure Core** — `cloudslash/` core no longer imports any cloud SDK (AWS/Azure/GCP/K8s removed from the core module; import graph verified clean)
- Provider plugins moved to the repo-root `plugins/` directory; plugins now depend only on the Apache-2.0 SDK module (core reverse-dependency removed)
- AWS state/locks (S3 + DynamoDB) extracted into the `cloudslash/backend-aws` companion module behind core state interfaces
- `pkg/resources` consolidated into `pkg/resource`; plugin permission catalog moved to `sdk/shared/permissions`
- docs-site moved to repo root (builds docs.cloudslash.dev); legacy `.claude/gsd` tooling, `codemap.md` stubs, and stale scripts retired
- `cloudslash-saas` submodule registration repaired (`.gitmodules` restored)

### Added
- **Horizon SaaS Backend** — REST API at `/v1/*` endpoints with centralized audit trails and team collaboration
- **Plugin Marketplace** — Open publishing model like npm/terraform registry with GitHub sync job
  - Community-generated plugins via PR to cloudslash/register repository
  - Bayesian scoring algorithm and upvote system
  - One-click CLI integration for plugin installation
- **Background Sync Jobs** — Automatic plugin catalog refresh every 15 minutes
- **AI Copilot Integration** — DEVI MCP tool calling against live infrastructure graph
- **Registry Frontend** — Marketplace UI with component library and search/filtering

### Improved
- **Parallel Scanning Engine** — Improved rate-limit-safe concurrency using AIMD algorithm for AWS, GCP, Azure, and Kubernetes
- **Cross-Cloud Edge Detection** — Granular tracking of dependencies across multiple cloud providers
- **Plugin System** — Rate-limited worker pool with thread-safe concurrent scanning
- **Retry/Backoff** — Automatic retry with exponential backoff for failed API calls

### Documentation
- Added `cloudslash-saas/README.md` — SaaS deployment and usage guide
- Added `cloudslash-saas/apps/web/README.md` — Web UI development documentation
- Added comprehensive CHANGELOG.md for both core and SaaS components
- Documented 15+ environment variables in `.env.example` with clear descriptions

### Security
- Improved sandboxing for plugin execution (seccomp-BPF)
- Enhanced webhook HMAC validation for SaaS integration
- AES-256-GCM encryption for all stored resources
- Better input validation for plugin submissions

## [2.2.0] - 2026-09-08

### Added
- Parallel region scanning feature with configurable parallelism flags
- Multi-provider loading with shared dependency graph
- Community plugin marketplace with GitHub sync
- AI copilot (DEVI) using MCP tool calling against live graph
- Web dashboard for CloudSlash CLI backend

### Changed
- CLI flags added: `--parallelism`, `--dry-run`, `--cleanup-mode`
- Improved rate limiting across all providers
- Plugin router with Bayesian scoring algorithm

### Fixed
- Bug in cross-cloud edge direction detection
- Race condition in plugin loading
- Invalid cleanup action reports

## [2.1.0] - 2025-XX-XX

### Added
- s.a.u (Sequential Atomic Unwind) enforcement engine
- PolicyMesh CEL governance with hot-reload
- OSTOR (Observation and Storage) ledger system
- Reversibility Calculus for blast radius verification
- Webhooks for scan results

### Changed
- Migration from libp2p-based orchestration to HTTP + WebSocket
- Improved error reporting and logging
- Added localization (i18n) for dashboard UI

### Fixed
- Memory leak in long-running daemon
- Inconsistent cost attribution across providers
- Rollback failures under resource lock contention

## [2.0.0] - 2025-XX-XX

### Added
- New unified graph engine (DEVI)
- Three interfaces: CLI, TUI, and Web UI
- Plugin SDK with gRPC protobuf definitions
- 19+ built-in heuristics
- State machine for scan lifecycle

### Changed
- Breaking change: Moved architecture from serial to parallel scanning
- Updated dependency graph implementation
- Migration path from v1.x to v2.x

### Fixed
- Memory and timeout issues in large account scans
- Inconsistent policy evaluation ordering

## [1.0.0] - 2024-XX-XX

### Added
- Initial CloudSlash platform
- Basic scanning and remediation
- Simple CLI interface
- Plugin registry
- TUI interaction

---

## Migration Guides

### v1.x → v2.x Migration

**Breaking Changes:**
- CLI command structure changed: `cs` → `cloudslash`
- New global flags: `--parallelism`, `--dry-run`
- Docker image naming updated: `cloudslash/cli` → `cloudslash/cli:latest`

**Upgrade Steps:**
```bash
# Update CLI binary
curl -fsSL https://cloudslash.dev/install.sh | bash

# Run upgrade command
cloudslash upgrade

# Verify installation
cloudslash doctor
```

Plugin developers must update to new gRPC protobuf definitions in `sdk/shared/`.

### v2.2 → v3.x Roadmap

- **Planned v3.0**: End-to-end encryption for SaaS data at rest
- **Planned v3.1**: Enhanced Sieve sorting algorithm with ML-based cost prediction
- **Planned v3.2**: Full-scaling with lightweight persistent storage

---

## Credits

CloudSlash is an open-source project powered by community contributions:
- Core Engine: AGPLv3 licensed
- Plugin SDK: Apache 2.0 licensed
- Horizon SaaS: Proprietary commercial layer

See [LICENSING.md](LICENSING.md) for detailed licensing information.

See [CONTRIBUTING.md](CONTRIBUTING.md) for contribution guidelines.

See [docs.cloudslash.dev](https://docs.cloudslash.dev) for full documentation.

---

**Go check out our [Open Collective](https://opencollective.com/cloudslash) to support ongoing development!**
