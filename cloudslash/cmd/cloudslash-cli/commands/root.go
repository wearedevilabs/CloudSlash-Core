// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"fmt"
	"os"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine"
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
	Use:   "cloudslash",
	Short: "Plugin-first cloud infrastructure scanner and optimizer",
	Long: `CloudSlash — scan cloud infrastructure through provider plugins,
build a resource graph, find waste, and plan safe remediation.

Providers are plugins: install one with 'cloudslash plugin install'.`,
	Version: version.Current,
	Run:     nil, // Forces help text display
}

var VersionCmd = &cobra.Command{
	Use:   "version",
	Short: "Print CloudSlash version",
	Run: func(cmd *cobra.Command, args []string) {
		fmt.Println(version.Formatted())
	},
}

func Execute() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}

func init() {
	cobra.OnInitialize(initConfig)

	rootCmd.PersistentFlags().StringVar(&config.TFStatePath, "tfstate", "terraform.tfstate", "Path to terraform.tfstate")
	rootCmd.PersistentFlags().StringVar(&config.RequiredTags, "required-tags", "", "Required tags (comma-separated)")
	rootCmd.PersistentFlags().StringVar(&config.SlackWebhook, "slack-webhook", "", "Slack Webhook URL")
	rootCmd.PersistentFlags().BoolVarP(&config.Verbose, "verbose", "v", false, "Enable verbose logging")
	rootCmd.PersistentFlags().BoolVar(&config.JsonLogs, "json", false, "Enable JSON logging (machine mode)")
	rootCmd.PersistentFlags().StringVar(&config.RulesFile, "rules", "", "Path to YAML policy rules")
	rootCmd.PersistentFlags().StringVar(&config.HistoryURL, "history-url", "", "S3 URL for Shared History (e.g. s3://bucket/key)")
	rootCmd.PersistentFlags().StringVar(&config.OutputDir, "output-dir", "cloudslash-out", "Directory for artifacts")
	rootCmd.PersistentFlags().StringVar(&config.OtelEndpoint, "otel-endpoint", "", "OpenTelemetry Exporter Endpoint (HTTP)")

	viper.BindPFlag("tfstate", rootCmd.PersistentFlags().Lookup("tfstate"))
	viper.BindPFlag("required_tags", rootCmd.PersistentFlags().Lookup("required-tags"))
	viper.BindPFlag("slack_webhook", rootCmd.PersistentFlags().Lookup("slack-webhook"))
	viper.BindPFlag("verbose", rootCmd.PersistentFlags().Lookup("verbose"))
	viper.BindPFlag("json_logs", rootCmd.PersistentFlags().Lookup("json"))
	viper.BindPFlag("rules_file", rootCmd.PersistentFlags().Lookup("rules"))
	viper.BindPFlag("history_url", rootCmd.PersistentFlags().Lookup("history-url"))
	viper.BindPFlag("output_dir", rootCmd.PersistentFlags().Lookup("output-dir"))
	viper.BindPFlag("otel_endpoint", rootCmd.PersistentFlags().Lookup("otel-endpoint"))

	rootCmd.PersistentFlags().BoolVar(&config.MockMode, "mock", false, "Run in synthetic test mode (internal)")
	_ = rootCmd.PersistentFlags().MarkHidden("mock")

	rootCmd.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		renderFutureGlassHelp(cmd)
	})

	rootCmd.PersistentPreRun = func(cmd *cobra.Command, args []string) {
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
		Foreground(lipgloss.Color("#00FF99")).
		MarginBottom(1)

	flagStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#AAAAAA"))

	fmt.Println(titleStyle.Render(fmt.Sprintf("CLOUDSLASH HORIZON %s", version.Current)))
	fmt.Println("Infrastructure Optimization and Analysis Tool.")

	fmt.Println(titleStyle.Render("USAGE"))
	fmt.Printf("  %s\n\n", cmd.UseLine())

	fmt.Println(titleStyle.Render("COMMANDS"))
	for _, c := range cmd.Commands() {
		if c.IsAvailableCommand() {
			fmt.Printf("  %-12s %s\n", c.Name(), c.Short)
		}
	}
	fmt.Println("")

	fmt.Println(titleStyle.Render("EXAMPLES"))
	fmt.Println("  cloudslash scan                          # Full scan via installed provider plugins")
	fmt.Println("  cloudslash scan --plan=tfplan.json       # Shift-left scan on Terraform plan diff")
	fmt.Println("  cloudslash scan --format=sarif           # CI/CD output (also: json, github-pr, github-actions)")
	fmt.Println("  cloudslash plugin search                 # Find plugins to install")
	fmt.Println("  cloudslash tui                           # Interactive dashboard")
	fmt.Println("  cloudslash permissions                   # Print least-privilege IAM policy (for security teams)")
	fmt.Println("  cloudslash permissions --save policy.json# Save IAM policy to file")
	fmt.Println("")

	fmt.Println(titleStyle.Render("FLAGS"))
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		if f.Hidden {
			return
		}
		output := fmt.Sprintf("  --%-15s %s", f.Name, f.Usage)
		if f.DefValue != "" && f.DefValue != "false" && f.DefValue != "0" {
			output += fmt.Sprintf(" (default %s)", f.DefValue)
		}
		fmt.Println(flagStyle.Render(output))
	})
	fmt.Println("")

}
