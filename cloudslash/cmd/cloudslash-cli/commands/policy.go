// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/snap"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

var PolicyCmd = &cobra.Command{
	Use:   "policy",
	Short: "Policy development and validation tools",
}

var policyValidateCmd = &cobra.Command{
	Use:   "validate <rules.yaml>",
	Short: "Validate CEL policy syntax without running a scan",
	Args:  cobra.ExactArgs(1),
	RunE:  runPolicyValidate,
}

var policyTestCmd = &cobra.Command{
	Use:   "test <rules.yaml>",
	Short: "Dry-run policies against the last scan snapshot",
	Args:  cobra.ExactArgs(1),
	RunE:  runPolicyTest,
}

var policyLintCmd = &cobra.Command{
	Use:   "lint <rules.yaml>",
	Short: "Check policies for common mistakes",
	Args:  cobra.ExactArgs(1),
	RunE:  runPolicyLint,
}

func init() {
	PolicyCmd.AddCommand(policyValidateCmd)
	PolicyCmd.AddCommand(policyTestCmd)
	PolicyCmd.AddCommand(policyLintCmd)
}

// policyRule defines the schema for a single CEL validation rule.
type policyRule struct {
	ID          string   `yaml:"id" json:"id"`
	Description string   `yaml:"description" json:"description"`
	Severity    string   `yaml:"severity" json:"severity"`
	Expression  string   `yaml:"expression" json:"expression"`
	Enforcement string   `yaml:"enforcement" json:"enforcement"`
	Providers   []string `yaml:"providers" json:"providers"`
}

type policyFile struct {
	Version string       `yaml:"version"`
	Rules   []policyRule `yaml:"rules"`
}

func loadPolicyFile(path string) (*policyFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read %s: %w", path, err)
	}
	var pf policyFile
	if err := yaml.Unmarshal(data, &pf); err != nil {
		return nil, fmt.Errorf("invalid YAML: %w", err)
	}
	return &pf, nil
}

func runPolicyValidate(cmd *cobra.Command, args []string) error {
	ok := lipgloss.NewStyle().Foreground(lipgloss.Color("#A8E6CF")).Bold(true)
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#FF6B9D")).Bold(true)
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#9D8FB0"))
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00FF99"))

	fmt.Println(title.Render("POLICY VALIDATOR"))
	fmt.Println()

	pf, err := loadPolicyFile(args[0])
	if err != nil {
		return err
	}

	errors := 0
	for i, rule := range pf.Rules {
		issues := validateRule(rule, i+1)
		if len(issues) == 0 {
			fmt.Printf("  %s Rule %d: %s\n", ok.Render("[OK]"), i+1, rule.ID)
		} else {
			for _, issue := range issues {
				fmt.Printf("  %s Rule %d (%s): %s\n", errStyle.Render("[ERR]"), i+1, rule.ID, issue)
				errors++
			}
		}
	}

	fmt.Println()
	if errors > 0 {
		fmt.Println(errStyle.Render(fmt.Sprintf("  %d errors in %d rules", errors, len(pf.Rules))))
		return fmt.Errorf("validation failed")
	}
	fmt.Println(ok.Render(fmt.Sprintf("  All %d rules valid", len(pf.Rules))))
	fmt.Println(dim.Render(fmt.Sprintf("  File: %s", args[0])))
	return nil
}

func validateRule(r policyRule, idx int) []string {
	var issues []string
	if r.ID == "" {
		issues = append(issues, "missing 'id' field")
	}
	if r.Expression == "" {
		issues = append(issues, "missing 'expression' field")
	}
	if r.Severity == "" {
		issues = append(issues, "missing 'severity' field")
	} else if r.Severity != "critical" && r.Severity != "warning" && r.Severity != "info" {
		issues = append(issues, fmt.Sprintf("invalid severity %q (expected critical/warning/info)", r.Severity))
	}
	if r.Enforcement != "" && r.Enforcement != "block" && r.Enforcement != "warn" && r.Enforcement != "audit" {
		issues = append(issues, fmt.Sprintf("invalid enforcement %q (expected block/warn/audit)", r.Enforcement))
	}

	// Catch common CEL mistakes via syntax heuristics before passing to the engine.
	if r.Expression != "" {
		if !strings.Contains(r.Expression, "node") && !strings.Contains(r.Expression, "resource") {
			issues = append(issues, "expression doesn't reference 'node' or 'resource' — may be a no-op")
		}
		// Ensure parenthesis are balanced to avoid compilation errors downstream.
		depth := 0
		for _, ch := range r.Expression {
			if ch == '(' {
				depth++
			} else if ch == ')' {
				depth--
			}
			if depth < 0 {
				issues = append(issues, "unbalanced parentheses in expression")
				break
			}
		}
		if depth > 0 {
			issues = append(issues, "unclosed parenthesis in expression")
		}
	}
	return issues
}

