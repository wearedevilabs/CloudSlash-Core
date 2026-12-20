// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/waste"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/DrSkyle/cloudslash/v2/pkg/ops"
	"github.com/DrSkyle/cloudslash/v2/pkg/snap"
	"github.com/DrSkyle/cloudslash/v2/pkg/telemetry"
	"github.com/spf13/cobra"
)

var (
	scanFormat         string
	scanFailOn         string
	scanTimeout        string
	scanOutput         string
	scanPlanFile       string
	scanStreamJSON     bool
	scanWaste          bool
	scanMaxCost        float64
	scanAllowUnsigned  bool
	scanParallel       bool
	scanRegion         string
	scanProjectID      string
	scanSubscriptionID string
	scanPlugins        []string
)

// ScanCmd triggers the CI/CD-native shift-left analyzer. It cascades through
// discovery, pattern recognition, and formal verification, intentionally returning
// non-zero exit codes when violations breach thresholds to break the build.
var ScanCmd = &cobra.Command{
	Use:   "scan",
	Short: "Shift-left infrastructure scanner for CI/CD and local use",
	Long: `Runs the full CloudSlash analysis pipeline in headless mode.

Discovers cloud resources via the gRPC plugin system,
runs all heuristic engines, evaluates CEL policies, performs formal reachability
verification, and produces a structured report.

Output formats:
  table        Human-readable terminal output (default)
  json         Machine-readable JSON for programmatic consumption
  github-pr    Markdown table suitable for GitHub PR comments
  sarif        SARIF 2.1.0 for GitHub Advanced Security and compatible platforms
  github-actions  GitHub Actions annotations (::warning::, ::error::)

Exit codes:
  0  All findings are below the --fail-on threshold
  1  Findings exceed the --fail-on threshold (use for CI gating)

Examples:
  cs scan                                    # Scan all active plugins, table output
  cs scan -p aws                             # Run only a specific plugin
  cs scan -p aws,gcp                         # Run a subset of plugins
  cs scan --format=json                      # Machine-readable output
  cs scan --format=sarif                     # GitHub Advanced Security
  cs scan --format=github-pr                 # Markdown for PR comments
  cs scan --fail-on=critical                 # Exit 1 on critical findings
  cs scan --fail-on=warning --rules p.yaml   # Strict CEL policy gate
  cs scan --plan=tfplan.json                 # Shift-left Terraform plan diff scan`,
	Run: runScan,
}

func init() {
	ScanCmd.Flags().StringVar(&scanFormat, "format", "table", "Output format: table, json, github-pr, sarif, github-actions")
	ScanCmd.Flags().StringVar(&scanFailOn, "fail-on", "none", "Exit non-zero on findings at this severity: critical, warning, none")
	ScanCmd.Flags().StringVar(&scanTimeout, "timeout", "10m", "Maximum scan duration (e.g. 5m, 30s)")
	ScanCmd.Flags().StringVar(&scanOutput, "output", "", "Write output to file instead of stdout (e.g. results.sarif)")
	ScanCmd.Flags().StringVar(&scanPlanFile, "plan", "", "Path to terraform show -json output for plan-based scanning")
	ScanCmd.Flags().BoolVar(&scanStreamJSON, "json", false, "Stream findings as newline-delimited JSON (alias for --format=json)")
	ScanCmd.Flags().BoolVar(&scanWaste, "waste", false, "Find and rank idle/waste resources by safe-delete savings")
	ScanCmd.Flags().BoolVar(&scanAllowUnsigned, "allow-unsigned", false, "Allow execution of unsigned plugins (SECURITY RISK)")
	ScanCmd.Flags().Float64Var(&scanMaxCost, "max-cost", 0, "Maximum monthly cost budget for --fail-on=cost")
	ScanCmd.Flags().BoolVar(&scanParallel, "parallel", false, "Enable parallel scanning across regions and providers")
	ScanCmd.Flags().StringVar(&scanRegion, "region", "", "Comma-separated regions to scan (passed through to the provider plugin; empty = plugin default)")
	ScanCmd.Flags().StringSliceVarP(&scanPlugins, "plugin", "p", nil, "Only run specific plugin(s), e.g. -p aws or -p aws,gcp (default: all active plugins)")
	ScanCmd.Flags().StringVar(&scanProjectID, "project-id", "", "Deprecated: use --set <plugin>.project_id=<value>")
	ScanCmd.Flags().StringVar(&scanSubscriptionID, "subscription-id", "", "Deprecated: use --set <plugin>.subscription_id=<value>")
	_ = ScanCmd.Flags().MarkDeprecated("project-id", "use --set <plugin>.project_id=<value>")
	_ = ScanCmd.Flags().MarkDeprecated("subscription-id", "use --set <plugin>.subscription_id=<value>")
}

