# Security Policy

## Safety Guarantees

- **Read-only by default**: `cs scan` and `cs tui` only invoke read-only discovery RPCs on installed plugins.
- **Explicit mutation boundary**: Remediation only runs when explicitly triggered (`cs remediate`) after preflight dry-run checks and user confirmation, and only through plugins that register the `Remediator` service.
- **Signed plans**: Remote plan handoffs are verified with Ed25519 signatures and bound to immutable snapshot and analysis digests before execution.
- **Process isolation**: Plugins run out of process over gRPC rather than inside the core engine process.

## Reporting a Vulnerability

If you discover a security vulnerability in CloudSlash, please **do not** open a public GitHub issue.

Instead, report it privately by emailing **support@devilabs.dev** (or using GitHub Private Vulnerability Reporting if enabled on the repository) with:

- A description of the vulnerability and its potential impact
- Steps to reproduce or a minimal proof of concept
- Any affected versions or plugins

We will acknowledge receipt and work with you to validate and patch the issue before public disclosure.
