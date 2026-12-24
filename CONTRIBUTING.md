# Contributing to CloudSlash Core

Thank you for contributing to CloudSlash.

## Architecture Boundary

CloudSlash Core is **strictly provider-agnostic**:

- Core (`cloudslash/cmd/`, `cloudslash/pkg/`) must not import cloud-provider SDKs or hardcode vendor-specific resource types (`TestProviderFreeImports` enforces this).
- Provider discovery, cost enrichment, and remediation live in standalone Apache-2.0 plugins built on `cloudslash/sdk`.
- Optional storage backends live in separate companion modules (for example, `cloudslash/backend-aws/`).

## Local Development

**Prerequisites**: Go 1.25+ (`libseccomp-dev` on Linux)

```bash
git clone https://github.com/wearedevilabs/CloudSlash-Core.git
cd CloudSlash-Core/cloudslash

# Build and verify all packages
go build ./... && go test ./...

# Build CLI binaries (bin/cloudslash and bin/cs)
make build-core

# Static checks
go vet ./...
```

To verify the SDK or a plugin module, run `go build ./... && go test ./...` inside that module directory (`cloudslash/sdk` or `plugins/<name>`).

If you are developing a plugin, use `cs plugin create <name>` and `cs plugin dev` to build and test against your local Core binary.

## Pull Requests

1. Fork the repository and create a topic branch (`git checkout -b feat/my-change`).
2. Keep changes focused and include tests for new behavior or bug fixes.
3. Run `go fmt ./...`, `go vet ./...`, and `go build ./... && go test ./...` in each affected module (`cd cloudslash && go build ./... && go test ./...`).
4. Check `.github/PULL_REQUEST_TEMPLATE.md` and explain the motivation, verification steps, and any known gaps in your PR description.

See [GOVERNANCE.md](GOVERNANCE.md) for maintainer roles, review SLAs, and plugin lifecycle tiers, and [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) for community expectations.

## Coding Standards

- Wrap errors with context (`fmt.Errorf("...: %w", err)`). Avoid silent failures.
- Keep read-only paths strictly read-only; mutations must stay behind explicit remediation confirmation and preflight checks.
- Keep comments concise and technical, explaining non-obvious invariants rather than restating code.

## Licensing

- Contributions to `cloudslash/` (outside `sdk/`) are licensed under **AGPL-3.0-or-later**.
- Contributions to `cloudslash/sdk/` and `plugins/` are licensed under **Apache-2.0**.

See [cloudslash/LICENSING.md](cloudslash/LICENSING.md) for details.
