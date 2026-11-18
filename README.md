<div align="center">

<img src="assets/cloudslash-mark-on-dark.png" alt="CloudSlash Mark" width="80" height="80" />

# CloudSlash Core

**The local-first visibility, governance, and waste-remediation engine.**

[![Core: AGPLv3](https://img.shields.io/badge/core_license-AGPLv3-blue?style=flat-square)](cloudslash/LICENSE)
[![SDK: Apache 2.0](https://img.shields.io/badge/sdk_license-Apache_2.0-green?style=flat-square)](cloudslash/sdk/LICENSE)

</div>

CloudSlash is a universal, system-agnostic visibility, governance, and waste-remediation engine. The core engine is strictly system-agnostic with zero cloud-SDK dependencies; target systems are scanned through isolated gRPC plugins.

See [cloudslash/README.md](cloudslash/README.md) for full documentation, TUI gallery, CLI reference, and plugin architecture.

## Layout

- `cloudslash/` — core Go engine, CLI, TUI, workers, and Apache-2.0 plugin SDK
- `plugins/` — first-party provider plugins (`aws`, `azure`, `gcp`, `k8s`, `Linode`, `postgres`, `script`)
- `cloudslash-registry/` — community policy packs and registry index

## Quickstart

```bash
git clone https://github.com/wearedevilabs/CloudSlash-Core.git
cd CloudSlash-Core/cloudslash
make build-core
./bin/cloudslash --help
```

## Licensing

- **Core Engine, CLI, TUI (`cloudslash/`)**: [AGPLv3](LICENSE) ([details](cloudslash/LICENSING.md))
- **Plugin SDK (`cloudslash/sdk/`) & First-Party Plugins (`plugins/`)**: [Apache 2.0](cloudslash/sdk/LICENSE)
