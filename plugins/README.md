# CloudSlash Plugins

Plugins are standalone, out-of-process binaries that speak gRPC to CloudSlash Core using the Apache-2.0 [Plugin SDK](../cloudslash/sdk).

Core has zero knowledge of any cloud vendor or platform — it only understands generic resources (`crn:devi:...`), properties, and graph edges. You can write a plugin for any system: cloud infrastructure, Kubernetes, databases, bare-metal Linux, CI pipelines, SaaS tools, or internal APIs.

## Plugins in This Directory

| Plugin | Status | Capabilities | Notes |
| :--- | :--- | :--- | :--- |
| [`cloudslash-plugin-aws`](./cloudslash-plugin-aws) | Reference implementation | Discovery, least-privilege IAM manifest, remediation | Complete example of both `Provider` and `Remediator` RPCs |
| [`cloudslash-plugin-azure`](./cloudslash-plugin-azure) | Starter (read-only) | Discovery | Community contributions welcome for remediation and additional services |
| [`cloudslash-plugin-gcp`](./cloudslash-plugin-gcp) | Starter (read-only) | Discovery | Community contributions welcome for remediation and additional services |
| [`cloudslash-plugin-k8s`](./cloudslash-plugin-k8s) | Starter (read-only) | Discovery | Community contributions welcome for remediation and additional workloads |
| [`cloudslash-plugin-linode`](./cloudslash-plugin-linode) | Starter (read-only) | Discovery | Community contributions welcome |
| [`cloudslash-plugin-postgres`](./cloudslash-plugin-postgres) | Scaffold | Discovery (template) | Minimal starter template |
| [`cloudslash-plugin-script`](./cloudslash-plugin-script) | Script runtime | Discovery | Write plugins in Python, Bash, or Node.js without compiling Go |

## Build Your Own Plugin

### Option 1: Go (Provider + Remediator)

```bash
# Scaffold a compiling Go plugin wired to the in-repo cloudslash-plugin-sdk via a local replace directive
cs plugin create my-platform
cd cloudslash-plugin-my-platform

# Build and install to ~/.cloudslash/plugins/my-platform/
cs plugin dev

# Run a local scan against your plugin
cs scan --allow-unsigned
```

### Option 2: Build an existing plugin from this directory

```bash
cd plugins/cloudslash-plugin-aws
cs plugin dev
```

For manual installation, place the compiled binary and its `plugin.json` manifest together inside `~/.cloudslash/plugins/<plugin-name>/`.

## License

All plugins and the Plugin SDK are licensed under **Apache-2.0**.
