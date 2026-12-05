// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/policy"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/DrSkyle/cloudslash/v2/pkg/snap"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
)

var (
	policyTestDemo  bool
	policyTestJSON  bool
	policyInitForce bool
)

var PolicyCmd = &cobra.Command{
	Use:   "policy",
	Short: "Manage, validate, and test CEL policy rules",
	Long: `Author, validate, list, and test Common Expression Language (CEL) policies.

Policies placed in ~/.cloudslash/policies/*.yaml (or installed policy packs)
are automatically compiled and evaluated on every 'cs scan' and 'cs tui' scan.`,
}

var policyInitCmd = &cobra.Command{
	Use:   "init",
	Short: "Create a starter CEL policy pack in ~/.cloudslash/policies/default.yaml",
	RunE:  runPolicyInit,
}

var policyListCmd = &cobra.Command{
	Use:   "list",
	Short: "List all active policy files and compiled CEL rules",
	RunE:  runPolicyList,
}

var policyValidateCmd = &cobra.Command{
	Use:   "validate <rules.yaml>",
	Short: "Compile and type-check CEL policy rules without running a scan",
	Args:  cobra.ExactArgs(1),
	RunE:  runPolicyValidate,
}

var policyTestCmd = &cobra.Command{
	Use:   "test <rules.yaml>",
	Short: "Compile and evaluate CEL policies against the latest scan snapshot (or --demo)",
	Args:  cobra.ExactArgs(1),
	RunE:  runPolicyTest,
}

var policyLintCmd = &cobra.Command{
	Use:   "lint <rules.yaml>",
	Short: "Check policies for duplicate IDs, missing metadata, and CEL issues",
	Args:  cobra.ExactArgs(1),
	RunE:  runPolicyLint,
}

func init() {
	policyInitCmd.Flags().BoolVar(&policyInitForce, "force", false, "Overwrite existing ~/.cloudslash/policies/default.yaml")
	policyTestCmd.Flags().BoolVar(&policyTestDemo, "demo", false, "Evaluate policies against the synthetic demo graph instead of ~/.cloudslash/graph.snap")
	policyTestCmd.Flags().BoolVar(&policyTestJSON, "json", false, "Emit machine-readable JSON policy test report")

	PolicyCmd.AddCommand(policyInitCmd)
	PolicyCmd.AddCommand(policyListCmd)
	PolicyCmd.AddCommand(policyValidateCmd)
	PolicyCmd.AddCommand(policyTestCmd)
	PolicyCmd.AddCommand(policyLintCmd)
}

const starterPolicyYAML = `# CloudSlash CEL Policy Pack
# Loaded automatically on every 'cs scan' and 'cs tui' live scan.
#
# Available CEL variables per graph node:
#   id (string)            Canonical CRN (e.g. "crn:devi:aws:us-east-1:ec2:volume:123:vol-abc")
#   kind (string)          Resource type/kind
#   provider (string)      Lowercase provider ("aws", "gcp", "github", ...)
#   region (string)        Lowercase region/scope ("us-east-1", "global", ...)
#   cost (double)          Estimated monthly cost in USD
#   is_waste (bool)        Whether plugin heuristics already flagged waste
#   tags (map<string,string>)  Resource tags
#   traits (list<string>)  Graph traits
#   props (map<string,dyn>)    Full JSON properties map emitted by the plugin
#   node (map<string,dyn>)     Alias map containing all fields above
version: "1"
rules:
  - id: protect-pii-data
    description: Block automated deletion or mutation of resources classified as PII
    severity: critical
    enforcement: block
    priority: 100
    expression: "'data_classification' in props && string(props.data_classification) == 'PII'"

  - id: flag-high-cost-untagged
    description: Flag resources costing over $100/mo with no owner or team tag
    severity: warning
    enforcement: warn
    priority: 60
    expression: "cost > 100.0 && !('owner' in tags) && !('team' in tags)"

  - id: flag-unattached-storage
    description: Flag storage volumes left in an unattached 'available' state
    severity: warning
    enforcement: warn
    priority: 50
    expression: "('State' in props && string(props.State) == 'available') || ('state' in props && string(props.state) == 'available')"

  - id: audit-expensive-resources
    description: Audit any single resource exceeding $500/mo
    severity: info
    enforcement: audit
    priority: 20
    expression: "cost >= 500.0"
`

