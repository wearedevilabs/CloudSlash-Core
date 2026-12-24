// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"fmt"
	"os"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine"
	enginePlugin "github.com/DrSkyle/cloudslash/v2/pkg/engine/plugin"
	"github.com/DrSkyle/cloudslash/v2/pkg/telemetry"
	"github.com/DrSkyle/cloudslash/v2/pkg/version"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

var (
	config engine.Config
)

var rootCmd = &cobra.Command{
	Use:   "cs",
	Short: "Local-first infrastructure graph, CEL policy engine, 7-tab TUI & MCP server",
	Long: `CloudSlash Horizon — map any platform into a local BadgerDB dependency graph
via isolated Apache-2.0 gRPC plugins, evaluate real cel-go guardrails, inspect
blast radius in a 7-tab TUI or local MCP server, and safely reverse changes via S.A.U.`,
	Version:       version.Current,
	SilenceErrors: true,
	SilenceUsage:  true,
	Run:           nil, // Forces help text display when invoked with no subcommand
}

var VersionCmd = &cobra.Command{
	Use:   "version",
	Short: "Print CloudSlash Horizon version",
	Run: func(cmd *cobra.Command, args []string) {
		fmt.Println(version.Formatted())
	},
}

func Execute() {
	if err := rootCmd.Execute(); err != nil {
		errStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#FF6B6B")).Bold(true)
		fmt.Fprintf(os.Stderr, "%s %v\n", errStyle.Render("Error:"), err)
		os.Exit(1)
	}
}

func init() {
	cobra.OnInitialize(initConfig)

	rootCmd.PersistentFlags().StringVar(&config.TFStatePath, "tfstate", "terraform.tfstate", "Path to terraform.tfstate")
	rootCmd.PersistentFlags().StringVar(&config.RequiredTags, "required-tags", "", "Required tags (comma-separated)")
	rootCmd.PersistentFlags().StringVar(&config.SlackWebhook, "slack-webhook", "", "Slack Webhook URL")
	rootCmd.PersistentFlags().BoolVarP(&config.Verbose, "verbose", "v", false, "Enable verbose logging")
	rootCmd.PersistentFlags().BoolVar(&config.JsonLogs, "json", false, "Enable JSON output / logging")
	rootCmd.PersistentFlags().StringVar(&config.RulesFile, "rules", "", "Path to YAML CEL policy rules")
	rootCmd.PersistentFlags().StringVar(&config.HistoryURL, "history-url", "", "Remote URL for shared history storage")
	rootCmd.PersistentFlags().StringVar(&config.OutputDir, "output-dir", "cloudslash-out", "Directory for generated artifacts")
	rootCmd.PersistentFlags().StringArrayVar(&pluginSettingFlags, "set", nil, "Plugin setting as <plugin>.<key>=<value> (repeatable), e.g. --set aws.profile=sandbox; use *.<key> for every plugin that declares it")
	rootCmd.PersistentFlags().StringVar(&config.OtelEndpoint, "otel-endpoint", "", "OpenTelemetry Exporter Endpoint (HTTP)")

	// Keep legacy global flags functional without cluttering every subcommand's --help output.
	for _, hiddenFlag := range []string{"tfstate", "required-tags", "slack-webhook", "history-url", "output-dir", "otel-endpoint"} {
		_ = rootCmd.PersistentFlags().MarkHidden(hiddenFlag)
	}

	viper.BindPFlag("tfstate", rootCmd.PersistentFlags().Lookup("tfstate"))
	viper.BindPFlag("required_tags", rootCmd.PersistentFlags().Lookup("required-tags"))
	viper.BindPFlag("slack_webhook", rootCmd.PersistentFlags().Lookup("slack-webhook"))
	viper.BindPFlag("verbose", rootCmd.PersistentFlags().Lookup("verbose"))
	viper.BindPFlag("json_logs", rootCmd.PersistentFlags().Lookup("json"))
	viper.BindPFlag("rules_file", rootCmd.PersistentFlags().Lookup("rules"))
	viper.BindPFlag("history_url", rootCmd.PersistentFlags().Lookup("history-url"))
	viper.BindPFlag("output_dir", rootCmd.PersistentFlags().Lookup("output-dir"))
	viper.BindPFlag("otel_endpoint", rootCmd.PersistentFlags().Lookup("otel-endpoint"))

	rootCmd.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		renderFutureGlassHelp(cmd)
	})

	rootCmd.PersistentPreRun = func(cmd *cobra.Command, args []string) {
		if err := applyPluginSettings(); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		config.TFStatePath = viper.GetString("tfstate")
		config.RequiredTags = viper.GetString("required_tags")
		config.SlackWebhook = viper.GetString("slack_webhook")
		config.Verbose = viper.GetBool("verbose")
		config.JsonLogs = viper.GetBool("json_logs")
		config.RulesFile = viper.GetString("rules_file")
		config.HistoryURL = viper.GetString("history_url")
		config.OutputDir = viper.GetString("output_dir")
		config.OtelEndpoint = viper.GetString("otel_endpoint")

		// Core metric instruments are no-ops unless an OTLP endpoint is set.
		_ = telemetry.InitMetrics()
	}

	rootCmd.AddCommand(InitCmd)
	rootCmd.AddCommand(ConfigCmd)
	rootCmd.AddCommand(TuiCmd)

	rootCmd.AddCommand(ScanCmd)
	rootCmd.AddCommand(PlanCmd)
	rootCmd.AddCommand(TrendCmd)
	rootCmd.AddCommand(PolicyCmd)
	rootCmd.AddCommand(RemediateCmd)
	rootCmd.AddCommand(PermissionsCmd)
	rootCmd.AddCommand(RevertCmd)
	rootCmd.AddCommand(AuditCmd)
	rootCmd.AddCommand(ChargebackCmd)
	rootCmd.AddCommand(DiffCmd)
	rootCmd.AddCommand(HistoryCmd)
	rootCmd.AddCommand(StatusCmd)
	rootCmd.AddCommand(SyncCmd)
	rootCmd.AddCommand(LoginCmd)
	rootCmd.AddCommand(LogoutCmd)
	rootCmd.AddCommand(DoctorCmd)
	rootCmd.AddCommand(UninstallCmd)
	rootCmd.AddCommand(UpgradeCmd)
	rootCmd.AddCommand(WatchCmd)
	rootCmd.AddCommand(DriftCmd)
	rootCmd.AddCommand(McpCmd)
	rootCmd.AddCommand(AskCmd)
	rootCmd.AddCommand(AICmd)
	rootCmd.AddCommand(VersionCmd)
	rootCmd.SetVersionTemplate(version.Formatted() + "\n")
}

