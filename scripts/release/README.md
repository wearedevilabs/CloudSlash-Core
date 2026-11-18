# CloudSlash release targets

The current deployment is split by service. Keep source repositories private; static site bundles are served on the existing public product domains.

| Component | Existing destination | Release input |
| --- | --- | --- |
| API | Heroku `stark-woodland-15890`, process `web` | Root `Dockerfile.release-api` (API + authoring executable + SDK) |
| Hosted worker | Same Heroku app, process `worker` | Root `Dockerfile.hosted-worker` with core and SaaS sources |
| SaaS web | Cloudflare Pages `cloudslash-saas-web` | `cloudslash-saas/apps/web/dist` |
| Registry | Cloudflare Pages `cloudslash-registry` | `cloudslash-saas/apps/registry/dist` |
| Landing | Cloudflare Pages `cloudslash-landing` | `cloudslash-saas/apps/landing-release` |
| API edge proxy | Cloudflare Worker `cloudslash-api` | `cloudslash-saas/worker/horizon-worker` |
| Product docs | Existing `cloudslash-docs` | Deferred; do not overwrite during this release |
| CLI and providers | Private repository release assets | Platform builds, signed manifests and checksums |

The SaaS checkout currently points to `wearedevilabs/CloudSlash-SaaS`; the parent workspace has no remote. Git transport access and private visibility were confirmed on 2026-10-23 via the existing Git credential: private=true, visibility=private, push=true. Preserve private visibility before any push. Do not push to an unrelated accessible repository. Core and provider repositories have not been resolved. Their manifests contain local SDK replacement paths: independent repository extraction requires publishing/pinning the SDK or packaging a build workspace, not simply copying a Go module to a new repository.

## Ordering

1. Build from the current source, not existing ZIP files. Retain a source revision and artifact hashes. The frontend production key must identify `clerk.cloudslash.dev`; no server secrets belong in client builds.
2. Run release checks when authorized. The user deferred tests in this session; compilation is not acceptance coverage.
3. Build and push the API and worker containers under distinct release tags. Record the existing Heroku release for rollback.
4. Release `web` first. The API applies migrations before serving; wait for `/readyz` to report ready. Review migration compatibility before reverting to older binaries. Never roll back database data automatically.
5. Release `worker` after schema readiness. Preserve its existing formation and secret configuration; do not create additional paid services or scale processes as a side effect.
6. Deploy the edge proxy and the three site projects to their production branches. Save returned deployment IDs. Cloudflare Pages deploys are not Git pushes; source still needs its separate private-repository release.
7. Record the actual released versions and readiness results. Do not mark a queued upload or local build as deployed. No customer cloud scans or mutations are part of this release operation.

## Current blockers and scope

The earlier approval-service usage limit cleared on the 2026-10-23 17:32 UTC continuation. Normal approval succeeded and API/worker container builds completed; edge bundle also completed. Image IDs and edge hash are recorded in the release manifest. API image upload was then rejected by automatic approval review pending explicit payload-and-destination authorization for registry.heroku.com/stark-woodland-15890/web. No upload or deployment executed. Do not bypass this rejection.

The GitHub connector returned 404 for the SaaS repository, and its accessible repository list did not include the CloudSlash organization. This is a connector-access limitation: Git transport and authenticated REST metadata through the existing Git credential succeeded. The SaaS repository is private and writable; separate core/provider repositories remain unresolved.

Signed core plans are review-only. Their signatures do not provide plan-level execution authorization, resource leases, or verified compensation. The v3 hosted contract deliberately permits read/compute/egress, not infrastructure mutation. The legacy local CLI has reviewed provider actions, with explicit unsupported-operation errors. Full signed execution remains a separate implementation requirement and must not be enabled by translating signed actions into the legacy executor.

Azure, GCP, and Kubernetes expose discovery and detail views, not a registered Remediator service. Linode now implements read-only discovery; its new scanner and AWS changes could not be built with the available offline dependency cache. Regression tests were authored but not executed. The full product is not certified production-ready by these artifacts.


## Latest deployment result

User confirmed the exact Heroku payload/destination. Uploads succeeded. API v22 failed startup because the production schema is at version 31, ahead of this checkout’s migration 21. Application rollback to v21 created v23; `/readyz` returned database reachable/status ok. Database was not rolled back. Worker image is uploaded but not released. Reconcile authoritative production migrations before any further release; do not force migration versions or add dummy migration files.


## Recovered production history

Migrations 22–31 were recovered byte-for-byte from the local private v21 image and restored. `production-migrations-v21.json` records all deployed file hashes. Before building a candidate, run `python3 scripts/release/check-migrations.py --database-version <observed-version>`; this read-only guard catches missing or rewritten migration history, not semantic upgrade safety. Local verification remains deferred in this session.

The missing production implementation was located in `/Users/sky/.codex/worktrees/038c/Horizon`. A source snapshot and comparison inventory are in `.scratch/production-readiness/recovered-worktree`. Reconcile its deployed feature paths with current hardening before another rollout; restoring SQL alone would leave functional regressions. Keep the restored v23 release until that reconciliation is complete.


Recovery candidate API images must now use root `Dockerfile.release-api`, because source/policy authoring requires the private core author executable and SDK. The older API-only Dockerfile cannot package these restored capabilities. Candidate images remain local until UI/API/job reconciliation is complete.

Latest recovery candidate: local image `localhost/cloudslash-horizon:recovered-oct24` built successfully, ID `f03143210f060c9b66dda61691703d63809726f6aea1fc8001e5161eef5782f3`. No upload/release. AWS and Linode release binaries also compiled successfully after approved dependency downloads; earlier offline build limitation is resolved, runtime verification remains deferred. Full feature reconciliation and signed execution integration remain open.
