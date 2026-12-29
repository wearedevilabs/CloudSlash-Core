# Plugin SDK: current layout and consolidation plan

## Current state

- The canonical SDK source is `cloudslash/sdk` (module `github.com/wearedevilabs/cloudslash-plugin-sdk`, Apache-2.0).
- Core uses it through a local `replace` (`=> ./sdk`). The plugins in `plugins/` and the output of `cs plugin create` are pinned to the published tag `v1.1.0-beta.1`, with no local `replace`. After changing the SDK, publish a new tag with `scripts/release-sdk.sh` and bump the plugins.
- `cs plugin create` generates a project that requires `v0.0.0` and replaces it with a local path to the SDK, so the generated plugin only builds on a machine that has this repository checked out.
- Standalone plugin repositories (for example the GCP and GitHub ones) carry their own copy of the SDK under `sdk/`, and the shared workspace repository duplicates Core as well.

## What the SDK gives plugin authors now

- `shared/scankit`: bounded, always-awaited background enrichment and batched streaming, so a plugin cannot stream nodes before their metrics are attached.
- `shared/plugintest`: a conformance kit. Call `plugintest.Run(t, provider, plugintest.Options{})` from a plugin's tests to check honest metadata, no fake quarantine or reversibility success, a valid preflight and, with `RunScan`, a well-formed scan stream (valid CRNs, real account, unique nodes, no dangling edges) that stops promptly when cancelled. Every first-party plugin and the `cs plugin create` output run it.
- Manifest `settings`: plugins declare the settings users pass with `--set <plugin>.<key>=<value>`.

## Why it matters

Third parties cannot `go get` a stable SDK, the scaffolder output is not portable, and a protocol fix has to be copied by hand into several places.

## Plan

1. Pick one home for plugins and the SDK. Recommended: this repository for Core and first-party plugins, and one standalone SDK repository that is the only published copy.
2. Tag the SDK so `go get` works. `scripts/release-sdk.sh vX.Y.Z` mirrors `cloudslash/sdk` into the standalone repository, runs build, vet and tests there, and tags it. It is a dry run unless given `--push`. The module path has no `/v2` suffix, so Go only accepts `v0` and `v1` tags (the existing `v2.0.0` tag cannot be used with `go get`). The current release is `v1.1.0-beta.1`.
3. Change the scaffolder to require the tagged version and drop the local `replace` unless a `--sdk-path` flag is given.
4. Update first-party plugin `go.mod` files to the tagged SDK and keep a `go.work` file for local development.
5. Delete the vendored `sdk/` copies from standalone plugin repositories and archive repositories that only mirror this one.
6. Add a CI job that fails if a plugin module references an SDK path outside the workspace or a version that does not exist.