func runPolicyInit(cmd *cobra.Command, args []string) error {
	ok := lipgloss.NewStyle().Foreground(lipgloss.Color("#4E876A")).Bold(true)
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#71717A"))
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#F4F4F5"))

	dir := policy.DefaultPolicyDir()
	if dir == "" {
		return fmt.Errorf("cannot determine home directory")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create policy directory: %w", err)
	}
	dest := filepath.Join(dir, "default.yaml")
	if !policyInitForce {
		if _, err := os.Stat(dest); err == nil {
			return fmt.Errorf("%s already exists (pass --force to overwrite)", dest)
		}
	}
	if err := os.WriteFile(dest, []byte(starterPolicyYAML), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", dest, err)
	}

	fmt.Println(title.Render("POLICY PACK INITIALIZED"))
	fmt.Println()
	fmt.Printf("  %s Wrote %s (4 CEL rules)\n", ok.Render("✓"), dest)
	fmt.Println()
	fmt.Println(dim.Render("  Next steps:"))
	fmt.Println(dim.Render("    cs policy validate " + dest))
	fmt.Println(dim.Render("    cs policy test " + dest + " --demo"))
	fmt.Println(dim.Render("    cs policy list"))
	return nil
}

func runPolicyList(cmd *cobra.Command, args []string) error {
	ok := lipgloss.NewStyle().Foreground(lipgloss.Color("#4E876A")).Bold(true)
	warnStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#C29B38")).Bold(true)
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#B35446")).Bold(true)
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#71717A"))
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#F4F4F5"))

	fmt.Println(title.Render("ACTIVE CEL POLICIES"))
	fmt.Println()

	sources, allRules, err := policy.LoadActivePolicies(config.RulesFile)
	if err != nil {
		return err
	}
	if len(allRules) == 0 {
		fmt.Println(dim.Render("  No active policy files found in ~/.cloudslash/policies/"))
		fmt.Println(dim.Render("  Run `cs policy init` to create a starter CEL policy pack."))
		return nil
	}

	eng, err := policy.NewCELEngine()
	if err != nil {
		return err
	}

	for _, src := range sources {
		fmt.Printf("  %s %s (%d rules)\n", ok.Render("●"), src.Path, len(src.Rules))
		for _, r := range src.Rules {
			badge := warnStyle.Render("[WARN]")
			switch r.Action {
			case "block":
				badge = errStyle.Render("[BLOCK]")
			case "audit":
				badge = dim.Render("[AUDIT]")
			}
			status := ""
			if cErr := eng.Compile([]policy.DynamicRule{r}); cErr != nil {
				status = " " + errStyle.Render("INVALID: "+cErr.Error())
			}
			fmt.Printf("    %s %-28s %s%s\n", badge, r.ID, dim.Render(r.Condition), status)
		}
		fmt.Println()
	}

	fmt.Printf("  Total: %d active CEL rule(s) across %d file(s)\n", len(allRules), len(sources))
	return nil
}

func runPolicyValidate(cmd *cobra.Command, args []string) error {
	ok := lipgloss.NewStyle().Foreground(lipgloss.Color("#4E876A")).Bold(true)
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#B35446")).Bold(true)
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#71717A"))
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#F4F4F5"))

	fmt.Println(title.Render("CEL POLICY VALIDATOR"))
	fmt.Println()

	rules, err := policy.LoadRulesFromFile(args[0])
	if err != nil {
		return err
	}
	if len(rules) == 0 {
		return fmt.Errorf("no rules found in %s", args[0])
	}

	eng, err := policy.NewCELEngine()
	if err != nil {
		return err
	}

	errCount := 0
	for i, rule := range rules {
		issues := validatePolicyRule(eng, rule)
		if len(issues) == 0 {
			fmt.Printf("  %s Rule %d: %-28s %s\n", ok.Render("[OK]"), i+1, rule.ID, dim.Render(rule.Condition))
		} else {
			for _, issue := range issues {
				fmt.Printf("  %s Rule %d (%s): %s\n", errStyle.Render("[ERR]"), i+1, rule.ID, issue)
				errCount++
			}
		}
	}

	fmt.Println()
	if errCount > 0 {
		fmt.Println(errStyle.Render(fmt.Sprintf("  %d error(s) in %d rule(s)", errCount, len(rules))))
		return fmt.Errorf("CEL policy validation failed")
	}
	fmt.Println(ok.Render(fmt.Sprintf("  All %d CEL rule(s) compiled and type-checked", len(rules))))
	fmt.Println(dim.Render(fmt.Sprintf("  File: %s", args[0])))
	return nil
}

