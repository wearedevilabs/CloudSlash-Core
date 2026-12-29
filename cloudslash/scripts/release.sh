#!/usr/bin/env bash
# One-command release script for CloudSlash CLI/TUI.
# Usage: ./scripts/release.sh v2.3.0
#
# 1. Cross-compiles cloudslash for darwin/linux (amd64 & arm64) with version injected
# 2. Packages GoReleaser-compatible tar.gz archives + checksums.txt
# 3. Publishes the GitHub Release to wearedevilabs/CloudSlash via `gh`
# 4. Updates wearedevilabs/homebrew-tap/Formula/cloudslash.rb with new URLs + SHA-256s
#
# All three user install channels update automatically:
#   - brew install wearedevilabs/tap/cloudslash  (brew upgrade cloudslash)
#   - curl -fsSL https://cloudslash.dev/install.sh | bash
#   - cs upgrade

set -euo pipefail

VERSION="${1:-}"
if [[ -z "${VERSION}" || "${VERSION}" != v* ]]; then
  echo "Usage: $0 vX.Y.Z (e.g. $0 v2.3.0)" >&2
  exit 1
fi

RELEASE_REPO="${CLOUDSLASH_RELEASE_REPO:-wearedevilabs/CloudSlash-Core}"
TAP_REPO="${CLOUDSLASH_TAP_REPO:-wearedevilabs/homebrew-tap}"
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
ROOT_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
DIST_DIR="${ROOT_DIR}/dist/${VERSION}"

command -v go >/dev/null 2>&1 || { echo "go not found" >&2; exit 1; }
command -v gh >/dev/null 2>&1 || { echo "gh CLI not found (brew install gh)" >&2; exit 1; }

rm -rf "${DIST_DIR}"
mkdir -p "${DIST_DIR}"

cd "${ROOT_DIR}"

echo "==> Running tests before release..."
go test ./pkg/tui/... ./pkg/registry/... ./pkg/ops/... ./cmd/...

TARGETS=(
  "darwin arm64 Darwin arm64"
  "darwin amd64 Darwin x86_64"
  "linux arm64 Linux arm64"
  "linux amd64 Linux x86_64"
)

echo "==> Cross-compiling CloudSlash ${VERSION}..."
for entry in "${TARGETS[@]}"; do
  read -r GOOS GOARCH OS_TITLE ARCH_TITLE <<< "${entry}"
  STAGE="${DIST_DIR}/stage_${GOOS}_${GOARCH}"
  mkdir -p "${STAGE}"
  ARCHIVE="cloudslash_${OS_TITLE}_${ARCH_TITLE}.tar.gz"

  echo "  Building ${GOOS}/${GOARCH} -> ${ARCHIVE}"
  CGO_ENABLED=0 GOOS="${GOOS}" GOARCH="${GOARCH}" go build \
    -trimpath \
    -ldflags="-s -w -X github.com/DrSkyle/cloudslash/v2/pkg/version.Current=${VERSION}" \
    -o "${STAGE}/cloudslash" \
    ./cmd/cloudslash-cli

  cp "${ROOT_DIR}/LICENSE" "${STAGE}/LICENSE" 2>/dev/null || true
  cp "${ROOT_DIR}/README.md" "${STAGE}/README.md" 2>/dev/null || true

  tar -C "${STAGE}" -czf "${DIST_DIR}/${ARCHIVE}" .
  rm -rf "${STAGE}"
done

echo "==> Generating checksums.txt..."
(cd "${DIST_DIR}" && shasum -a 256 cloudslash_*.tar.gz > checksums.txt)
cat "${DIST_DIR}/checksums.txt"

sha_for() {
  grep " $1$" "${DIST_DIR}/checksums.txt" | awk '{print $1}'
}

SHA_DARWIN_ARM64="$(sha_for cloudslash_Darwin_arm64.tar.gz)"
SHA_DARWIN_AMD64="$(sha_for cloudslash_Darwin_x86_64.tar.gz)"
SHA_LINUX_ARM64="$(sha_for cloudslash_Linux_arm64.tar.gz)"
SHA_LINUX_AMD64="$(sha_for cloudslash_Linux_x86_64.tar.gz)"

echo "==> Publishing GitHub Release ${VERSION} to ${RELEASE_REPO}..."
if gh release view "${VERSION}" --repo "${RELEASE_REPO}" >/dev/null 2>&1; then
  gh release upload "${VERSION}" "${DIST_DIR}"/cloudslash_*.tar.gz "${DIST_DIR}/checksums.txt" \
    --repo "${RELEASE_REPO}" --clobber
else
  gh release create "${VERSION}" "${DIST_DIR}"/cloudslash_*.tar.gz "${DIST_DIR}/checksums.txt" \
    --repo "${RELEASE_REPO}" \
    --title "CloudSlash Horizon" \
    --generate-notes
fi

echo "==> Updating Homebrew tap (${TAP_REPO})..."
TAP_TMP="$(mktemp -d)"
trap 'rm -rf "${TAP_TMP}"' EXIT
git clone "https://github.com/${TAP_REPO}.git" "${TAP_TMP}"
mkdir -p "${TAP_TMP}/Formula"

cat > "${TAP_TMP}/Formula/cloudslash.rb" <<EOF
# typed: false
# frozen_string_literal: true

class Cloudslash < Formula
  desc "CloudSlash Horizon — local-first infrastructure graph, cloud waste & S.A.U. remediation engine"
  homepage "https://cloudslash.dev"
  version "${VERSION#v}"
  license "AGPL-3.0-or-later"

  on_macos do
    on_intel do
      url "https://github.com/${RELEASE_REPO}/releases/download/${VERSION}/cloudslash_Darwin_x86_64.tar.gz"
      sha256 "${SHA_DARWIN_AMD64}"
    end
    on_arm do
      url "https://github.com/${RELEASE_REPO}/releases/download/${VERSION}/cloudslash_Darwin_arm64.tar.gz"
      sha256 "${SHA_DARWIN_ARM64}"
    end
  end

  on_linux do
    on_intel do
      if Hardware::CPU.is_64_bit?
        url "https://github.com/${RELEASE_REPO}/releases/download/${VERSION}/cloudslash_Linux_x86_64.tar.gz"
        sha256 "${SHA_LINUX_AMD64}"
      end
    end
    on_arm do
      if Hardware::CPU.is_64_bit?
        url "https://github.com/${RELEASE_REPO}/releases/download/${VERSION}/cloudslash_Linux_arm64.tar.gz"
        sha256 "${SHA_LINUX_ARM64}"
      end
    end
  end

  def install
    bin.install "cloudslash"
    bin.install_symlink "cloudslash" => "cs"
  end

  test do
    system "#{bin}/cloudslash", "--version"
    system "#{bin}/cs", "--version"
  end
end
EOF

(
  cd "${TAP_TMP}"
  git add Formula/cloudslash.rb
  git commit -m "chore: release cloudslash ${VERSION}" || echo "Formula unchanged"
  git push origin HEAD
)

echo ""
echo "✓ Released CloudSlash ${VERSION}!"
echo "  Homebrew:  brew install wearedevilabs/tap/cloudslash  (or brew upgrade cloudslash)"
echo "  Curl:      curl -fsSL https://cloudslash.dev/install.sh | bash"
echo "  Self-upd:  cs upgrade"