func runScan(cmd *cobra.Command, args []string) {
	// Enforce strict timeouts so stuck cloud APIs don't block CI runners forever.
	timeout, err := time.ParseDuration(scanTimeout)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Invalid --timeout value %q: %v\n", scanTimeout, err)
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	// Catch termination signals to flush partial results before dying.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		cancel()
	}()

	// Force headless mode and JSON logs here to prevent TUI escape sequences from corrupting CI output.
	cfg := engine.Config{
		Region:               scanRegion,
		TFStatePath:          config.TFStatePath,
		RequiredTags:         config.RequiredTags,
		SlackWebhook:         config.SlackWebhook,
		Headless:             true,
		Verbose:              config.Verbose,
		JsonLogs:             true,
		RulesFile:            config.RulesFile,
		HistoryURL:           config.HistoryURL,
		OutputDir:            config.OutputDir,
		OtelEndpoint:         config.OtelEndpoint,
		StrictMode:           scanFailOn != "none",
		AllowUnsignedPlugins: scanAllowUnsigned,
		EnabledPlugins:       scanPlugins,
		Parallel: engine.ParallelConfig{
			Enabled:        scanParallel || config.Parallel.Enabled,
			MaxConcurrency: config.Parallel.MaxConcurrency,
			ProviderLimits: config.Parallel.ProviderLimits,
			RetryAttempts:  config.Parallel.RetryAttempts,
			RetryBackoff:   config.Parallel.RetryBackoff,
		},
	}

	// Only print security banner when running unsigned dev plugins.
	if scanAllowUnsigned {
		fmt.Fprintln(os.Stderr, "⚠️  Running with --allow-unsigned (trusted local plugin development mode).")
	}

	// --json is a convenience alias for --format=json.
	if scanStreamJSON {
		scanFormat = "json"
	}

	// Keep terminal output crisp; emit structured engine logs only when --verbose or --json is requested.
	var logger *slog.Logger
	if config.Verbose {
		logger = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	} else if scanFormat == "json" {
		logger = slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	} else {
		logger = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError + 4}))
	}

	e, err := engine.New(ctx,
		engine.WithConfig(cfg),
		engine.WithLogger(logger),
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Engine initialization failed: %v\n", err)
		os.Exit(1)
	}

	// Short-circuit the live discovery phase if we're evaluating a static Terraform plan.
	var g *graph.Graph
	if scanPlanFile != "" {
		planGraph, planErr := engine.BuildGraphFromPlanFile(scanPlanFile)
		if planErr != nil {
			fmt.Fprintf(os.Stderr, "Failed to parse Terraform plan: %v\n", planErr)
			os.Exit(1)
		}
		g = planGraph
		// A plan has no live scan, so policies are the only thing that can flag it.
		if polErr := engine.ApplyPolicies(ctx, config.RulesFile, g); polErr != nil {
			fmt.Fprintf(os.Stderr, "Failed to evaluate policies: %v\n", polErr)
			os.Exit(1)
		}
		logger.Info("Plan-based scan: analyzing resource changes only", "plan", scanPlanFile)
	} else {
		_, fullGraph, _, runErr := e.Run(ctx)
		if runErr != nil {
			printCleanScanFailure(runErr)
			os.Exit(1)
		}
		g = fullGraph
		// Surface skipped/unauthenticated plugins clearly if this was a partial multi-plugin scan.
		if g != nil && g.Metadata.Partial && len(g.Metadata.FailedScopes) > 0 && scanFormat != "json" {
			for _, fs := range g.Metadata.FailedScopes {
				fmt.Fprintf(os.Stderr, "  ⚠ skipped %s: %s (%s)\n", fs.Scope, summarizePluginErr(fs.Error), ops.PluginConnectHint(fs.Scope))
			}
			fmt.Fprintln(os.Stderr)
		}
	}
	if scanPlanFile == "" {
		home, _ := os.UserHomeDir()
		cacheDir := filepath.Join(home, ".cloudslash")
		_ = snap.Save(g, cacheDir)
		if err := ops.SaveSnapshot(g); err != nil {
			fmt.Fprintf(os.Stderr, "Failed to save scan snapshot for Horizon sync: %v\n", err)
			os.Exit(1)
		}
	}

	// Waste-hunter mode: rank idle resources by safe-delete savings instead of
	// producing the standard compliance report.
	if scanWaste {
		hunter := waste.NewHunter(g)
		result, err := hunter.Hunt(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Waste hunt failed: %v\n", err)
			os.Exit(1)
		}
		telemetry.CountScan(int64(result.TotalCandidates))
		var output string
		switch scanFormat {
		case "json":
			output = waste.FormatJSON(result)
		case "terraform":
			output = waste.FormatTerraform(result)
		case "github-pr":
			output = waste.FormatGitHubPR(result)
		default:
			output = waste.FormatTable(result)
		}
		if scanOutput != "" {
			if err := os.WriteFile(scanOutput, []byte(output), 0644); err != nil {
				fmt.Fprintf(os.Stderr, "Failed to write output to %s: %v\n", scanOutput, err)
				os.Exit(1)
			}
			fmt.Fprintf(os.Stderr, "Results written to %s\n", scanOutput)
		} else {
			fmt.Print(output)
		}
		return
	}

	// Cost gate: fail CI when the projected monthly cost exceeds a budget.
	if scanFailOn == "cost" {
		if scanMaxCost <= 0 {
			fmt.Fprintln(os.Stderr, "--max-cost is required with --fail-on=cost")
			os.Exit(1)
		}
		var total float64
		g.Mu.RLock()
		for n := range g.GetNodes() {
			total += n.Cost
		}
		g.Mu.RUnlock()
		if total > scanMaxCost {
			fmt.Fprintf(os.Stderr, "cost gate FAILED: $%.2f/mo exceeds $%.2f/mo budget\n", total, scanMaxCost)
			os.Exit(1)
		}
		fmt.Printf("cost gate passed: $%.2f/mo under $%.2f/mo budget\n", total, scanMaxCost)
		return
	}

	// Aggregate raw graph data into the requested report format.
	report := engine.BuildReport(g, cfg.Region, scanFailOn)
	telemetry.CountScan(int64(report.Summary.WasteCount))

	// Dispatch to the correct output formatter.
	var output string
	switch scanFormat {
	case "json":
		output = engine.FormatJSON(report)
	case "github-pr":
		output = engine.FormatGitHubPR(report)
	case "sarif":
		output = engine.FormatSARIF(report)
	case "github-actions":
		output = engine.FormatGitHubActions(report)
	default:
		output = engine.FormatTable(report)
	}

	// Flush report to disk or stdout depending on CI configuration.
	if scanOutput != "" {
		if err := os.WriteFile(scanOutput, []byte(output), 0644); err != nil {
			fmt.Fprintf(os.Stderr, "Failed to write output to %s: %v\n", scanOutput, err)
			os.Exit(1)
		}
		fmt.Fprintf(os.Stderr, "Results written to %s\n", scanOutput)
	} else {
		fmt.Print(output)
	}

	// Fail fast for CI integration if the scan breached quality gates.
	if !report.Summary.PassedGate {
		os.Exit(1)
	}
}

