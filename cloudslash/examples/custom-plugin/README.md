# Custom Provider Plugin Example

This example demonstrates how to build a custom cloud provider plugin for CloudSlash using the CloudSlash Plugin SDK and HashiCorp `go-plugin` gRPC RPC framework.

## Plugin Overview

CloudSlash plugins run as independent out-of-process binaries that communicate with the core CLI/daemon over local gRPC Unix sockets or named pipes.

### Key RPC Methods:
- **`Handshake`**: Negotiates protocol compatibility and plugin version.
- **`PreflightCheck`**: Validates credentials and network connectivity before starting a heavy scan.
- **`Scan`**: Streams discovered infrastructure nodes (`*pb.Node`) to the engine.
- **`ApplyQuarantine`**: Reversibly quarantines waste resources (e.g. tagging or pausing compute).
- **`CheckReversibility`**: Returns mathematical/operational proof of action reversibility before applying changes.

## Building and Registering

1. Build and install into a per-plugin directory under `~/.cloudslash/plugins/`:
   ```bash
   mkdir -p ~/.cloudslash/plugins/custom
   go build -o ~/.cloudslash/plugins/custom/cloudslash-plugin-custom ./examples/custom-plugin
   cp ./examples/custom-plugin/manifest.yaml ~/.cloudslash/plugins/custom/
   ```
   Or scaffold a new plugin with `cs plugin create my-plugin` and run `cs plugin dev` to compile and install automatically.
2. Test your plugin:
   ```bash
   cs scan --allow-unsigned
   ```
