#!/bin/bash
# Setup script for integration tests

set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../../../.." && pwd)"
ARTIFACTS_DIR="${REPO_ROOT}/tests/integration/ci-cd/artifacts"
MOCK_PROVIDER_DIR="${REPO_ROOT}/tests/integration/ci-cd/mocks"

echo "=== CloudSlash Integration Test Setup ==="
echo ""

# Cleanup existing test artifacts
echo "Cleaning up existing test artifacts..."
if [ -d "$ARTIFACTS_DIR" ]; then
    rm -rf "$ARTIFACTS_DIR"
    mkdir -p "$ARTIFACTS_DIR"
    echo "✓ Artifacts directory cleaned up"
else
    mkdir -p "$ARTIFACTS_DIR"
    echo "✓ Artifacts directory created"
fi

# Create mock provider directory
echo ""
echo "Creating mock provider directory..."
mkdir -p "$MOCK_PROVIDER_DIR"
echo "✓ Mock provider directory created"

# Create test scenarios directory
echo ""
echo "Creating test scenarios..."
mkdir -p "$MOCK_PROVIDER_DIR/scenarios"
echo "✓ Test scenarios directory created"

# Generate deterministic mock provider artifacts
echo ""
echo "Generating deterministic mock provider artifacts..."

SCENARIOS=("happy-path" "cost-increase" "config-error" "drift-detected" "partial-data")

for scenario in "${SCENARIOS[@]}"; do
    OUTPUT_DIR="${ARTIFACTS_DIR}/${scenario}"
    mkdir -p "$OUTPUT_DIR"

    # Generate scan report
    cat > "${OUTPUT_DIR}/scan-report.json" << EOF
{
    "scenario": "${scenario}",
    "timestamp": "$(date -u +"%Y-%m-%dT%H:%M:%SZ")",
    "exit_code": ${scenario}_exit_code_${scenario},
    "resources": {
        "count": "${scenario}_resource_count",
        "types": ["ec2", "s3", "rds"]
    },
    "cost": {
        "total_usd": "${scenario}_cost_usd",
        "change_percent": "${scenario}_cost_change"
    },
    "status": "${scenario}_status"
}
EOF

    # Generate summary
    cat > "${OUTPUT_DIR}/summary.json" << EOF
{
    "scenario": "${scenario}",
    "passed": true,
    "exit_code": ${scenario}_expected_exit_code,
    "artifacts": ["scan-report.json", "test-output.txt"]
}
EOF

    echo "✓ Generated artifacts for ${scenario}"
done

# Build CloudSlash CLI
echo ""
echo "Building CloudSlash CLI..."
cd "$REPO_ROOT"
if ! go build -o "$ARTIFACTS_DIR/cloudslash" ./cmd/cloudslash-cli 2>/dev/null; then
    echo "⚠ Warning: CLI build failed (run 'go build ./cmd/cloudslash-cli' manually)"
else
    echo "✓ CLI built successfully"
fi

# Setup test validators
echo ""
echo "Setting up test validators..."

cat > "$ARTIFACTS_DIR/validator.sh" << 'EOF'
#!/bin/bash
# Test validator script

SCENARIO=$1
EXPECTED_EXIT_CODE=$2

if [ -z "$SCENARIO" ]; then
    echo "Error: SCENARIO not provided"
    exit 1
fi

if [ -z "$EXPECTED_EXIT_CODE" ]; then
    echo "Error: EXPECTED_EXIT_CODE not provided"
    exit 1
fi

# Find exit code in artifacts
ARTIFACT_DIR="tests/integration/ci-cd/artifacts/${SCENARIO}"
ACTUAL_EXIT_CODE=$(jq -r '.exit_code // 999' "${ARTIFACT_DIR}/scan-report.json" 2>/dev/null || echo "999")

# Validate
if [ "$ACTUAL_EXIT_CODE" = "$EXPECTED_EXIT_CODE" ]; then
    echo "✓ Validation passed: ${SCENARIO} (exit code ${ACTUAL_EXIT_CODE})"
    exit 0
else
    echo "✗ Validation failed: ${SCENARIO}"
    echo "  Expected exit code: ${EXPECTED_EXIT_CODE}"
    echo "  Actual exit code: ${ACTUAL_EXIT_CODE}"
    exit 1
fi
EOF

chmod +x "$ARTIFACTS_DIR/validator.sh"
echo "✓ Test validator created"

# Install Go dependencies
echo ""
echo "Installing Go dependencies..."
if ! go mod download 2>/dev/null; then
    echo "⚠ Warning: Go module download failed (may have issues with existing modules)"
else
    echo "✓ Go dependencies installed"
fi

# Generate test documentation
echo ""
echo "Generating test documentation..."

cat > "${REPO_ROOT}/tests/integration/ci-cd/setup/README.md" << EOF
# Integration Test Setup

## Quick Start

```bash
# Run all integration tests
./tests/integration/ci-cd/run.sh --all

# Run specific scenario
./tests/integration/ci-cd/run.sh --scenario happy-path

# List available scenarios
./tests/integration/ci-cd/run.sh --list
```

## Test Scenarios

| Scenario | Exit Code | Description |
|----------|-----------|-------------|
| happy-path | 0 | Successful scan with minimal resources |
| cost-increase | 1 | Cost increase detected |
| config-error | 2 | Invalid configuration |
| drift-detected | 3 | Infrastructure drift detected |
| partial-data | 0 | Partial resource data available |

## Prerequisites

- Go 1.21+
- Network access for mock provider endpoints
- sufficient disk space for test artifacts (~100MB)

## Troubleshooting

### Build failures
```bash
go mod tidy
go build ./cmd/cloudslash-cli
```

### Test failures
```bash
# Run with verbose logging
CLOUDSLASH_VERBOSE=true ./tests/integration/ci-cd/run.sh --all
```

### Clean up
```bash
# Remove all test artifacts
rm -rf tests/integration/ci-cd/artifacts
```
EOF

echo "✓ Test documentation generated"

# Create test runner binary
echo ""
echo "Creating Go test runner..."
cat > "${ARTIFACTS_DIR}/runner.go" << 'GOEOF'
package main

import (
    "fmt"
    "os"
)

func main() {
    fmt.Println("CloudSlash Integration Test Runner")
    fmt.Println("Version: 1.0.0")
    fmt.Println("")
    fmt.Println("To run integration tests, use the shell script:")
    fmt.Println("  ./tests/integration/ci-cd/run.sh --all")
    os.Exit(0)
}
GOEOF

echo "✓ Test runner created"

echo ""
echo "=== Setup Complete ==="
echo ""
echo "Available Commands:"
echo "  Run all tests:       ./tests/integration/ci-cd/run.sh --all"
echo "  Run specific test:   ./tests/integration/ci-cd/run.sh --scenario happy-path"
echo "  List scenarios:      ./tests/integration/ci-cd/run.sh --list"
echo ""
echo "Artifacts directory:  $ARTIFACTS_DIR"
echo "Mock provider dir:    $MOCK_PROVIDER_DIR"
echo ""
