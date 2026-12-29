#!/usr/bin/env bash
# Prepares (and optionally publishes) a tagged release of the plugin SDK as the
# standalone module github.com/wearedevilabs/cloudslash-plugin-sdk.
#
#   scripts/release-sdk.sh v2.1.0            # dry run: build, vet, test, show the tag
#   scripts/release-sdk.sh v2.1.0 --push     # also push the commit and tag
#
# The dry run only clones the remote into a temporary directory and never
# writes to it. Go module proxies cache tags permanently, so read the dry-run
# output before you pass --push.
set -euo pipefail

version="${1:-}"
push="${2:-}"
if [[ ! "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]]; then
  echo "usage: $0 vMAJOR.MINOR.PATCH[-beta.N] [--push]" >&2
  exit 2
fi

repo_root="$(cd "$(dirname "$0")/.." && pwd)"
sdk_dir="$repo_root/cloudslash/sdk"
remote="${SDK_REMOTE:-https://github.com/wearedevilabs/cloudslash-plugin-sdk.git}"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
git clone --quiet "$remote" "$work/sdk"

if git -C "$work/sdk" rev-parse -q --verify "refs/tags/$version" >/dev/null; then
  echo "tag $version already exists in $remote" >&2
  exit 1
fi

# Mirror the source tree and keep the remote's history.
rsync -a --delete --exclude '.git' "$sdk_dir/" "$work/sdk/"

cd "$work/sdk"
go build ./...
go vet ./...
go test ./...

git add -A
if git diff --cached --quiet; then
  echo "no source changes; the tag would point at the current commit"
else
  git commit --quiet -m "release $version"
fi
git tag -a "$version" -m "CloudSlash plugin SDK $version"

echo "--- release $version would contain:"
git log --oneline -3

if [[ "$push" == "--push" ]]; then
  git push origin HEAD "$version"
  echo "published $version"
else
  echo "dry run only; pass --push to publish"
fi
