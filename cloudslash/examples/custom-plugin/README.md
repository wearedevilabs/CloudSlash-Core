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

1. Build the plugin binary:
   ```bash
   go build -o ~/.cloudslash/plugins/cloudslash-plugin-custom ./examples/custom-plugin
   ```
2. Copy `manifest.yaml` alongside the binary:
   ```bash
   cp ./examples/custom-plugin/manifest.yaml ~/.cloudslash/plugins/
   ```
3. Test your plugin:
   ```bash
   cloudslash scan --provider customcloud --region us-central
   ```
