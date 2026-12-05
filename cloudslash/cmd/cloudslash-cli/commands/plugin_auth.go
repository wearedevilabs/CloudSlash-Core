// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/plugin"
	"github.com/DrSkyle/cloudslash/v2/pkg/ops"
	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
)

var (
	pluginAuthStatus bool
	pluginAuthLogout bool
	pluginAuthEnvVar string
	pluginAuthStdin  bool
)

var pluginAuthCmd = &cobra.Command{
	Use:   "auth <plugin>",
	Short: "Configure isolated OS Keychain credentials & view auth contract for a plugin",
	Long: `Inspects a plugin's declared authentication contract and per-plugin environment
sandbox, and securely stores credentials in your OS Keychain (macOS Keychain /
Linux Secret Service).

Secrets stored via 'cs plugin auth' are NEVER written to plaintext config files
and are injected ONLY into that specific plugin's isolated child process.

Examples:
  cs plugin auth github --status                       # Inspect sandbox & auth state
  cs plugin auth github                                # Interactive OS Keychain setup
  gh auth token | cs plugin auth github --stdin        # Pipe short-lived token into Keychain
  cs plugin auth github --logout                       # Remove stored Keychain secrets`,
	Args: cobra.ExactArgs(1),
	RunE: runPluginAuth,
}

func init() {
	pluginAuthCmd.Flags().BoolVar(&pluginAuthStatus, "status", false, "Show sandbox env allowlist and credential status without prompting")
	pluginAuthCmd.Flags().BoolVar(&pluginAuthLogout, "logout", false, "Remove all OS Keychain secrets stored for this plugin")
	pluginAuthCmd.Flags().StringVar(&pluginAuthEnvVar, "env", "", "Target declared environment variable name to store in OS Keychain")
	pluginAuthCmd.Flags().BoolVar(&pluginAuthStdin, "stdin", false, "Read secret value from stdin (e.g. pipe from a CLI token command)")
}