func validatePolicyRule(eng *policy.CELEngine, r policy.DynamicRule) []string {
	var issues []string
	if strings.TrimSpace(r.ID) == "" {
		issues = append(issues, "missing 'id' field")
	}
	if strings.TrimSpace(r.Condition) == "" {
		issues = append(issues, "missing 'expression' (or 'condition') field")
	}
	if r.Severity != "" && r.Severity != "critical" && r.Severity != "warning" && r.Severity != "info" {
		issues = append(issues, fmt.Sprintf("invalid severity %q (expected critical/warning/info)", r.Severity))
	}
	if r.Action != "" && r.Action != "block" && r.Action != "warn" && r.Action != "audit" && r.Action != "approve" {
		issues = append(issues, fmt.Sprintf("invalid enforcement/action %q (expected block/warn/audit)", r.Action))
	}
	if strings.TrimSpace(r.Condition) != "" {
		if err := eng.Compile([]policy.DynamicRule{r}); err != nil {
			issues = append(issues, err.Error())
		}
	}
	return issues
}

func runPolicyTest(cmd *cobra.Command, args []string) error {
	ok := lipgloss.NewStyle().Foreground(lipgloss.Color("#4E876A")).Bold(true)
	warnStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#C29B38")).Bold(true)
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#B35446")).Bold(true)
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#71717A"))
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#F4F4F5"))

	if !policyTestJSON {
		fmt.Println(title.Render("CEL POLICY DRY-RUN"))
		fmt.Println()
	}

	rules, err := policy.LoadRulesFromFile(args[0])
	if err != nil {
		return err
	}
	if len(rules) == 0 {
		return fmt.Errorf("no rules found in %s", args[0])
	}

	eng, err := policy.NewCELEngine()
	if err != nil {
		return err
	}
	if err := eng.Compile(rules); err != nil {
		return fmt.Errorf("CEL compilation failed: %w", err)
	}

	var g *graph.Graph
	var sourceLabel string
	if policyTestDemo {
		demoGraph, runErr := buildSilentDemoGraph(cmd.Context())
		if runErr != nil {
			return runErr
		}
		g = demoGraph
		sourceLabel = "Synthetic demo graph (--demo)"
	} else {
		home, _ := os.UserHomeDir()
		cacheDir := filepath.Join(home, ".cloudslash")
		loaded, meta, loadErr := snap.Load(cacheDir)
		if loadErr != nil {
			return fmt.Errorf("failed to load snapshot: %w", loadErr)
		}
		if loaded == nil {
			return fmt.Errorf("no snapshot available — run 'cs scan' / 'cs tui' first, or pass --demo")
		}
		g = loaded
		sourceLabel = fmt.Sprintf("Snapshot from %s", meta.SavedAt.Format("2006-01-02 15:04"))
	}

	nodeCount := 0
	ruleMatches := make(map[string][]string, len(rules))
	ctx := context.Background()

	g.Mu.RLock()
	for n := range g.GetNodes() {
		nodeCount++
		evalCtx := policy.EvalContextFromNode(n)
		matched, evalErr := eng.Evaluate(ctx, evalCtx)
		if evalErr != nil {
			continue
		}
		for _, m := range matched {
			ruleMatches[m.ID] = append(ruleMatches[m.ID], evalCtx.ID)
		}
	}
	g.Mu.RUnlock()

	if policyTestJSON {
		type jsonRuleResult struct {
			ID          string   `json:"id"`
			Action      string   `json:"action"`
			Severity    string   `json:"severity"`
			Expression  string   `json:"expression"`
			MatchCount  int      `json:"match_count"`
			SampleCRNs  []string `json:"sample_crns,omitempty"`
		}
		out := struct {
			File       string           `json:"file"`
			Source     string           `json:"source"`
			NodeCount  int              `json:"node_count"`
			TotalMatch int              `json:"total_matches"`
			Rules      []jsonRuleResult `json:"rules"`
		}{
			File:      args[0],
			Source:    sourceLabel,
			NodeCount: nodeCount,
		}
		for _, r := range rules {
			crns := ruleMatches[r.ID]
			out.TotalMatch += len(crns)
			sample := crns
			if len(sample) > 10 {
				sample = sample[:10]
			}
			out.Rules = append(out.Rules, jsonRuleResult{
				ID:         r.ID,
				Action:     r.Action,
				Severity:   r.Severity,
				Expression: r.Condition,
				MatchCount: len(crns),
				SampleCRNs: sample,
			})
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(out)
	}

	fmt.Printf("  Evaluating %d compiled CEL rule(s) against %d node(s)\n", len(rules), nodeCount)
	fmt.Printf("  %s\n\n", dim.Render(sourceLabel))

	totalMatches := 0
	for _, rule := range rules {
		crns := ruleMatches[rule.ID]
		totalMatches += len(crns)

		badge := ok.Render("[PASS] ")
		if len(crns) > 0 && rule.Action == "block" {
			badge = errStyle.Render("[BLOCK]")
		} else if len(crns) > 0 && rule.Action == "audit" {
			badge = dim.Render("[AUDIT]")
		} else if len(crns) > 0 {
			badge = warnStyle.Render("[WARN] ")
		}

		fmt.Printf("  %s %-28s %s\n", badge, rule.ID,
			dim.Render(fmt.Sprintf("%d node(s) matched", len(crns))))
		limit := 3
		if len(crns) < limit {
			limit = len(crns)
		}
		for _, crn := range crns[:limit] {
			fmt.Printf("            %s\n", dim.Render("→ "+crn))
		}
		if len(crns) > limit {
			fmt.Printf("            %s\n", dim.Render(fmt.Sprintf("… and %d more", len(crns)-limit)))
		}
	}

	fmt.Println()
	fmt.Printf("  Total: %d CEL rule match(es) across %d node(s)\n", totalMatches, nodeCount)
	return nil
}

func runPolicyLint(cmd *cobra.Command, args []string) error {
	ok := lipgloss.NewStyle().Foreground(lipgloss.Color("#4E876A")).Bold(true)
	warnStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#C29B38")).Bold(true)
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#B35446")).Bold(true)
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#F4F4F5"))

	fmt.Println(title.Render("CEL POLICY LINTER"))
	fmt.Println()

	rules, err := policy.LoadRulesFromFile(args[0])
	if err != nil {
		return err
	}

	eng, err := policy.NewCELEngine()
	if err != nil {
		return err
	}

	warnings := 0
	seenIDs := make(map[string]int)
	for i, rule := range rules {
		if prev, exists := seenIDs[rule.ID]; exists {
			fmt.Printf("  %s Duplicate rule ID %q (rules %d and %d)\n",
				warnStyle.Render("[LINT]"), rule.ID, prev+1, i+1)
			warnings++
		}
		seenIDs[rule.ID] = i

		if err := eng.Compile([]policy.DynamicRule{rule}); err != nil {
			fmt.Printf("  %s Rule %d (%s): CEL compile error: %v\n",
				errStyle.Render("[ERR] "), i+1, rule.ID, err)
			warnings++
		}
		if strings.TrimSpace(rule.Description) == "" {
			fmt.Printf("  %s Rule %d (%s): missing description/message\n",
				warnStyle.Render("[LINT]"), i+1, rule.ID)
			warnings++
		}
		if strings.Contains(rule.Condition, "> 0") && strings.Contains(rule.Condition, "< 0") {
			fmt.Printf("  %s Rule %d (%s): contradictory conditions (> 0 AND < 0)\n",
				warnStyle.Render("[LINT]"), i+1, rule.ID)
			warnings++
		}
	}

	fmt.Println()
	if warnings > 0 {
		fmt.Println(warnStyle.Render(fmt.Sprintf("  %d lint issue(s)", warnings)))
	} else {
		fmt.Println(ok.Render(fmt.Sprintf("  All %d rule(s) passed CEL compilation and lint checks", len(rules))))
	}
	return nil
}

// buildSilentDemoGraph builds the synthetic 10,730-node demo graph without
// leaking mock/slog output onto stdout (critical for --json and MCP stdio).
func buildSilentDemoGraph(ctx context.Context) (*graph.Graph, error) {
	origStdout := os.Stdout
	origLogOut := log.Writer()
	origSlog := slog.Default()
	if devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0); err == nil {
		os.Stdout = devNull
		defer func() {
			os.Stdout = origStdout
			_ = devNull.Close()
		}()
	}
	log.SetOutput(io.Discard)
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer func() {
		log.SetOutput(origLogOut)
		slog.SetDefault(origSlog)
	}()

	cfg := config
	cfg.MockMode = true
	cfg.Headless = true
	cfg.JsonLogs = true
	e, err := engine.New(ctx, engine.WithConfig(cfg), engine.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))))
	if err != nil {
		return nil, fmt.Errorf("failed to initialize demo graph: %w", err)
	}
	_, g, _, runErr := e.Run(ctx)
	if runErr != nil && runErr != engine.ErrPartialResult {
		return nil, fmt.Errorf("demo graph build failed: %w", runErr)
	}
	return g, nil
}
