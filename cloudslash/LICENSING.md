# CloudSlash Licensing

CloudSlash is an open-source project with a clear boundary between the core engine and extension plugins:

## Summary

| Component | Path | License | Description |
| :--- | :--- | :--- | :--- |
| **Core Engine** | `cmd/cloudslash-cli/`, `cmd/cloudslash-core-worker/`, `cmd/cloudslash-policy-author/`, `pkg/` | AGPL-3.0-or-later | The core CloudSlash scanner, TUI, BadgerDB storage, and CEL policy engine. |
| **Plugin SDK** | `sdk/` | Apache-2.0 | Protocol definitions, gRPC contracts, CRN parser, and plugin manifest validation. |
| **Provider Plugins** | `plugins/` (sibling repositories) | Apache-2.0 | Reference provider plugins linking only against the Apache-2.0 SDK. |

The root `LICENSE` file contains the full text of the GNU Affero General Public License v3.0 (AGPL-3.0). That license governs the core engine and any file not explicitly marked with a different license.

---

## Core Engine (AGPL-3.0-or-later)

The core engine includes:

- The CloudSlash CLI and 6-mode TUI (`cmd/cloudslash-cli/`)
- The sovereign core policy & snapshot evaluation worker (`cmd/cloudslash-core-worker/`)
- The policy authoring and validation CLI (`cmd/cloudslash-policy-author/`)
- All engine packages under `pkg/`: `agent`, `auth`, `config`, `core`, `engine`, `graph`, `ops`, `permissions`, `pluginpackage`, `registry`, `telemetry`, `trend`, `tui`, `version`, `worker`.

Files in these areas carry the SPDX header:

```
// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors
```

The core is a network-facing visibility and governance engine. If you run a modified version of the core to provide a network service, the AGPL requires you to make the corresponding source code available to users of that service.

---

## Plugin SDK (Apache-2.0)

The SDK lives in the Go module `github.com/DrSkyle/cloudslash-plugin-sdk`, located at `./sdk`. It contains the protocol buffers, generated gRPC stubs, CRN v2 wire grammar parser, and shared Go interfaces that define how plugins talk to the core. The SDK has zero dependencies on AGPL core code.

Third-party plugins depend on the SDK directly:

```bash
go get github.com/DrSkyle/cloudslash-plugin-sdk@latest
```

SDK files carry the SPDX header:

```
// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors
```

A full copy of the Apache License 2.0 is provided in `sdk/LICENSE`.

---

## Provider Plugins (Apache-2.0)

Official provider plugins (PostgreSQL, Kubernetes, AWS, GCP, Azure, Linode, Git, Linux) live in the `plugins/` directory and build as independent standalone binaries. They communicate with the CloudSlash core exclusively over standard gRPC streams via HashiCorp `go-plugin`.

Because plugins link only against the Apache-2.0 SDK and communicate via network/process boundaries, authors can distribute open-source or proprietary plugins without copyleft obligations on their plugin code.

---

## Third-Party Dependencies

CloudSlash depends on open-source Go packages documented in `go.mod` and `go.sum`. The only copyleft-family dependencies are MPL-2.0 packages from HashiCorp (`go-plugin`, `go-hclog`, `hcl/v2`, `yamux`), which are explicitly compatible with AGPL-3.0 under MPL-2.0 section 3.3.

---

## Commercial Licensing

For commercial exemptions or enterprise deployments that require embedding CloudSlash without AGPL-3.0 copyleft obligations, contact:
[support@devilabs.dev](mailto:support@devilabs.dev?subject=CloudSlash%20Commercial%20License)

---

Copyright 2024-2026 CloudSlash Contributors. Maintained by DeviLabs.
