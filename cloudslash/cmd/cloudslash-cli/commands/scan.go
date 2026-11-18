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
  cloudslash scan                                    # Full scan, table output
  cloudslash scan --format=json                      # Machine-readable output
  cloudslash scan --format=sarif                     # GitHub Advanced Security
  cloudslash scan --format=github-pr                 # Markdown for PR comments
  cloudslash scan --format=github-actions            # GitHub Actions annotations
  cloudslash scan --json                             # Stream findings as newline-delimited JSON
  cloudslash scan --fail-on=critical                 # Exit 1 on critical findings
  cloudslash scan --fail-on=warning --rules p.yaml   # Strict policy gate
  cloudslash scan --plan=tfplan.json                  # Scan TF plan diff (true shift-left)
  cloudslash scan --plan=tfplan.json --fail-on=warning # Strict plan gate`,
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
	ScanCmd.Flags().StringVar(&scanProjectID, "project-id", os.Getenv("GOOGLE_CLOUD_PROJECT"), "GCP project ID (env: GOOGLE_CLOUD_PROJECT)")
	ScanCmd.Flags().StringVar(&scanSubscriptionID, "subscription-id", os.Getenv("AZURE_SUBSCRIPTION_ID"), "Azure subscription ID (env: AZURE_SUBSCRIPTION_ID)")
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
		ProjectID:            scanProjectID,
		SubscriptionID:       scanSubscriptionID,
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
		MockMode:             config.MockMode,
		AllowUnsignedPlugins: scanAllowUnsigned,
		Parallel: engine.ParallelConfig{
			Enabled:        scanParallel || config.Parallel.Enabled,
			MaxConcurrency: config.Parallel.MaxConcurrency,
			ProviderLimits: config.Parallel.ProviderLimits,
			RetryAttempts:  config.Parallel.RetryAttempts,
			RetryBackoff:   config.Parallel.RetryBackoff,
		},
	}

	// Security warning: inform users that plugins run with their privileges
	fmt.Fprintln(os.Stderr, "⚠️  SECURITY WARNING: CloudSlash plugins run with your full cloud credentials.")
	fmt.Fprintln(os.Stderr, "   Review plugin source code before execution. Unsigned plugins pose security risks.")
	fmt.Fprintln(os.Stderr, "")

	// --json is a convenience alias for --format=json.
	if scanStreamJSON {
		scanFormat = "json"
	}

	// Filter noise from standard outputs so human-readable reports aren't cluttered by info logs.
	var logger *slog.Logger
	if scanFormat == "json" {
		logger = slog.New(slog.NewJSONHandler(os.Stderr, nil))
	} else {
		logger = slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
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
		logger.Info("Plan-based scan: analyzing resource changes only", "plan", scanPlanFile)
	} else {
		_, fullGraph, _, runErr := e.Run(ctx)
		if runErr != nil {
			if isCredentialError(runErr) {
				fmt.Fprintln(os.Stderr, "No target infrastructure credentials found. Run 'cloudslash init' or configure provider tokens.")
				os.Exit(1)
			}
			fmt.Fprintf(os.Stderr, "Scan failed: %v\n", runErr)
			os.Exit(1)
		}
		g = fullGraph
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
		"credentials not found",
		"unable to locate credentials",
		"could not find default credentials",
		"authorization",
		"accessdenied",
		"invalid_client",
		"authenticationfailed",
		"no such host",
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