func runPolicyTest(cmd *cobra.Command, args []string) error {
	ok := lipgloss.NewStyle().Foreground(lipgloss.Color("#A8E6CF")).Bold(true)
	warnStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#F5A623")).Bold(true)
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#FF6B9D")).Bold(true)
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#9D8FB0"))
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00FF99"))

	fmt.Println(title.Render("POLICY DRY-RUN"))
	fmt.Println()

	pf, err := loadPolicyFile(args[0])
	if err != nil {
		return err
	}

	// Retrieve the latest infrastructure state to test policies against real data.
	home, _ := os.UserHomeDir()
	cacheDir := filepath.Join(home, ".cloudslash")
	g, meta, err := snap.Load(cacheDir)
	if err != nil {
		return fmt.Errorf("failed to load snapshot: %w", err)
	}
	if g == nil {
		return fmt.Errorf("no snapshot available — run a scan first")
	}

	fmt.Printf("  Evaluating %d rules against %d nodes\n", len(pf.Rules), meta.NodeCount)
	fmt.Printf("  %s\n\n", dim.Render(fmt.Sprintf("Snapshot from %s", meta.SavedAt.Format("2006-01-02 15:04"))))

	// Temporarily simulate evaluation via keyword matching until full CEL compilation is wired in.
	totalMatches := 0
	for _, rule := range pf.Rules {
		matches := 0
		for n := range g.GetNodes() {
			if matchesRule(rule, n.Properties, n.Cost) {
				matches++
			}
		}
		totalMatches += matches

		badge := ok.Render("[PASS]")
		if matches > 0 && rule.Enforcement == "block" {
			badge = errStyle.Render("[BLOCK]")
		} else if matches > 0 {
			badge = warnStyle.Render("[WARN]")
		}

		fmt.Printf("  %s %-30s %s\n", badge, rule.ID,
			dim.Render(fmt.Sprintf("%d nodes matched", matches)))
	}

	fmt.Println()
	fmt.Printf("  Total: %d rule matches across %d nodes\n", totalMatches, meta.NodeCount)
	return nil
}

// matchesRule applies a loose heuristic check to see if rule criteria intersect with node properties.
func matchesRule(rule policyRule, props map[string]interface{}, cost float64) bool {
	expr := strings.ToLower(rule.Expression)

	// Cost-based rules.
	if strings.Contains(expr, "cost") && strings.Contains(expr, ">") {
		if cost > 0 {
			return true
		}
	}

	// Property-based rules.
	for key := range props {
		if strings.Contains(expr, strings.ToLower(key)) {
			return true
		}
	}

	return false
}

func runPolicyLint(cmd *cobra.Command, args []string) error {
	ok := lipgloss.NewStyle().Foreground(lipgloss.Color("#A8E6CF")).Bold(true)
	warnStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#F5A623")).Bold(true)
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#9D8FB0"))
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00FF99"))

	fmt.Println(title.Render("POLICY LINTER"))
	fmt.Println()

	pf, err := loadPolicyFile(args[0])
	if err != nil {
		return err
	}

	warnings := 0

	// Identify colliding rule IDs to prevent overwrites during engine enforcement.
	seenIDs := make(map[string]int)
	for i, rule := range pf.Rules {
		if prev, exists := seenIDs[rule.ID]; exists {
			fmt.Printf("  %s Duplicate rule ID %q (rules %d and %d)\n",
				warnStyle.Render("[LINT]"), rule.ID, prev+1, i+1)
			warnings++
		}
		seenIDs[rule.ID] = i
	}

	for i, rule := range pf.Rules {
		// Missing enforcement mode.
		if rule.Enforcement == "" {
			fmt.Printf("  %s Rule %d (%s): missing enforcement mode (default: audit)\n",
				warnStyle.Render("[LINT]"), i+1, rule.ID)
			warnings++
		}

		// Missing description.
		if rule.Description == "" {
			fmt.Printf("  %s Rule %d (%s): missing description\n",
				warnStyle.Render("[LINT]"), i+1, rule.ID)
			warnings++
		}

		// Very short expression (likely incomplete).
		if len(rule.Expression) < 10 {
			fmt.Printf("  %s Rule %d (%s): expression is very short — may be incomplete\n",
				warnStyle.Render("[LINT]"), i+1, rule.ID)
			warnings++
		}

		// Expression uses string literals without quotes.
		if strings.Contains(rule.Expression, "==") && !strings.Contains(rule.Expression, "\"") && !strings.Contains(rule.Expression, "'") {
			fmt.Printf("  %s Rule %d (%s): string comparison without quotes\n",
				warnStyle.Render("[LINT]"), i+1, rule.ID)
			warnings++
		}

		// Conflicting logic patterns.
		if strings.Contains(rule.Expression, "> 0") && strings.Contains(rule.Expression, "< 0") {
			fmt.Printf("  %s Rule %d (%s): contradictory conditions (> 0 AND < 0)\n",
				warnStyle.Render("[LINT]"), i+1, rule.ID)
			warnings++
		}
	}

	fmt.Println()
	if warnings > 0 {
		fmt.Println(warnStyle.Render(fmt.Sprintf("  %d lint warnings", warnings)))
	} else {
		fmt.Println(ok.Render(fmt.Sprintf("  %d rules — no issues found", len(pf.Rules))))
	}
	fmt.Println(dim.Render(fmt.Sprintf("  File: %s", args[0])))
	return nil
}
