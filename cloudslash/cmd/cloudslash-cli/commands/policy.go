// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/policy"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/DrSkyle/cloudslash/v2/pkg/snap"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

var (
	policyTestJSON        bool
	policyTestSnapshot    string
	policyTestFixtures    string
	policyTestFailOnBlock bool
	policyInitForce       bool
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
	Short: "Compile and evaluate CEL policies against a snapshot or fixture file",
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
	policyTestCmd.Flags().BoolVar(&policyTestJSON, "json", false, "Emit machine-readable JSON policy test report")
	policyTestCmd.Flags().StringVar(&policyTestSnapshot, "snapshot", "", "Evaluate against a snapshot file (.json or gob .snap) instead of ~/.cloudslash/graph.snap")
	policyTestCmd.Flags().StringVar(&policyTestFixtures, "fixtures", "", "Evaluate against a YAML fixture test file (tests.yaml)")
	policyTestCmd.Flags().BoolVar(&policyTestFailOnBlock, "fail-on-block", false, "Exit non-zero if any blocking rule matches one or more nodes in the snapshot")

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
	fmt.Println(dim.Render("    cs policy test " + dest))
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

type policyFixtureFile struct {
	Cases []policyFixtureCase `yaml:"cases"`
}

type policyFixtureCase struct {
	Name     string            `yaml:"name"`
	Rule     string            `yaml:"rule"`
	Hit      bool              `yaml:"hit"`
	Cost     float64           `yaml:"cost"`
	Provider string            `yaml:"provider"`
	Kind     string            `yaml:"kind"`
	Region   string            `yaml:"region"`
	Tags     map[string]string `yaml:"tags"`
	Props    map[string]any    `yaml:"props"`
}

type policyFixtureResult struct {
	Name     string `json:"name"`
	Rule     string `json:"rule"`
	Expected bool   `json:"expected"`
	Matched  bool   `json:"matched"`
	Pass     bool   `json:"pass"`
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

	runSnapshot := policyTestFixtures == "" || policyTestSnapshot != ""
	runFixtures := policyTestFixtures != ""

	var fixtureResults []policyFixtureResult
	fixtureFailed := 0
	if runFixtures {
		raw, err := os.ReadFile(policyTestFixtures)
		if err != nil {
			return fmt.Errorf("failed to read fixtures %s: %w", policyTestFixtures, err)
		}
		var fx policyFixtureFile
		if err := yaml.Unmarshal(raw, &fx); err != nil {
			return fmt.Errorf("failed to parse fixtures %s: %w", policyTestFixtures, err)
		}
		if len(fx.Cases) == 0 {
			return fmt.Errorf("no test cases found in %s", policyTestFixtures)
		}
		ruleByID := make(map[string]policy.DynamicRule, len(rules))
		for _, r := range rules {
			ruleByID[r.ID] = r
		}
		ctx := context.Background()
		for _, tc := range fx.Cases {
			provider := strings.ToLower(strings.TrimSpace(tc.Provider))
			if provider == "" {
				if r, exists := ruleByID[tc.Rule]; exists && len(r.Providers) > 0 {
					provider = r.Providers[0]
				}
			}
			kind := strings.TrimSpace(tc.Kind)
			if kind == "" {
				kind = "any"
			}
			region := strings.TrimSpace(tc.Region)
			if region == "" {
				region = "global"
			}
			evalCtx := policy.EvaluationContext{
				ID:       "fixture:" + tc.Name,
				Kind:     kind,
				Provider: provider,
				Region:   region,
				Cost:     tc.Cost,
				Tags:     tc.Tags,
				Props:    tc.Props,
			}
			matches, evalErr := eng.Evaluate(ctx, evalCtx)
			if evalErr != nil {
				return fmt.Errorf("fixture %q evaluation failed: %w", tc.Name, evalErr)
			}
			matched := false
			for _, m := range matches {
				if m.ID == tc.Rule {
					matched = true
					break
				}
			}
			pass := matched == tc.Hit
			if !pass {
				fixtureFailed++
			}
			fixtureResults = append(fixtureResults, policyFixtureResult{
				Name:     tc.Name,
				Rule:     tc.Rule,
				Expected: tc.Hit,
				Matched:  matched,
				Pass:     pass,
			})
		}
	}

	var (
		sourceLabel  string
		nodeCount    int
		totalMatches int
		ruleMatches  map[string][]string
		blockedRules []string
	)
	if runSnapshot {
		var (
			g       *graph.Graph
			meta    *snap.Metadata
			loadErr error
		)
		if policyTestSnapshot != "" {
			if strings.EqualFold(filepath.Ext(policyTestSnapshot), ".json") {
				g, meta, loadErr = snap.LoadJSONFile(policyTestSnapshot)
			} else {
				g, meta, loadErr = snap.LoadFile(policyTestSnapshot)
			}
			if loadErr != nil {
				return fmt.Errorf("failed to load snapshot %s: %w", policyTestSnapshot, loadErr)
			}
			sourceLabel = fmt.Sprintf("Snapshot file %s", policyTestSnapshot)
			if meta != nil && !meta.SavedAt.IsZero() {
				sourceLabel = fmt.Sprintf("Snapshot file %s (%s)", policyTestSnapshot, meta.SavedAt.Format("2006-01-02 15:04"))
			}
		} else {
			home, _ := os.UserHomeDir()
			cacheDir := filepath.Join(home, ".cloudslash")
			g, meta, loadErr = snap.Load(cacheDir)
			if loadErr != nil {
				return fmt.Errorf("failed to load snapshot: %w", loadErr)
			}
			if g == nil {
				return fmt.Errorf("no snapshot available: run 'cs scan' or pass --snapshot <path>")
			}
			sourceLabel = fmt.Sprintf("Snapshot from %s", meta.SavedAt.Format("2006-01-02 15:04"))
		}

		ruleMatches = make(map[string][]string, len(rules))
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

		for _, r := range rules {
			crns := ruleMatches[r.ID]
			totalMatches += len(crns)
			if len(crns) > 0 && r.Action == "block" {
				blockedRules = append(blockedRules, fmt.Sprintf("%s (%d)", r.ID, len(crns)))
			}
		}
	}

	if policyTestJSON {
		type jsonRuleResult struct {
			ID         string   `json:"id"`
			Action     string   `json:"action"`
			Severity   string   `json:"severity"`
			Expression string   `json:"expression"`
			MatchCount int      `json:"match_count"`
			SampleCRNs []string `json:"sample_crns,omitempty"`
		}
		out := struct {
			File           string                `json:"file"`
			Source         string                `json:"source,omitempty"`
			NodeCount      int                   `json:"node_count"`
			TotalMatch     int                   `json:"total_matches"`
			Rules          []jsonRuleResult      `json:"rules,omitempty"`
			Fixtures       []policyFixtureResult `json:"fixtures,omitempty"`
			FixturesFailed int                   `json:"fixtures_failed,omitempty"`
		}{
			File:           args[0],
			Source:         sourceLabel,
			NodeCount:      nodeCount,
			TotalMatch:     totalMatches,
			Fixtures:       fixtureResults,
			FixturesFailed: fixtureFailed,
		}
		if runSnapshot {
			for _, r := range rules {
				crns := ruleMatches[r.ID]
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
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(out); err != nil {
			return err
		}
	} else {
		if runFixtures {
			fmt.Printf("  Evaluating %d fixture case(s) from %s\n\n", len(fixtureResults), policyTestFixtures)
			for _, fr := range fixtureResults {
				if fr.Pass {
					fmt.Printf("  %s %-32s %s\n", ok.Render("[PASS]"), fr.Name, dim.Render(fmt.Sprintf("rule=%s hit=%v", fr.Rule, fr.Matched)))
				} else {
					fmt.Printf("  %s %-32s %s\n", errStyle.Render("[FAIL]"), fr.Name, dim.Render(fmt.Sprintf("rule=%s matched=%v want=%v", fr.Rule, fr.Matched, fr.Expected)))
				}
			}
			fmt.Println()
		}

		if runSnapshot {
			fmt.Printf("  Evaluating %d compiled CEL rule(s) against %d node(s)\n", len(rules), nodeCount)
			fmt.Printf("  %s\n\n", dim.Render(sourceLabel))

			for _, rule := range rules {
				crns := ruleMatches[rule.ID]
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
		}
	}

	if fixtureFailed > 0 {
		return fmt.Errorf("%d policy fixture case(s) failed", fixtureFailed)
	}
	if policyTestFailOnBlock && len(blockedRules) > 0 {
		return fmt.Errorf("blocking policy rule(s) matched: %s", strings.Join(blockedRules, ", "))
	}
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