func runPluginAuth(cmd *cobra.Command, args []string) error {
	name := strings.ToLower(strings.TrimSpace(args[0]))
	info := ops.InspectPluginAuth(name)

	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00FF99"))
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#9D8FB0"))
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#A8E6CF")).Bold(true)
	warnStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#F5A623")).Bold(true)
	accent := lipgloss.NewStyle().Foreground(lipgloss.Color("#6E9BFF")).Bold(true)

	// Logout mode: clear all Keychain secrets for this plugin.
	if pluginAuthLogout {
		cleared := 0
		for _, v := range info.SecretVars {
			if err := plugin.DeletePluginSecret(name, v.EnvVar); err == nil {
				cleared++
			}
		}
		if pluginAuthEnvVar != "" {
			_ = plugin.DeletePluginSecret(name, pluginAuthEnvVar)
		}
		fmt.Printf("  %s Cleared OS Keychain credentials for plugin %q (%d key(s) checked)\n", okStyle.Render("✓"), name, cleared)
		return nil
	}

	// Non-interactive piped stdin mode: `cmd | cs plugin auth <name> --stdin [--env VAR]`
	if pluginAuthStdin {
		targetVar := strings.TrimSpace(pluginAuthEnvVar)
		if targetVar == "" && len(info.SecretVars) > 0 {
			targetVar = info.SecretVars[0].EnvVar
		}
		if targetVar == "" {
			return fmt.Errorf("specify --env <VAR_NAME> for plugin %q", name)
		}
		raw, err := io.ReadAll(io.LimitReader(os.Stdin, 64<<10))
		if err != nil {
			return fmt.Errorf("read secret from stdin: %w", err)
		}
		secret := strings.TrimSpace(string(raw))
		if secret == "" {
			return fmt.Errorf("no secret received on stdin")
		}
		if err := plugin.SavePluginSecret(name, targetVar, secret); err != nil {
			return err
		}
		fmt.Printf("  %s Stored %s in OS Keychain (%s — isolated to %q plugin only)\n",
			okStyle.Render("✓"), accent.Render(targetVar), dim.Render(plugin.KeychainServiceName(name)), name)
		return nil
	}

	// Render sandbox & auth contract summary.
	fmt.Println(title.Render("PLUGIN AUTH & ENV SANDBOX: " + strings.ToUpper(name)))
	fmt.Println()
	if info.Summary != "" {
		fmt.Printf("  %s\n\n", info.Summary)
	}
	modeLabel := "strict manifest allowlist"
	if !info.ExplicitPolicy {
		modeLabel = "strict default prefix sandbox (legacy manifest)"
	}
	fmt.Printf("  %-14s %s  %s\n", dim.Render("Sandbox:"), okStyle.Render(strings.Join(info.AllowedEnv, ", ")), dim.Render("("+modeLabel+")"))
	fmt.Printf("  %-14s %s\n", dim.Render("Keychain:"), dim.Render(plugin.KeychainServiceName(name)))

	if len(info.Methods) > 0 {
		fmt.Println()
		fmt.Println(dim.Render("  RECOMMENDED CONNECTION METHODS"))
		for i, m := range info.Methods {
			badge := accent.Render(strings.ToUpper(m.Type))
			fmt.Printf("  %d. [%s] %s\n", i+1, badge, m.Label)
			if m.LoginCmd != "" {
				fmt.Printf("     Login:  %s\n", okStyle.Render(m.LoginCmd))
			}
			if m.EnvVar != "" {
				fmt.Printf("     EnvVar: %s\n", accent.Render(m.EnvVar))
			}
			if len(m.Scopes) > 0 {
				fmt.Printf("     Scopes: %s\n", dim.Render(strings.Join(m.Scopes, ", ")))
			}
			if m.DocsURL != "" {
				fmt.Printf("     Docs:   %s\n", dim.Render(m.DocsURL))
			}
		}
	}

	fmt.Println()
	fmt.Println(dim.Render("  CREDENTIAL STATUS (VALUES NEVER PRINTED)"))
	for _, s := range info.SecretVars {
		var badge string
		switch s.Source {
		case "keychain":
			badge = okStyle.Render("✓ OS Keychain")
		case "env":
			badge = accent.Render("✓ Shell Env")
		default:
			badge = warnStyle.Render("○ Not set")
		}
		fmt.Printf("  %-28s %s\n", s.EnvVar, badge)
	}

	if pluginAuthStatus {
		return nil
	}

	// Interactive masked prompt to save a credential into OS Keychain.
	targetVar := strings.TrimSpace(pluginAuthEnvVar)
	if targetVar == "" {
		if len(info.SecretVars) == 1 {
			targetVar = info.SecretVars[0].EnvVar
		} else if len(info.SecretVars) > 1 {
			opts := make([]huh.Option[string], 0, len(info.SecretVars))
			for _, s := range info.SecretVars {
				opts = append(opts, huh.NewOption(fmt.Sprintf("%s (%s)", s.EnvVar, s.Source), s.EnvVar))
			}
			form := huh.NewForm(huh.NewGroup(
				huh.NewSelect[string]().
					Title("Select credential variable to store in OS Keychain").
					Options(opts...).
					Value(&targetVar),
			))
			if err := form.Run(); err != nil {
				return err
			}
		} else {
			return fmt.Errorf("no secret env var declared for plugin %q; pass --env <VAR>", name)
		}
	}

	fmt.Println()
	var secretVal string
	form := huh.NewForm(huh.NewGroup(
		huh.NewInput().
			Title(fmt.Sprintf("Enter %s for %q (stored encrypted in OS Keychain, never disk)", targetVar, name)).
			EchoMode(huh.EchoModePassword).
			Value(&secretVal),
	))
	if err := form.Run(); err != nil {
		// Graceful non-TTY fallback
		fmt.Printf("Enter %s: ", targetVar)
		scanner := bufio.NewScanner(os.Stdin)
		if scanner.Scan() {
			secretVal = strings.TrimSpace(scanner.Text())
		}
	}
	secretVal = strings.TrimSpace(secretVal)
	if secretVal == "" {
		fmt.Println("  Cancelled (empty value).")
		return nil
	}
	if err := plugin.SavePluginSecret(name, targetVar, secretVal); err != nil {
		return err
	}
	fmt.Printf("  %s Saved %s in OS Keychain (%s — isolated strictly to %q)\n",
		okStyle.Render("✓"), accent.Render(targetVar), dim.Render(plugin.KeychainServiceName(name)), name)
	return nil
}
