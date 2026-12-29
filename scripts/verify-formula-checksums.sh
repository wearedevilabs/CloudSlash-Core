#!/usr/bin/env bash
# Fails if the Homebrew formula's sha256 values do not match the release's checksums.txt.
# Usage: verify-formula-checksums.sh <tag>   (for example v2.3.12)
set -euo pipefail

tag="${1:?usage: $0 <tag>}"
repo="${RELEASE_REPO:-wearedevilabs/CloudSlash-Core}"
formula_url="${FORMULA_URL:-https://raw.githubusercontent.com/wearedevilabs/homebrew-tap/main/Formula/cloudslash.rb}"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

curl -fsSL "https://github.com/${repo}/releases/download/${tag}/checksums.txt" -o "$tmp/checksums.txt"
curl -fsSL "$formula_url" -o "$tmp/formula.rb"

version="${tag#v}"
grep -q "version \"${version}\"\|/${tag}/" "$tmp/formula.rb" || {
  echo "formula does not reference ${tag}" >&2
  exit 1
}

status=0
while read -r sum file; do
  case "$file" in
    *.tar.gz|*.zip)
      if ! grep -q "$sum" "$tmp/formula.rb"; then
        echo "MISMATCH: ${file} (${sum}) is not in the formula" >&2
        status=1
      fi
      ;;
  esac
done < "$tmp/checksums.txt"

[ "$status" -eq 0 ] && echo "Formula checksums match ${tag}."
exit "$status"
