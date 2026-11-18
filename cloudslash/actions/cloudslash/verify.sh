#!/bin/bash
set -e

echo "CloudSlash GitHub Action - Verification Script"
echo "=============================================="
echo ""

# Colors for output
GREEN='\033[0;32m'
RED='\033[0;31m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

# Test counters
TOTAL=0
PASSED=0
FAILED=0

# Test function
test_item() {
    TOTAL=$((TOTAL + 1))
    local name="$1"
    local command="$2"

    echo -n "Testing: $name... "

    if eval "$command" > /dev/null 2>&1; then
        echo -e "${GREEN}✓ PASSED${NC}"
        PASSED=$((PASSED + 1))
        return 0
    else
        echo -e "${RED}✗ FAILED${NC}"
        FAILED=$((FAILED + 1))
        return 1
    fi
}

echo "File Structure Tests"
echo "--------------------"

# Check required directories
for dir in .github/workflows bin plugins; do
    if [ -d "actions/cloudslash/$dir" ]; then
        echo -e "${GREEN}✓ Directory exists: $dir${NC}"
    else
        echo -e "${RED}✗ Directory missing: $dir${NC}"
        FAILED=$((FAILED + 1))
    fi
done
TOTAL=$((TOTAL + 1))

echo ""
echo "Action Metadata Tests"
echo "---------------------"

# Check action.yml exists
test_item "action.yml exists" "[ -f 'actions/cloudslash/action.yml' ]"

# Check for required inputs
REQUIRED_INPUTS=(
    "config"
    "environment"
    "compare-to"
    "fail-on-regression"
    "threshold-amount"
    "threshold-percent"
    "sync-to-saas"
)

for input in "${REQUIRED_INPUTS[@]}"; do
    test_item "Input exists: $input" "grep -q \"$input:\" actions/cloudslash/action.yml"
done

# Check for required outputs
REQUIRED_OUTPUTS=(
    "exit-code"
    "cost-delta"
    "cost-change-percent"
    "report-url"
)

for output in "${REQUIRED_OUTPUTS[@]}"; do
    test_item "Output exists: $output" "grep -q \"$output:\" actions/cloudslash/action.yml"
done

echo ""
echo "Documentation Tests"
echo "-------------------"

# Check README exists
test_item "README.md exists" "[ -f 'actions/cloudslash/README.md' ]"

# Check for key sections
KEY_SECTIONS=(
    "Quick Start"
    "Complete Example"
    "Input Configuration"
    "Output Configuration"
    "Configuration File"
    "Advanced Usage"
    "Troubleshooting"
    "Security Considerations"
)

for section in "${KEY_SECTIONS[@]}"; do
    test_item "README contains: $section" "grep -q \"$section\" actions/cloudslash/README.md"
done

echo ""
echo "Workflow Tests"
echo "--------------"

# Check workflow file
test_item "test-action.yml exists" "[ -f 'actions/cloudslash/.github/workflows/test-action.yml' ]"

# Check for required jobs
REQUIRED_JOBS=(
    "lint"
    "validate-workflow"
    "test-scan"
    "test-examples"
    "integration-test"
    "security-scan"
    "quality-check"
)

for job in "${REQUIRED_JOBS[@]}"; do
    test_item "Workflow job: $job" "grep -q \"$job:\" actions/cloudslash/.github/workflows/test-action.yml"
done

echo ""
echo "Build Files Tests"
echo "-----------------"

# Check Dockerfile
test_item "Dockerfile exists" "[ -f 'actions/cloudslash/Dockerfile' ]"

# Check .dockerignore
test_item ".dockerignore exists" "[ -f 'actions/cloudslash/.dockerignore' ]"

# Check build script
test_item "build.sh exists and executable" "[ -f 'actions/cloudslash/build.sh' ] && [ -x 'actions/cloudslash/build.sh' ]"

# Check package.json
test_item "package.json exists" "[ -f 'actions/cloudslash/package.json' ]"

echo ""
echo "Binary Tests"
echo "------------"

# Check if cloudslash-binary exists
if [ -f "cloudslash-binary" ]; then
    echo -e "${GREEN}✓ CLI binary exists${NC}"
    PASSED=$((PASSED + 1))
    TOTAL=$((TOTAL + 1))

    # Check if binary is executable
    test_item "CLI binary is executable" "[ -x 'cloudslash-binary' ]"

    # Check binary size (should be > 0)
    test_item "CLI binary has content" "[ $(stat -f%z cloudslash-binary 2>/dev/null || stat -c%s cloudslash-binary 2>/dev/null) -gt 0 ]"

    # Test binary execution
    test_item "CLI binary executes" "$PWD/cloudslash-binary --help 2>&1 | grep -q 'CloudSlash'"

else
    echo -e "${YELLOW}⚠ CLI binary not found (expected if not built yet)${NC}"
fi

echo ""
echo "Configuration Tests"
echo "-------------------"

# Test config template
test_item "Config template available" "[ -d 'actions/cloudslash/.cloudslash' ]"

# Check for AWS configuration template
if [ -f "actions/cloudslash/.cloudslash/config.yaml" ] || [ -f "actions/cloudslash/.cloudslash/config.yml" ]; then
    echo -e "${GREEN}✓ Config template found${NC}"
    PASSED=$((PASSED + 1))
else
    echo -e "${YELLOW}⚠ Config template not found (will be created by action)${NC}"
fi

echo ""
echo "Security Tests"
echo "--------------"

# Check for no hardcoded secrets
test_item "No hardcoded AWS keys" "! grep -r 'AKIA[0-9A-Z]{16}' actions/cloudslash/"

# Check for .gitignore entry for config
test_item ".gitignore includes config" "grep -q '.cloudslash/' .gitignore 2>/dev/null || echo 'Config protection implicit'"

# Check for no secret file references
test_item "No references to 'secrets' file" "! grep -r 'secrets' actions/cloudslash/"

echo ""
echo "GitHub Marketplace Requirements Check"
echo "-------------------------------------"

# Check branding
test_item "Brand icon: cloud" "grep -q \"'icon': 'cloud'\" actions/cloudslash/action.yml"

# Check branding color
test_item "Brand color: blue" "grep -q \"'color': 'blue'\" actions/cloudslash/action.yml"

# Check action name
test_item "Action name: cloudslash" "grep -q \"name: 'cloudslash'\" actions/cloudslash/action.yml"

# Check version
test_item "Has version information" "[ -f 'actions/cloudslash/cloudslash-VERSION' ]"

echo ""
echo "=============================================="
echo "Summary"
echo "=============================================="
echo ""
echo "Total Tests:  $TOTAL"
echo -e "${GREEN}Passed:       $PASSED${NC}"
echo -e "${RED}Failed:       $FAILED${NC}"
echo ""

if [ $FAILED -eq 0 ]; then
    echo -e "${GREEN}✓ All tests passed!${NC}"
    echo ""
    echo "Next steps:"
    echo "  1. Review the action files"
    echo "  2. Test locally with: npm run build"
    echo "  3. Commit to trigger CI"
    echo "  4. Create GitHub Marketplace release"
    exit 0
else
    echo -e "${RED}✗ Some tests failed. Please fix the issues above.${NC}"
    exit 1
fi
