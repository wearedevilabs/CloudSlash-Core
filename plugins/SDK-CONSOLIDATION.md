# Plugin SDK: current layout and consolidation plan

## Current state

- The canonical SDK source is `cloudslash/sdk` (module `github.com/DrSkyle/cloudslash-plugin-sdk`, Apache-2.0).
- Core and every plugin in `plugins/` use it through a local `replace` directive (`=> ../../cloudslash/sdk`) with a placeholder version. Nothing in-tree is pinned to a released SDK tag.
- `cs plugin create` generates a project that requires `v0.0.0` and replaces it with a local path to the SDK, so the generated plugin only builds on a machine that has this repository checked out.
- Standalone plugin repositories (for example the GCP and GitHub ones) carry their own copy of the SDK under `sdk/`, and the shared workspace repository duplicates Core as well.

## Why it matters

Third parties cannot `go get` a stable SDK, the scaffolder output is not portable, and a protocol fix has to be copied by hand into several places.

## Plan

1. Pick one home for plugins and the SDK. Recommended: this repository for Core and first-party plugins, and one standalone SDK repository that is the only published copy.
2. Tag the SDK (`sdk/v1.0.0`, or the version that matches the v3 contract) so `go get` works.
3. Change the scaffolder to require the tagged version and drop the local `replace` unless a `--sdk-path` flag is given.
4. Update first-party plugin `go.mod` files to the tagged SDK and keep a `go.work` file for local development.
5. Delete the vendored `sdk/` copies from standalone plugin repositories and archive repositories that only mirror this one.
6. Add a CI job that fails if a plugin module references an SDK path outside the workspace or a version that does not exist.
