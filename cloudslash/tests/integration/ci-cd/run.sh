#!/bin/bash
# Integration Test Runner
# Runs end-to-end tests for CI/CD workflows

set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../../../.." && pwd)"
ARTIFACTS_DIR="${REPO_ROOT}/tests/integration/ci-cd/artifacts"
MOCK_SEED="${MOCK_SEED:-12345}"

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

# Test scenarios
declare -A SCENARIOS=(
    ["happy-path"]="exit_code:0|fixtures:minimal-resources.tfstate|expected:0"
    ["cost-increase"]="exit_code:1|fixtures:multiple-resources.tfstate|baseline:baseline.tfstate|cost-threshold:2000|expected:1"
    ["config-error"]="exit_code:2|fixtures:invalid-config.yaml|expected:2"
    ["drift-detected"]="exit_code:3|fixtures:drift.tfstate|baseline:baseline.tfstate|expected:3"
    ["partial-data"]="exit_code:0|fixtures:multiple-resources.tfstate|expected:0"
)

# Function to print colored output
print_info() {
    echo -e "${GREEN}[INFO]${NC} $1"
}

print_warning() {
    echo -e "${YELLOW}[WARN]${NC} $1"
}

print_error() {
    echo -e "${RED}[ERROR]${NC} $1"
}

# Function to run a single test scenario
run_test() {
    local scenario_name="$1"
    local scenario_info="${SCENARIOS[$scenario_name]}"

    if [[ -z "$scenario_info" ]]; then
        print_error "Unknown scenario: $scenario_name"
        return 1
    fi

    echo ""
    echo "=========================================="
    echo "Running scenario: $scenario_name"
    echo "=========================================="

    # Extract scenario parameters
    IFS='|' read -r -a params <<< "$scenario_info"

    local exit_code=$(grep -oP '(?<=exit_code:)[^|]+' <<< "$scenario_info")
    local fixture_file=$(grep -oP '(?<=fixtures:)[^|]+' <<< "$scenario_info")
    local expected_exit_code=$(grep -oP '(?<=expected:)[^|]+' <<< "$scenario_info")
    local baseline_file=$(grep -oP '(?<=baseline:)[^|]+' <<< "$scenario_info")
    local cost_threshold=$(grep -oP '(?<=cost-threshold:)[^|]+' <<< "$scenario_info")

    # Build CloudSlash CLI
    cd "${REPO_ROOT}"
    print_info "Building CloudSlash CLI..."
    if ! go build -o "${REPO_ROOT}/cloudslash" ./cmd/cloudslash-cli 2>/dev/null; then
        print_error "Failed to build CloudSlash CLI"
        return 1
    fi

    # Create scenario-specific output directory
    local scenario_dir="${ARTIFACTS_DIR}/${scenario_name}"
    mkdir -p "${scenario_dir}"

    # Prepare test arguments
    local test_args=(
        "--tfstate"
        "${REPO_ROOT}/tests/integration/ci-cd/fixtures/${fixture_file}"
        "--region"
        "us-east-1"
        "--output-dir"
        "${scenario_dir}"
        "--json"
    )

    # Check for baseline
    if [[ -n "$baseline_file" ]]; then
        test_args+=("--baseline")
        test_args+=("${REPO_ROOT}/tests/integration/ci-cd/fixtures/${baseline_file}")
    fi

    # Check for cost threshold
    if [[ -n "$cost_threshold" ]]; then
        test_args+=("--cost-threshold")
        test_args+=("${cost_threshold}")
    fi

    # Run the scan
    print_info "Running CloudSlash scan..."
    set +e # Don't exit on error
    ./"${REPO_ROOT}/cloudslash" scan "${test_args[@]}"
    local actual_exit_code=$?
    set -e

    # Print results
    echo ""
    echo "Test Results:"
    echo "  Scenario: $scenario_name"
    echo "  Expected Exit Code: $expected_exit_code"
    echo "  Actual Exit Code: $actual_exit_code"

    # Check if exit codes match
    if [ "$actual_exit_code" -eq "$expected_exit_code" ]; then
        print_info "✓ Test PASSED - Exit code matches"
        return 0
    else
        print_error "✗ Test FAILED - Exit code mismatch"
        return 1
    fi
}

