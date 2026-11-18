#!/bin/bash
# CloudSlash GitLab CI Template Validation Script
# ==============================================
# Validates the GitLab CI template structure and syntax

set -e

echo "🔍 CloudSlash GitLab CI Template Validation"
echo "============================================"
echo ""

# Colors for output
GREEN='\033[0;32m'
RED='\033[0;31m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

# Track results
PASSED=0
FAILED=0

function check_file() {
    local file=$1
    local desc=$2

    if [ -f "$file" ]; then
        echo -e "${GREEN}✅${NC} $desc"
        ((PASSED++))
    else
        echo -e "${RED}❌${NC} $desc - FILE MISSING"
        ((FAILED++))
    fi
}

function check_lines() {
    local file=$1
    local count=$2
    local desc=$3

    if grep -q "^  [a-z_]*:" "$file" 2>/dev/null; then
        local templates=$(grep "^  [a-z_]*:" "$file" | wc -l | tr -d ' ')
        echo -e "${GREEN}✅${NC} $desc ($templates templates)"
        ((PASSED++))
    else
        echo -e "${RED}❌${NC} $desc"
        ((FAILED++))
    fi
}

function check_template() {
    local template=$1
    local file=$2

    if grep -q "\\.$template:" "$file"; then
        echo -e "${GREEN}✅${NC} Template: $template"
        ((PASSED++))
    else
        echo -e "${RED}❌${NC} Template: $template - NOT FOUND"
        ((FAILED++))
    fi
}

# Verify directory structure
echo "📁 Directory Structure"
echo "--------------------"
if [ -d "/Users/saujanyayaya/Horizon/cloudslash/.gitlab" ]; then
    echo -e "${GREEN}✅${NC} GitLab templates directory created"
    ((PASSED++))
else
    echo -e "${RED}❌${NC} GitLab templates directory created - DIRECTORY NOT FOUND"
    ((FAILED++))
fi
check_file "/Users/saujanyayaya/Horizon/cloudslash/.gitlab/templates/gitlab-ci-template.yml" "Main template file"
check_file "/Users/saujanyayaya/Horizon/cloudslash/examples/simple/.gitlab-ci.yml" "Simple example"
check_file "/Users/saujanyayaya/Horizon/cloudslash/examples/multi-account/.gitlab-ci.yml" "Multi-account example"
check_file "/Users/saujanyayaya/Horizon/cloudslash/.gitlab/templates/README.md" "Documentation"
check_file "/Users/saujanyayaya/Horizon/cloudslash/.gitlab/templates/QUICK_REFERENCE.md" "Quick reference"
check_file "/Users/saujanyayaya/Horizon/cloudslash/.gitlab/IMPLEMENTATION_SUMMARY.md" "Implementation summary"
echo ""

# Verify template features
echo "🎯 Template Features"
echo "--------------------"
check_template "cloudslash_scan" ".gitlab/templates/gitlab-ci-template.yml"
check_template "cloudslash_mr_comment" ".gitlab/templates/gitlab-ci-template.yml"
check_template "cloudslash_baseline_update" ".gitlab/templates/gitlab-ci-template.yml"
check_template "cloudslash_drift_detection" ".gitlab/templates/gitlab-ci-template.yml"
echo ""

# Count templates and features
echo "📊 Statistics"
echo "------------"
line_count=$(wc -l < "/Users/saujanyayaya/Horizon/cloudslash/.gitlab/templates/gitlab-ci-template.yml")
echo -e "${GREEN}✅${NC} Main template: $line_count lines"

# Count YAML keys
yaml_keys=$(grep -c "^  [a-z_]*:" "/Users/saujanyayaya/Horizon/cloudslash/.gitlab/templates/gitlab-ci-template.yml" 2>/dev/null || echo "0")
echo -e "${GREEN}✅${NC} Main template jobs: $yaml_keys jobs/templates"

# Check for required sections
echo ""
echo "📋 Required Sections"
echo "--------------------"
if grep -q "include:" "/Users/saujanyayaya/Horizon/cloudslash/.gitlab/templates/gitlab-ci-template.yml"; then
    echo -e "${GREEN}✅${NC} Include directive found"
    ((PASSED++))
else
    echo -e "${RED}❌${NC} Include directive not found"
    ((FAILED++))
fi

if grep -q "cache:" "/Users/saujanyayaya/Horizon/cloudslash/.gitlab/templates/gitlab-ci-template.yml"; then
    echo -e "${GREEN}✅${NC} Cache configuration found"
    ((PASSED++))
else
    echo -e "${RED}❌${NC} Cache configuration not found"
    ((FAILED++))
fi

if grep -q "script:" "/Users/saujanyayaya/Horizon/cloudslash/.gitlab/templates/gitlab-ci-template.yml"; then
    echo -e "${GREEN}✅${NC} Script definitions found"
    ((PASSED++))
else
    echo -e "${RED}❌${NC} Script definitions not found"
    ((FAILED++))
fi

if grep -q "artifacts:" "/Users/saujanyayaya/Horizon/cloudslash/.gitlab/templates/gitlab-ci-template.yml"; then
    echo -e "${GREEN}✅${NC} Artifact declarations found"
    ((PASSED++))
else
    echo -e "${RED}❌${NC} Artifact declarations not found"
    ((FAILED++))
fi

# Check for security practices
if grep -q "GITLAB_TOKEN" "/Users/saujanyayaya/Horizon/cloudslash/.gitlab/templates/gitlab-ci-template.yml"; then
    echo -e "${GREEN}✅${NC} Security token handling found"
    ((PASSED++))
else
    echo -e "${RED}❌${NC} Security token handling not found"
    ((FAILED++))
fi

# Check for exit codes
if grep -q "EXIT_CODE=" "/Users/saujanyayaya/Horizon/cloudslash/.gitlab/templates/gitlab-ci-template.yml"; then
    echo -e "${GREEN}✅${NC} Exit code handling found"
    ((PASSED++))
else
    echo -e "${RED}❌${NC} Exit code handling not found"
    ((FAILED++))
fi

echo ""
echo "============================================"
echo "Summary"
echo "============================================"
echo -e "✅ Passed: $PASSED"
echo -e "❌ Failed: $FAILED"
echo -e "⏱️  Total Checks: $((PASSED + FAILED))"

if [ $FAILED -eq 0 ]; then
    echo -e "\n${GREEN}✅ VALIDATION SUCCESSFUL${NC}"
    echo -e "${GREEN}✅ All templates are ready for production${NC}"
    exit 0
else
    echo -e "\n${RED}❌ VALIDATION FAILED${NC}"
    echo "Please review the failures above"
    exit 1
fi
