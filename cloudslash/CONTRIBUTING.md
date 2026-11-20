# Contributing to CloudSlash Core

Thank you for contributing to CloudSlash.

## Architecture Boundary

CloudSlash Core is **strictly provider-agnostic**:

- Core (`cmd/`, `pkg/`) must not import cloud-provider SDKs or hardcode vendor-specific resource types.
- Provider discovery, cost enrichment, and remediation live in standalone Apache-2.0 plugins built on `cloudslash/sdk`.
- Optional storage backends live in separate companion modules (for example, `backend-aws/`).

## Local Development

**Prerequisites**: Go 1.25+

```bash
git clone https://github.com/wearedevilabs/CloudSlash-Core.git
cd CloudSlash-Core/cloudslash

# Build CLI
make build-core

# Run tests and static checks
go test ./...
go vet ./...
```

If you are developing a plugin, use `cs plugin create <name>` and `cs plugin dev` to build and test against your local Core binary.

## Pull Requests

1. Fork the repository and create a topic branch (`git checkout -b feat/my-change`).
2. Keep changes focused and include tests for new behavior or bug fixes.
3. Run `go fmt ./...`, `go vet ./...`, and `go test ./...` before opening your PR.
4. Explain the motivation and any verification steps in the PR description.

## Coding Standards

- Wrap errors with context (`fmt.Errorf("...: %w", err)`). Avoid silent failures.
- Keep read-only paths strictly read-only; mutations must stay behind explicit remediation confirmation and preflight checks.
- Keep comments concise and technical, explaining non-obvious invariants rather than restating code.

## Licensing

- Contributions to `cloudslash/` (outside `sdk/`) are licensed under **AGPL-3.0-or-later**.
- Contributions to `cloudslash/sdk/` and `plugins/` are licensed under **Apache-2.0**.

See [LICENSING.md](LICENSING.md) for details.