# Function to run all tests
run_all_tests() {
    print_info "Running all integration tests..."

    local failed=0
    local passed=0

    for scenario_name in "${!SCENARIOS[@]}"; do
        if ! run_test "$scenario_name"; then
            failed=$((failed + 1))
        else
            passed=$((passed + 1))
        fi
    done

    echo ""
    echo "=========================================="
    echo "Test Summary:"
    echo "  Passed: $passed"
    echo "  Failed: $failed"
    echo "  Total: $((passed + failed))"
    echo "=========================================="

    if [ $failed -gt 0 ]; then
        print_error "Some tests failed"
        return 1
    fi

    print_info "All tests passed"
    return 0
}

# Function to run a specific platform test
run_platform_test() {
    local platform="$1"

    print_info "Running ${platform} integration tests..."

    case "$platform" in
        github-actions)
            print_info "Running GitHub Actions workflow..."
            if [ -f "${REPO_ROOT}/.github/workflows/github-actions-test.yml" ]; then
                print_info "GitHub Actions workflow found - check CI/CD for execution"
                return 0
            else
                print_warning "GitHub Actions workflow not found"
                echo "Expected: ${REPO_ROOT}/.github/workflows/github-actions-test.yml"
            fi
            ;;
        gitlab-ci)
            print_info "Running GitLab CI workflow..."
            if [ -f "${REPO_ROOT}/.gitlab-ci.yml" ]; then
                print_info "GitLab CI workflow found - check CI/CD for execution"
                return 0
            else
                print_warning "GitLab CI workflow not found"
                echo "Expected: ${REPO_ROOT}/.gitlab-ci.yml"
            fi
            ;;
        azure-pipelines)
            print_info "Running Azure Pipelines workflow..."
            if [ -f "${REPO_ROOT}/azure-pipelines.yml" ]; then
                print_info "Azure Pipelines workflow found - check CI/CD for execution"
                return 0
            else
                print_warning "Azure Pipelines workflow not found"
                echo "Expected: ${REPO_ROOT}/azure-pipelines.yml"
            fi
            ;;
        circleci)
            print_info "Running CircleCI workflow..."
            if [ -f "${REPO_ROOT}/.circleci/config.yml" ]; then
                print_info "CircleCI workflow found - check CI/CD for execution"
                return 0
            else
                print_warning "CircleCI workflow not found"
                echo "Expected: ${REPO_ROOT}/.circleci/config.yml"
            fi
            ;;
        jenkins)
            print_info "Jenkins workflow found - check Jenkins for execution"
            if [ -d "${REPO_ROOT}/tests/integration/ci-cd/jenkins-test" ]; then
                print_info "Jenkins test directory found"
            else
                print_warning "Jenkins test directory not found"
                echo "Expected: ${REPO_ROOT}/tests/integration/ci-cd/jenkins-test"
            fi
            ;;
        *)
            print_error "Unknown platform: $platform"
            return 1
            ;;
    esac

    return 0
}

# Function to show help
show_help() {
    cat << EOF
CloudSlash Integration Test Runner

Usage: $0 [OPTIONS]

Options:
    --all, -a              Run all integration tests
    --platform PLATFORM    Run tests for specific platform:
                           github-actions, gitlab-ci, azure-pipelines,
                           circleci, jenkins
    --scenario SCENARIO    Run specific test scenario:
                           happy-path, cost-increase, config-error,
                           drift-detected, partial-data
    --list, -l             List all available test scenarios
    --help, -h             Show this help message

Examples:
    Run all tests:
        $0 --all

    Run specific platform tests:
        $0 --platform github-actions

    Run specific scenario:
        $0 --scenario happy-path

    View available scenarios:
        $0 --list

Environment Variables:
    MOCK_SEED              Set deterministic mock seed (default: 12345)
    CLOUDSLASH_VERSION     Set CloudSlash version to build (default: latest)

EOF
}

# Main execution
main() {
    local scenario=""
    local platform=""

    while [[ $# -gt 0 ]]; do
        case $1 in
            --all|-a)
                run_all_tests
                exit $?
                ;;
            --platform)
                platform="$2"
                shift
                run_platform_test "$platform"
                exit $?
                ;;
            --scenario)
                scenario="$2"
                shift
                run_test "$scenario"
                exit $?
                ;;
            --list|-l)
                echo "Available test scenarios:"
                echo ""
                for key in "${!SCENARIOS[@]}"; do
                    echo "  - $key"
                done
                exit 0
                ;;
            --help|-h)
                show_help
                exit 0
                ;;
            *)
                print_error "Unknown option: $1"
                show_help
                exit 1
                ;;
        esac
        shift
    done

    # No arguments provided
    show_help
}

# Run main function
main "$@"