func initConfig() {
	viper.SetConfigName("cloudslash")
	viper.SetConfigType("yaml")
	viper.AddConfigPath(".")
	viper.AddConfigPath("$HOME/.cloudslash")

	viper.SetEnvPrefix("CLOUDSLASH")
	viper.AutomaticEnv()

	if err := viper.ReadInConfig(); err == nil {
		// Configuration loaded.
	}
}

func renderFutureGlassHelp(cmd *cobra.Command) {
	titleStyle := lipgloss.NewStyle().
		Bold(true).
		Foreground(lipgloss.Color("#00FF99"))

	dimStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#9D8FB0"))

	flagStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#C4C4CC"))

	fmt.Println(titleStyle.Render(fmt.Sprintf("CLOUDSLASH HORIZON %s", version.Current)))
	if cmd == rootCmd {
		fmt.Println(dimStyle.Render("Local-first infrastructure graph, cel-go policy engine, 7-tab TUI & MCP server."))
	} else if desc := strings.TrimSpace(cmd.Long); desc != "" {
		fmt.Println(desc)
	} else if cmd.Short != "" {
		fmt.Println(cmd.Short)
	}
	fmt.Println()

	fmt.Println(titleStyle.Render("USAGE"))
	fmt.Printf("  %s\n\n", cmd.UseLine())

	avail := make([]*cobra.Command, 0)
	for _, c := range cmd.Commands() {
		if c.IsAvailableCommand() {
			avail = append(avail, c)
		}
	}
	if len(avail) > 0 {
		fmt.Println(titleStyle.Render("COMMANDS"))
		if cmd == rootCmd {
			groups := []struct {
				label string
				names []string
			}{
				{"Core Workflow", []string{"tui", "scan", "plan", "remediate", "revert", "policy", "mcp", "ask", "ai"}},
				{"Plugins & Environment", []string{"plugin", "init", "doctor", "permissions", "config", "upgrade"}},
				{"Reporting & Sync", []string{"diff", "drift", "audit", "chargeback", "history", "status", "trend", "watch", "login", "logout", "sync", "version"}},
			}
			byName := make(map[string]*cobra.Command, len(avail))
			for _, c := range avail {
				byName[c.Name()] = c
			}
			printed := make(map[string]bool)
			for _, g := range groups {
				var rows []*cobra.Command
				for _, name := range g.names {
					if c, ok := byName[name]; ok {
						rows = append(rows, c)
						printed[name] = true
					}
				}
				if len(rows) == 0 {
					continue
				}
				fmt.Println(dimStyle.Render("  " + g.label))
				for _, c := range rows {
					fmt.Printf("    %-13s %s\n", c.Name(), c.Short)
				}
				fmt.Println()
			}
			var rest []*cobra.Command
			for _, c := range avail {
				if !printed[c.Name()] {
					rest = append(rest, c)
				}
			}
			if len(rest) > 0 {
				fmt.Println(dimStyle.Render("  Other"))
				for _, c := range rest {
					fmt.Printf("    %-13s %s\n", c.Name(), c.Short)
				}
				fmt.Println()
			}
		} else {
			for _, c := range avail {
				fmt.Printf("  %-14s %s\n", c.Name(), c.Short)
			}
			fmt.Println()
		}
	}

	if cmd == rootCmd {
		fmt.Println(titleStyle.Render("EXAMPLES"))
		fmt.Println("  cs plugin install aws              # Install a verified provider plugin (aws, gcp, github)")
		fmt.Println("  cs plugin disable github           # Enable/disable installed plugins")
		fmt.Println("  cs scan -p aws                     # Read-only scan using a specific plugin")
		fmt.Println("  cs policy init && cs policy test   # Create & run real cel-go policy rules")
		fmt.Println("  cs revert --plan <plan_id>         # Reverse a single CRN or entire plan via S.A.U.")
		fmt.Println("  cs mcp config                      # Connect Claude Code, Cursor, or Antigravity via MCP")
		fmt.Println("  cs plugin create my-platform       # Scaffold a new Go plugin + AGENTS.md handbook")
		fmt.Println()
	}

	var flagLines []string
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		if f.Hidden {
			return
		}
		nameCol := "--" + f.Name
		if f.Shorthand != "" {
			nameCol = fmt.Sprintf("-%s, --%s", f.Shorthand, f.Name)
		}
		line := fmt.Sprintf("  %-22s %s", nameCol, f.Usage)
		if f.DefValue != "" && f.DefValue != "false" && f.DefValue != "0" && f.DefValue != "[]" {
			line += fmt.Sprintf(" (default %s)", f.DefValue)
		}
		flagLines = append(flagLines, flagStyle.Render(line))
	})
	if len(flagLines) > 0 {
		fmt.Println(titleStyle.Render("FLAGS"))
		for _, line := range flagLines {
			fmt.Println(line)
		}
		fmt.Println()
	}

	if cmd == rootCmd {
		fmt.Println(dimStyle.Render("Run 'cs <command> --help' for command-specific flags and examples."))
	}
}

// pluginSettingFlags holds the raw --set values.
var pluginSettingFlags []string

// legacyScopeSettings are the deprecated provider-specific flags. They map to
// plain setting keys offered to every plugin that declares them.
var legacyScopeSettings = map[string]*string{
	"project_id":      &scanProjectID,
	"subscription_id": &scanSubscriptionID,
}

// applyPluginSettings parses --set (and the deprecated scan flags) and hands
// them to the plugin layer, which validates them against each plugin's manifest.
func applyPluginSettings() error {
	parsed, err := enginePlugin.ParseSettingFlags(pluginSettingFlags)
	if err != nil {
		return err
	}
	for key, value := range legacyScopeSettings {
		if *value == "" {
			continue
		}
		if parsed[enginePlugin.AllPluginsScope] == nil {
			parsed[enginePlugin.AllPluginsScope] = map[string]string{}
		}
		if _, set := parsed[enginePlugin.AllPluginsScope][key]; !set {
			parsed[enginePlugin.AllPluginsScope][key] = *value
		}
	}
	enginePlugin.SetUserSettings(parsed)
	return nil
}
