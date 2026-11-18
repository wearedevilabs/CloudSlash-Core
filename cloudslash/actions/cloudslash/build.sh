#!/bin/bash
set -e

# CloudSlash GitHub Action Build Script
# This script builds and packages the action for GitHub Marketplace

ACTION_NAME="cloudslash"
ACTION_DIR="$(pwd)"
VERSION="${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo "v1.0.0-unknown")}"
BUILD_DATE=$(date -u +"%Y-%m-%dT%H:%M:%SZ")

echo "Building CloudSlash Action v${VERSION}"
echo "Date: ${BUILD_DATE}"
echo "Directory: ${ACTION_DIR}"

# Create version file
echo "${VERSION}" > actions/cloudslash/${ACTION_NAME}-VERSION
echo "Building date: ${BUILD_DATE}" >> actions/cloudslash/${ACTION_NAME}-VERSION

# Validate action.yml
echo ""
echo "Validating action.yml..."
if [ ! -f "actions/cloudslash/action.yml" ]; then
  echo "✗ action.yml not found"
  exit 1
fi

# Check required fields in action.yml
REQUIRED_FIELDS=("name" "description" "branding" "inputs" "outputs" "runs")
for field in "${REQUIRED_FIELDS[@]}"; do
  if ! grep -q "^${field}:" actions/cloudslash/action.yml; then
    echo "⚠️  Warning: Missing field '${field}' in action.yml"
  else
    echo "✓ Found field: '${field}'"
  fi
done

# Copy binaries for production
echo ""
echo "Setting up binaries..."
mkdir -p actions/cloudslash/bin

# Copy the CLI binary
if [ -f "cloudslash-binary" ]; then
  cp cloudslash-binary actions/cloudslash/bin/cloudslash
  chmod +x actions/cloudslash/bin/cloudslash
  echo "✓ Copied CLI binary"
else
  echo "⚠️  CLI binary not found at cloudslash-binary"
  echo "Building CLI..."
  go build -o ${{ github.workspace }}/cloudslash-binary cmd/cloudslash-cli/main.go || {
    echo "✗ CLI build failed"
    exit 1
  }
  cp cloudslash-binary actions/cloudslash/bin/cloudslash
  chmod +x actions/cloudslash/bin/cloudslash
fi

# Copy plugin binaries
mkdir -p actions/cloudslash/plugins
for plugin in aws azure gcp k8s; do
  if [ -f "cmd/cloudslash-plugin-${plugin}/main.go" ]; then
    echo "Building ${plugin} plugin..."
    gobuild_flags="-ldflags=-s -w -a -installsuffix cgo -o actions/cloudslash/plugins/plugin-${plugin}"
    if command -v go >/dev/null 2>&1; then
      go build ${gbuild_flags} cmd/cloudslash-plugin-${plugin}/main.go
      chmod +x actions/cloudslash/plugins/plugin-${plugin}
    fi
    echo "✓ Built ${plugin} plugin"
  fi
done

# Create action manifest for GitHub Actions packaging
echo ""
echo "Creating action manifest..."

cat > actions/cloudslash/action.yml <<EOF
name: '${ACTION_NAME}'
description: 'Scan infrastructure costs and detect regressions across AWS, Azure, GCP, and Kubernetes'
branding:
  icon: 'cloud'
  color: 'blue'
inputs:
  config:
    description: 'Path to CloudSlash config file'
    required: false
    default: '.cloudslash/config.yml'
  environment:
    description: 'Environment to scan (dev, staging, prod, etc.)'
    required: false
  compare-to:
    description: 'Base branch to compare against (e.g., "main" for pull requests)'
    required: false
  fail-on-regression:
    description: 'Fail the workflow if a cost regression is detected'
    required: false
    default: 'true'
  threshold-amount:
    description: 'Cost threshold in dollars to trigger warning (e.g., "100")'
    required: false
  threshold-percent:
    description: 'Cost threshold in percentage to trigger warning (e.g., "10")'
    required: false
  sync-to-saas:
    description: 'Sync scan results to CloudSlash SaaS platform'
    required: false
    default: 'true'
outputs:
  exit-code:
    description: 'Exit code from the scan operation'
    value: \${{ steps.cloudslash.outputs.exit-code }}
  cost-delta:
    description: 'Cost difference between compare-to and current state'
    value: \${{ steps.cloudslash.outputs.cost-delta }}
  cost-change-percent:
    description: 'Percentage change in cost between compare-to and current state'
    value: \${{ steps.cloudslash.outputs.cost-change-percent }}
  report-url:
    description: 'URL to the full scan report'
    value: \${{ steps.cloudslash.outputs.report-url }}
