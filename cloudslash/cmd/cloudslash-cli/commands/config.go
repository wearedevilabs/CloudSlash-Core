// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var ConfigCmd = &cobra.Command{
	Use:   "config [view|set] [key] [value]",
	Short: "View and manage CloudSlash Horizon configuration",
	Long:  `Inspect active configuration sections or interactively update settings in ~/.cloudslash/config.yaml.`,
	Run:   runConfig,
}

func runConfig(cmd *cobra.Command, args []string) {
	if len(args) == 0 || (len(args) == 1 && strings.ToLower(args[0]) == "view") {
		renderConfigDashboard()
		return
	}

	action := strings.ToLower(args[0])
	if action == "view" {
		renderConfigDashboard()
		return
	}

	if action == "set" {
		if len(args) >= 3 {
			key := args[1]
			val := args[2]
			saveConfigKey(key, val)
			return
		}

		// Interactive mode with Huh
		runInteractiveConfigSet()
		return
	}

	fmt.Printf("Unknown config action: %q. Run 'cs config' to view or 'cs config set' to update.\n", action)
}

func renderConfigDashboard() {
	titleStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#F4F4F5"))
	secStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#4E876A"))
	dimStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#71717A"))
	valStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#F4F4F5"))
	authorStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#71717A")).Italic(true)
	boxStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#27272A")).
		Padding(1, 2).
		MarginBottom(1)

	home, _ := os.UserHomeDir()
	configFile := viper.ConfigFileUsed()
	if configFile == "" {
		configFile = filepath.Join(home, ".cloudslash", "config.yaml")
	}

	header := titleStyle.Render("CLOUDSLASH HORIZON CONFIGURATION") + "\n" +
		dimStyle.Render("Store: "+configFile) + "\n" +
		authorStyle.Render("by DrSkyle & devilabs")

	syncSec := secStyle.Render("SaaS Sync & Cloud") + "\n" +
		formatConfigRow("endpoint", getOrDefault("sync.endpoint", "https://app.cloudslash.dev"), dimStyle, valStyle) + "\n" +
		formatConfigRow("token", maskToken(viper.GetString("auth.token")), dimStyle, valStyle) + "\n" +
		formatConfigRow("organization", getOrDefault("auth.org_id", "unassigned"), dimStyle, valStyle)

	engineSec := secStyle.Render("Engine & Execution") + "\n" +
		formatConfigRow("tfstate", getOrDefault("tfstate", "terraform.tfstate"), dimStyle, valStyle) + "\n" +
		formatConfigRow("rules_file", getOrDefault("rules_file", "none (using core heuristics)"), dimStyle, valStyle) + "\n" +
		formatConfigRow("output_dir", getOrDefault("output_dir", "cloudslash-out"), dimStyle, valStyle) + "\n" +
		formatConfigRow("json_logs", fmt.Sprintf("%v", viper.GetBool("json_logs")), dimStyle, valStyle) + "\n" +
		formatConfigRow("verbose", fmt.Sprintf("%v", viper.GetBool("verbose")), dimStyle, valStyle)

	storageSec := secStyle.Render("Local Stores & Retention") + "\n" +
		formatConfigRow("data_directory", filepath.Join(home, ".cloudslash"), dimStyle, valStyle) + "\n" +
		formatConfigRow("retention_days", getOrDefault("snapshot_retention_days", "90"), dimStyle, valStyle) + "\n" +
		formatConfigRow("signing_key", filepath.Join(home, ".cloudslash", "keys", "signing.key"), dimStyle, valStyle)

	integrationsSec := secStyle.Render("Integrations & Observability") + "\n" +
		formatConfigRow("slack_webhook", maskToken(viper.GetString("slack_webhook")), dimStyle, valStyle) + "\n" +
		formatConfigRow("otel_endpoint", getOrDefault("otel_endpoint", "disabled"), dimStyle, valStyle) + "\n" +
		formatConfigRow("required_tags", getOrDefault("required_tags", "none configured"), dimStyle, valStyle)

	content := strings.Join([]string{header, "", syncSec, "", engineSec, "", storageSec, "", integrationsSec}, "\n")
	fmt.Println(boxStyle.Render(content))
	fmt.Println(dimStyle.Render("Run 'cs config set' to update any setting interactively."))
}

func formatConfigRow(key, val string, keyStyle, valStyle lipgloss.Style) string {
	return fmt.Sprintf("  %-20s %s", keyStyle.Render(key+":"), valStyle.Render(val))
}

func getOrDefault(key, fallback string) string {
	val := viper.GetString(key)
	if val == "" {
		return fallback
	}
	return val
}

func maskToken(token string) string {
	if token == "" {
		return "not set"
	}
	if len(token) <= 8 {
		return "••••••••"
	}
	return token[:4] + "••••" + token[len(token)-4:]
}

func saveConfigKey(key, val string) {
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#4E876A")).Bold(true)
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#B35446")).Bold(true)

	home, _ := os.UserHomeDir()
	csDir := filepath.Join(home, ".cloudslash")
	_ = os.MkdirAll(csDir, 0755)

	viper.Set(key, val)
	cfgPath := viper.ConfigFileUsed()
	if cfgPath == "" {
		cfgPath = filepath.Join(csDir, "config.yaml")
		viper.SetConfigFile(cfgPath)
	}

	if err := viper.WriteConfig(); err != nil {
		if err := viper.SafeWriteConfigAs(cfgPath); err != nil {
			fmt.Printf("%s Could not save configuration: %v\n", errStyle.Render("Error:"), err)
			return
		}
	}
	fmt.Printf("%s Updated %s = %s\n", okStyle.Render("[OK]"), key, val)
}

func runInteractiveConfigSet() {
	var category string
	var key string
	var val string

	form := huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().
				Title("Select Configuration Category").
				Options(
					huh.NewOption("SaaS Sync & Control Plane", "sync"),
					huh.NewOption("Engine & Execution", "engine"),
					huh.NewOption("Local Storage & Retention", "storage"),
					huh.NewOption("Integrations & Webhooks", "integrations"),
				).
				Value(&category),
		),
	)

	if err := form.Run(); err != nil {
		return
	}

	var keyOptions []huh.Option[string]
	switch category {
	case "sync":
		keyOptions = []huh.Option[string]{
			huh.NewOption("SaaS Endpoint (sync.endpoint)", "sync.endpoint"),
			huh.NewOption("Auth Token (auth.token)", "auth.token"),
			huh.NewOption("Organization ID (auth.org_id)", "auth.org_id"),
		}
	case "engine":
		keyOptions = []huh.Option[string]{
			huh.NewOption("Terraform State Path (tfstate)", "tfstate"),
			huh.NewOption("Rules File Path (rules_file)", "rules_file"),
			huh.NewOption("Artifact Output Dir (output_dir)", "output_dir"),
		}
	case "storage":
		keyOptions = []huh.Option[string]{
			huh.NewOption("Snapshot Retention Days (snapshot_retention_days)", "snapshot_retention_days"),
		}
	case "integrations":
		keyOptions = []huh.Option[string]{
			huh.NewOption("Slack Webhook URL (slack_webhook)", "slack_webhook"),
			huh.NewOption("OpenTelemetry Endpoint (otel_endpoint)", "otel_endpoint"),
			huh.NewOption("Required Tags (required_tags)", "required_tags"),
		}
	}

	keyForm := huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().
				Title("Select Setting to Update").
				Options(keyOptions...).
				Value(&key),
			huh.NewInput().
				Title("Enter New Value").
				Value(&val),
		),
	)

	if err := keyForm.Run(); err != nil {
		return
	}

	saveConfigKey(key, val)
}
