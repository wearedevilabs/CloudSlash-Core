// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/plugin"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var InitCmd = &cobra.Command{
	Use:   "init",
	Short: "Set up CloudSlash for the first time",
	Long: `Discovers installed provider plugins, checks for infrastructure credentials across environments, and initializes ~/.cloudslash/config.yaml.`,
	Run: runInit,
}

func runInit(cmd *cobra.Command, args []string) {
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00FF99")).MarginBottom(1)
	ok := lipgloss.NewStyle().Foreground(lipgloss.Color("#A8E6CF"))
	info := lipgloss.NewStyle().Foreground(lipgloss.Color("#7A9BAA"))
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#AAAAAA"))

	fmt.Println(title.Render("CLOUDSLASH HORIZON — INITIALIZATION"))
	fmt.Println()

	home, _ := os.UserHomeDir()

	// ── Infrastructure & Environment Credential Detection ─────────────
	fmt.Println(dim.Render("Detecting environment & infrastructure credentials..."))
	fmt.Println()

	foundAny := false

	// Terraform / Local State
	if _, err := os.Stat("terraform.tfstate"); err == nil {
		fmt.Println(ok.Render("  [OK] Local Terraform state found (./terraform.tfstate)"))
		foundAny = true
	} else if _, err := os.Stat(".terraform"); err == nil {
		fmt.Println(ok.Render("  [OK] Terraform directory found (./.terraform)"))
		foundAny = true
	}

	// Kubernetes
	if kubeEnv := os.Getenv("KUBECONFIG"); kubeEnv != "" {
		fmt.Println(ok.Render("  [OK] Kubernetes config found (KUBECONFIG=" + kubeEnv + ")"))
		foundAny = true
	} else if _, err := os.Stat(filepath.Join(home, ".kube", "config")); err == nil {
		fmt.Println(ok.Render("  [OK] Kubernetes config found (~/.kube/config)"))
		foundAny = true
	}

	// Docker / Container runtimes
	if _, err := os.Stat(filepath.Join(home, ".docker", "config.json")); err == nil {
		fmt.Println(ok.Render("  [OK] Docker configuration found (~/.docker/config.json)"))
		foundAny = true
	}

	// Linode
	if os.Getenv("LINODE_CLI_TOKEN") != "" {
		fmt.Println(ok.Render("  [OK] Linode token found (LINODE_CLI_TOKEN)"))
		foundAny = true
	} else if _, err := os.Stat(filepath.Join(home, ".config", "linode-cli")); err == nil {
		fmt.Println(ok.Render("  [OK] Linode CLI configuration found (~/.config/linode-cli)"))
		foundAny = true
	}

	// AWS
	if os.Getenv("AWS_ACCESS_KEY_ID") != "" || os.Getenv("AWS_PROFILE") != "" {
		fmt.Println(ok.Render("  [OK] AWS credentials found in environment"))
		foundAny = true
	} else if _, err := os.Stat(filepath.Join(home, ".aws", "credentials")); err == nil {
		fmt.Println(ok.Render("  [OK] AWS credentials found (~/.aws/credentials)"))
		foundAny = true
	}

	// GCP
	if os.Getenv("GOOGLE_APPLICATION_CREDENTIALS") != "" {
		fmt.Println(ok.Render("  [OK] GCP credentials found in environment"))
		foundAny = true
	} else if _, err := os.Stat(filepath.Join(home, ".config", "gcloud")); err == nil {
		fmt.Println(ok.Render("  [OK] GCP credentials found (~/.config/gcloud/)"))
		foundAny = true
	}

	// Azure
	if os.Getenv("AZURE_SUBSCRIPTION_ID") != "" || os.Getenv("AZURE_TENANT_ID") != "" {
		fmt.Println(ok.Render("  [OK] Azure credentials found in environment"))
		foundAny = true
	} else if _, err := os.Stat(filepath.Join(home, ".azure", "azureProfile.json")); err == nil {
		fmt.Println(ok.Render("  [OK] Azure credentials found (~/.azure/)"))
		foundAny = true
	}

	if !foundAny {
		fmt.Println(info.Render("  [INFO] No target credentials detected in standard paths."))
		fmt.Println(dim.Render("         CloudSlash is infrastructure-agnostic — scan local state, Kubeconfig,"))
		fmt.Println(dim.Render("         provider tokens, or run 'cs scan' with local plugins."))
	}

	// ── Plugin discovery ──────────────────────────────────────────────
	fmt.Println()
	fmt.Println(dim.Render("Discovering infrastructure plugins..."))
	fmt.Println()

	discovered := plugin.DiscoverAll()
	if len(discovered) == 0 {
		fmt.Println(info.Render("  [INFO] No external plugins found."))
		fmt.Println(dim.Render("         Run 'cloudslash plugin search' to browse available provider plugins."))
	} else {
		for _, p := range discovered {
			fmt.Println(ok.Render(fmt.Sprintf("  [OK] %-12s", p.Name)) + dim.Render(fmt.Sprintf("  %s", p.BinaryPath)))
		}
	}

	// ── Write config ──────────────────────────────────────────────────
	fmt.Println()
	csDir := filepath.Join(home, ".cloudslash")
	if err := os.MkdirAll(csDir, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "error: could not create %s: %v\n", csDir, err)
		os.Exit(1)
	}

	viper.SetConfigFile(filepath.Join(csDir, "config.yaml"))
	if err := viper.SafeWriteConfig(); err != nil {
		// Config already exists — that's fine.
	}

	fmt.Println(ok.Render("  [OK] Config ready at " + filepath.Join(csDir, "config.yaml")))

	// Provision starter CEL policy pack if no policy files exist yet.
	policyDir := filepath.Join(csDir, "policies")
	if err := os.MkdirAll(policyDir, 0o755); err == nil {
		defaultPol := filepath.Join(policyDir, "default.yaml")
		if _, statErr := os.Stat(defaultPol); os.IsNotExist(statErr) {
			if writeErr := os.WriteFile(defaultPol, []byte(starterPolicyYAML), 0o644); writeErr == nil {
				fmt.Println(ok.Render("  [OK] Starter CEL policies ready at " + defaultPol))
			}
		}
	}
	fmt.Println()

	// Provision stores, directories, and signing keys so the first scan just works.
	doctorFix = true
	if err := runDoctor(DoctorCmd, nil); err != nil {
		fmt.Fprintf(os.Stderr, "note: some checks need attention: %v\n", err)
	}
	fmt.Println()
	fmt.Println(dim.Render("Next steps:"))
	fmt.Println(dim.Render("  cs plugin install aws   # install a multi-platform provider plugin (aws, gcp, github)"))
	fmt.Println(dim.Render("  cs scan                 # run read-only scan + CEL policy evaluation"))
	fmt.Println(dim.Render("  cs tui                  # open interactive 7-tab Horizon cockpit"))
	fmt.Println(dim.Render("  cs policy list          # inspect active CEL policy rules"))
	fmt.Println(dim.Render("  cs mcp config           # connect Claude Code / Cursor / AI agents over local MCP"))
}