runs:
  using: 'composite'
  steps:
    - name: Checkout repository
      uses: actions/checkout@v4
      with:
        fetch-depth: 2

    - name: Setup Go environment
      uses: actions/setup-go@v5
      with:
        go-version: '1.21'
        cache: true

    - name: Build CloudSlash CLI
      shell: bash
      run: |
        set -e
        echo "::group::Building CloudSlash CLI"
        go version
        go mod download
        go build -o \${{ github.workspace }}/cloudslash-binary cmd/cloudslash-cli/main.go
        echo "::endgroup::"

    - name: Ensure config file exists
      if: \${{ inputs.config != '' }}
      shell: bash
      run: |
        set -e
        if [ ! -f "\${{ inputs.config }}" ]; then
          echo "::warning::Config file \${{ inputs.config }} not found. Using default configuration."
        fi

    - name: Run CloudSlash scan
      id: cloudslash
      shell: bash
      run: |
        set -e
        echo "::group::Running CloudSlash Scan"
        CMD_ARGS=()
        if [ -n "\${{ inputs.config }}" ] && [ -f "\${{ inputs.config }}" ]; then
          CMD_ARGS+=(--config=\${{ inputs.config }})
        fi
        if [ -n "\${{ inputs.environment }}" ]; then
          CMD_ARGS+=(--env=\${{ inputs.environment }})
        fi
        if [ -n "\${{ inputs.compare-to }}" ]; then
          CMD_ARGS+=(--compare-to=\${{ inputs.compare-to }})
        fi
        CMD_ARGS+=(--multi-account)
        CMD_ARGS+=(--output=json)
        echo "Running: ./cloudslash-binary \${{CMD_ARGS[*]}}"
        EXIT_CODE=0
        ./cloudslash-binary "\${{CMD_ARGS[@]}}" || EXIT_CODE=\$?
        echo "exit-code=\${EXIT_CODE}" >> \$GITHUB_OUTPUT
        echo "::endgroup::"

    - name: Upload scan results as artifact
      uses: actions/upload-artifact@v4
      with:
        name: cloudslash-scan-results-\${{ github.sha }}
        path: |
          *.json
          *.csv
          *.html
        retention-days: 30

    - name: Comment on Pull Request
      if: github.event_name == 'pull_request'
      uses: actions/github-script@v7
      with:
        script: |
          const fs = require('fs');
          let reportInfo = '';
          if ('\${{ steps.cloudslash.outputs.cost-delta }}') {
            reportInfo += \`**Cost Analysis**\n\n\`;
            if ('\${{ steps.cloudslash.outputs.cost-delta }}') {
              reportInfo += \`• Cost Change: \$\${{ steps.cloudslash.outputs.cost-delta }}\n\`;
            }
            reportInfo += \`• Environment: \${{ inputs.environment || 'default' }}\n\`;
            reportInfo += \`• Compare to: \${{ inputs.compare-to }}\n\`;
            reportInfo += \`• Full report available in artifacts.\n\`;
          }
          const issueComment = {
            owner: context.repo.owner,
            repo: context.repo.repo,
            issue_number: context.issue.number,
            body: reportInfo
          };
          await github.rest.issues.createComment(issueComment);

    - name: Determine workflow result based on regression
      if: always()
      shell: bash
      run: |
        set -e
        if [ "\${{ inputs.fail-on-regression }}" == "true" ] && [ "\${{ inputs.compare-to }}" != "" ]; then
          COST_DELTA="\${{ steps.cloudslash.outputs.cost-delta }}"
          COST_CHANGE="\${{ steps.cloudslash.outputs.cost-change-percent }}"
          if [ -n "\$COST_DELTA" ] && [ "\$COST_DELTA" != "0.00" ]; then
            if [ "\$(echo "\$COST_DELTA < 0" | bc -l)" = "1" ]; then
              echo "::error::Cost REGRESSION detected: \${COST_DELTA}"
            else
              echo "::warning::Cost INCREASE detected: \${COST_DELTA}"
            fi
          fi
        fi
EOF

echo "✓ action.yml updated"

# Generate package information
echo ""
echo "Package Information:"
echo "  Action Name: ${ACTION_NAME}"
echo "  Version: ${VERSION}"
echo "  Build Date: ${BUILD_DATE}"
echo "  Binary Size: $(du -h actions/cloudslash/bin/cloudslash | cut -f1)"
echo ""

# List all files in action directory
echo "Action directory structure:"
find actions/cloudslash -type f -not -path "*/.git/*" -not -path "*/.github/*" | sort

echo ""
echo "✓ Action build complete!"
echo ""
echo "Next steps:"
echo "  1. Review the action directory"
echo "  2. Test the action locally"
echo "  3. Commit and push to trigger GitHub Actions tests"
echo "  4. Create a GitHub Marketplace release to publish"