// isCredentialError matches common authentication failures across providers.
func isCredentialError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	credPatterns := []string{
		"no valid credential",
		"credentials are not usable",
		"credentials not found",
		"unable to locate credentials",
		"could not find default credentials",
		"failed to refresh cached credentials",
		"token is required",
		"missing token",
		"reauthenticate",
		"not logged in",
		"not authenticated",
		"unauthenticated",
		"unauthorized",
		"authorization",
		"accessdenied",
		"invalid_client",
		"authenticationfailed",
		"no credentials",
		"missing credentials",
	}
	for _, p := range credPatterns {
		if strings.Contains(msg, p) {
			return true
		}
	}
	return false
}

func summarizePluginErr(raw string) string {
	low := strings.ToLower(raw)
	switch {
	case strings.Contains(low, "token is required") || strings.Contains(low, "missing token"):
		return "not authenticated (provider token missing)"
	case strings.Contains(low, "credentials are not usable") || strings.Contains(low, "failed to refresh cached credentials") || strings.Contains(low, "no valid credential") || strings.Contains(low, "no credentials") || strings.Contains(low, "unable to locate credentials"):
		return "not authenticated (no usable credentials found — sign in and retry)"
	case strings.Contains(low, "accessdenied") || strings.Contains(low, "access denied"):
		return "permission denied"
	default:
		if idx := strings.Index(raw, "desc = "); idx >= 0 {
			raw = raw[idx+len("desc = "):]
		}
		if len(raw) > 140 {
			raw = raw[:137] + "..."
		}
		return raw
	}
}

func printCleanScanFailure(runErr error) {
	lines := strings.Split(runErr.Error(), "\n")
	fmt.Fprintln(os.Stderr, "\nScan could not complete:")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// Extract "provider: ..." prefix if present
		if colon := strings.Index(line, ":"); colon > 0 && colon < 24 {
			prov := strings.TrimSpace(line[:colon])
			rest := strings.TrimSpace(line[colon+1:])
			fmt.Fprintf(os.Stderr, "  ✗ %-10s %s\n", prov, summarizePluginErr(rest))
			fmt.Fprintf(os.Stderr, "               → %s\n", ops.PluginConnectHint(prov))
		} else {
			fmt.Fprintf(os.Stderr, "  ✗ %s\n", summarizePluginErr(line))
		}
	}
	fmt.Fprintln(os.Stderr, "\nTips:")
	fmt.Fprintln(os.Stderr, "  • Connect a plugin safely: cs plugin auth <plugin>")
	fmt.Fprintln(os.Stderr, "  • Run a single plugin:     cs scan -p <plugin>")
	fmt.Fprintln(os.Stderr, "  • Disable unused plugin:   cs plugin disable <plugin>")
}
