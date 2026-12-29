// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors
package commands

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/wearedevilabs/cloudslash-plugin-sdk/manifest"
	"github.com/DrSkyle/cloudslash/v2/pkg/aibridge"
	"github.com/DrSkyle/cloudslash/v2/pkg/auth"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/plugin"
	"github.com/DrSkyle/cloudslash/v2/pkg/ops"
	"github.com/DrSkyle/cloudslash/v2/pkg/registry"
	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"text/tabwriter"
	"text/template"
	"time"
)

func init() {
	initPluginSection_0()
	initPluginSection_1()
	initPluginSection_2()
}

var PluginCmd = &cobra.Command{
	Use:   "plugin",
	Short: "Manage plugins — install, search, create, and remove provider plugins",
	Long:  `Install provider plugins from the registry, scaffold new plugins, and manage installed plugins.`,
}

var pluginCreateCmd = &cobra.Command{
	Use:   "create <name>",
	Short: "Scaffold a new CloudSlash plugin project",
	Long:  `Generates a complete plugin project with gRPC provider interface, Makefile, and README, or uses the Any-AI Bridge (--ai / --from-paste) for zero-API-key script plugin authoring.`,
	Args:  cobra.RangeArgs(1, 2),
	RunE:  runPluginCreate,
}

var (
	registryTypeFilter   string
	pluginLangFlag       string
	pluginAIDescFlag     string
	pluginFromPasteFlag  string
	pluginMaxCharsFlag   int
	pluginWizardFlag     bool
	pluginYesFlag        bool
	pluginStarterFlag    bool
	pluginInstallFlag    bool
	pluginOpenFlag       string
)

var pluginDevCmd = &cobra.Command{
	Use:   "dev",
	Short: "Build and hot-reload the current plugin locally for live testing",
	Long:  `Compiles the plugin in the current directory and installs it into ~/.cloudslash/plugins/ so 'cs scan --allow-unsigned' can immediately execute it.`,
	RunE:  runPluginDev,
}

var pluginSearchCmd = &cobra.Command{
	Use:   "search [query]",
	Short: "Search the registry for plugins and policies",
	Args:  cobra.MaximumNArgs(1),
	RunE:  runRegistrySearch,
}

var pluginInstallCmd = &cobra.Command{
	Use:   "install <name>",
	Short: "Install a plugin or policy from the registry",
	Args:  cobra.ExactArgs(1),
	RunE:  runRegistryInstall,
}

var pluginListCmd = &cobra.Command{
	Use:   "list",
	Short: "List installed plugins and policies",
	RunE:  runRegistryList,
}

var pluginUninstallCmd = &cobra.Command{
	Use:   "uninstall <name>",
	Short: "Remove an installed plugin or policy",
	Args:  cobra.ExactArgs(1),
	RunE:  runRegistryUninstall,
}

var pluginEnableCmd = &cobra.Command{
	Use:   "enable <name>",
	Short: "Enable a disabled plugin so scans include it",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		name := strings.ToLower(strings.TrimSpace(args[0]))
		if err := ops.SetPluginEnabled(name, true); err != nil {
			return err
		}
		fmt.Printf("  ✓ Enabled plugin %q (will run on next scan)\n", name)
		return nil
	},
}

var pluginDisableCmd = &cobra.Command{
	Use:   "disable <name>",
	Short: "Disable an installed plugin without uninstalling it",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		name := strings.ToLower(strings.TrimSpace(args[0]))
		if err := ops.SetPluginEnabled(name, false); err != nil {
			return err
		}
		fmt.Printf("  ✓ Disabled plugin %q (skipped on scans; re-enable with 'cs plugin enable %s')\n", name, name)
		return nil
	},
}

var pluginOutdatedCmd = &cobra.Command{
	Use:   "outdated",
	Short: "List installed plugins with newer versions available",
	RunE:  runPluginOutdated,
}

var pluginUpdateCmd = &cobra.Command{
	Use:   "update [name]",
	Short: "Update installed plugins to their latest versions",
	Long: `Updates one plugin (by name) or every outdated plugin when no name
is given. Registry-installed plugins re-resolve through the registry;
peer-to-peer (github:owner/repo) plugins re-fetch their manifest from GitHub.`,
	Args: cobra.MaximumNArgs(1),
	RunE: runPluginUpdate,
}

func initPluginSection_0() {
	pluginSearchCmd.Flags().StringVar(&registryTypeFilter, "type", "", "Filter by type: plugin or policy")
	pluginCreateCmd.Flags().StringVar(&pluginLangFlag, "lang", "go", "Starter kit language runtime: go, python, node, or bash")
	pluginCreateCmd.Flags().StringVar(&pluginAIDescFlag, "ai", "", "Emit a zero-API-key AI prompt capsule describing a script plugin to build")
	pluginCreateCmd.Flags().StringVar(&pluginFromPasteFlag, "from-paste", "", "Extract ```cloudslash-plugin blocks from clipboard (no value), stdin ('-'), or file path")
	pluginCreateCmd.Flags().Lookup("from-paste").NoOptDefVal = "__clipboard__"
	pluginCreateCmd.Flags().IntVar(&pluginMaxCharsFlag, "max-chars", aibridge.DefaultMaxChars, "Maximum character budget for --ai prompt capsule")
	pluginCreateCmd.Flags().BoolVar(&pluginWizardFlag, "wizard", false, "Force interactive plugin scaffolding wizard")
	pluginCreateCmd.Flags().BoolVarP(&pluginYesFlag, "yes", "y", false, "Skip interactive prompts and use defaults")
	pluginCreateCmd.Flags().BoolVar(&pluginStarterFlag, "starter", false, "Include a runnable sample Scan() that streams 2 starter resources + 1 waste finding")
	pluginCreateCmd.Flags().BoolVar(&pluginInstallFlag, "install", false, "Build and install into ~/.cloudslash/plugins/<name>/ immediately after scaffolding")
	pluginCreateCmd.Flags().StringVar(&pluginOpenFlag, "open", "", "Open target: chatgpt, claude, gemini, perplexity (with --ai), or finder, cursor, code, none")
	PluginCmd.AddCommand(pluginCreateCmd)
	PluginCmd.AddCommand(pluginDevCmd)
	PluginCmd.AddCommand(pluginSearchCmd)
	PluginCmd.AddCommand(pluginInstallCmd)
	PluginCmd.AddCommand(pluginListCmd)
	PluginCmd.AddCommand(pluginEnableCmd)
	PluginCmd.AddCommand(pluginDisableCmd)
	PluginCmd.AddCommand(pluginAuthCmd)
	PluginCmd.AddCommand(pluginUninstallCmd)
	PluginCmd.AddCommand(pluginOutdatedCmd)
	PluginCmd.AddCommand(pluginUpdateCmd)

	rootCmd.AddCommand(PluginCmd)
}

func runPluginCreate(cmd *cobra.Command, args []string) error {
	name := strings.ToLower(args[0])
	if !regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?$`).MatchString(name) {
		return fmt.Errorf("plugin name must use lowercase letters, numbers, and hyphens")
	}

	// Zero-API-key AI plugin authoring mode: emit prompt capsule.
	if cmd.Flags().Changed("ai") {
		desc := strings.TrimSpace(pluginAIDescFlag)
		if desc == "" {
			return fmt.Errorf("missing description for --ai: usage 'cs plugin create %s --ai \"<describe the system>\"'", name)
		}
		prompt := aibridge.BuildPluginPromptCapsule(name, desc, pluginLangFlag, pluginMaxCharsFlag)
		fmt.Println(prompt)
		if aibridge.CopyClipboard(prompt) == nil {
			fmt.Fprintln(os.Stderr, "\n[cloudslash] plugin prompt capsule copied to clipboard.")
		} else {
			fmt.Fprintln(os.Stderr, "\n[cloudslash] clipboard unavailable — copy the prompt capsule above.")
		}
		if target := strings.ToLower(strings.TrimSpace(pluginOpenFlag)); target != "" && target != "none" {
			chatURL, fallback, uErr := aibridge.BuildChatURL(target, prompt)
			if uErr != nil {
				return uErr
			}
			fmt.Fprintf(os.Stderr, "[cloudslash] URL (%s): %s\n", target, chatURL)
			if fallback {
				fmt.Fprintf(os.Stderr, "[cloudslash] note: %s uses clipboard fallback — paste the prompt into the chat.\n", target)
			}
			if bErr := aibridge.OpenBrowser(chatURL); bErr != nil {
				fmt.Fprintf(os.Stderr, "[cloudslash] note: could not open browser automatically (%v) — open the URL above manually.\n", bErr)
			}
		}
		fmt.Fprintf(os.Stderr, "[cloudslash] next: paste the AI reply with 'cs plugin create %s --from-paste' (or '--from-paste -' / '--from-paste <file>').\n", name)
		return nil
	}

	// Zero-API-key AI plugin paste mode: strictly extract allowed files & validate.
	if cmd.Flags().Changed("from-paste") {
		var pasteArgs []string
		if pluginFromPasteFlag != "__clipboard__" && pluginFromPasteFlag != "" {
			pasteArgs = []string{pluginFromPasteFlag}
		} else if len(args) == 2 {
			pasteArgs = []string{args[1]}
		}
		raw, err := readInputSource(pasteArgs)
		if err != nil {
			return err
		}
		dir := "cloudslash-plugin-" + name
		written, report, err := writeAIPluginFromPaste(cmd.Context(), dir, raw, pluginValidateOptions{Timeout: 30 * time.Second})
		if err != nil {
			return err
		}
		for _, f := range written {
			fmt.Printf("  ✓ %s\n", filepath.Join(dir, f))
		}
		fmt.Println()
		printPluginValidationReport(report)
		if !report.Valid {
			return fmt.Errorf("plugin validation failed with %d error(s)", len(report.Errors))
		}
		return nil
	}

	if len(args) > 1 {
		return fmt.Errorf("unexpected extra argument %q", args[1])
	}

	lang, err := normalizePluginLang(pluginLangFlag)
	if err != nil {
		return err
	}
	pluginName := "cloudslash-plugin-" + name
	displayName := strings.ToUpper(name[:1]) + name[1:]

	ok := lipgloss.NewStyle().Foreground(lipgloss.Color("#4E876A")).Bold(true)
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#71717A"))
	accent := lipgloss.NewStyle().Foreground(lipgloss.Color("#5BA899")).Bold(true)
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#F4F4F5"))

	opts := pluginScaffoldOptions{
		Name:        displayName,
		StructName:  toPascalIdent(displayName),
		NameLower:   name,
		RepoName:    pluginName,
		Author:      detectDefaultAuthor(),
		Category:    "cloud",
		Description: displayName + " provider plugin for CloudSlash",
		Starter:     pluginStarterFlag,
	}
	autoInstall := pluginInstallFlag
	openTarget := strings.ToLower(strings.TrimSpace(pluginOpenFlag))

	// Interactive click-click wizard when attached to a real terminal (unless -y/--yes).
	useWizard := lang == "go" && ((isInteractiveTerminal() && !pluginYesFlag) || pluginWizardFlag)
	if useWizard {
		starterMode := "starter"
		if cmd.Flags().Changed("starter") && !pluginStarterFlag {
			starterMode = "skeleton"
		}
		if !cmd.Flags().Changed("install") {
			autoInstall = true
		}
		openOpts := []huh.Option[string]{}
		if _, err := exec.LookPath("cursor"); err == nil {
			openOpts = append(openOpts, huh.NewOption("Open in Cursor", "cursor"))
		}
		if _, err := exec.LookPath("code"); err == nil {
			openOpts = append(openOpts, huh.NewOption("Open in VS Code", "code"))
		}
		openOpts = append(openOpts,
			huh.NewOption("Open folder in Finder / File Manager", "finder"),
			huh.NewOption("Stay in terminal", "none"),
		)
		if openTarget == "" {
			openTarget = "finder"
			if len(openOpts) > 0 {
				openTarget = openOpts[0].Value
			}
		}

		fmt.Println(title.Render("CLOUDSLASH PLUGIN CREATOR"))
		fmt.Println(dim.Render("  Build a standalone gRPC provider plugin in seconds (Apache-2.0 SDK v1.1.0-beta.1)"))
		fmt.Println()

		form := huh.NewForm(
			huh.NewGroup(
				huh.NewSelect[string]().
					Title("What will this plugin scan?").
					Options(
						huh.NewOption("Cloud / Infrastructure API (VMs, volumes, buckets, DNS)", "cloud"),
						huh.NewOption("Database / Storage (Postgres, Redis, Snowflake, S3)", "database"),
						huh.NewOption("Kubernetes / Containers (pods, PVCs, nodes, registries)", "k8s"),
						huh.NewOption("SaaS / Git / CI (repos, runners, seats, licenses)", "saas"),
						huh.NewOption("Custom / Internal Platform", "custom"),
					).
					Value(&opts.Category),
				huh.NewInput().
					Title("Short description").
					Value(&opts.Description),
				huh.NewInput().
					Title("GitHub username or organization").
					Description("Used for go.mod, manifest.yaml, and GitHub Release URLs").
					Value(&opts.Author),
				huh.NewSelect[string]().
					Title("Starter code").
					Options(
						huh.NewOption("Runnable starter (Recommended — streams 2 sample resources + 1 waste finding immediately)", "starter"),
						huh.NewOption("Strict empty skeleton (fails until you implement Scan)", "skeleton"),
					).
					Value(&starterMode),
				huh.NewConfirm().
					Title("Build & install into ~/.cloudslash/plugins/" + name + "/ right now?").
					Affirmative("Yes, build & install").
					Negative("No, scaffold only").
					Value(&autoInstall),
				huh.NewSelect[string]().
					Title("After scaffolding").
					Options(openOpts...).
					Value(&openTarget),
			),
		)
		if err := form.Run(); err != nil {
			return err
		}
		opts.Starter = (starterMode == "starter")
		if clean := sanitizeHandle(opts.Author); clean != "" {
			opts.Author = clean
		} else {
			opts.Author = "yourname"
		}
	}

	fmt.Println(title.Render("PLUGIN SCAFFOLD GENERATOR"))
	fmt.Println()

	dir := pluginName
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed to create directory: %w", err)
	}

	if lang != "go" {
		scriptFiles, err := renderScriptPluginFiles(opts, lang, dir)
		if err != nil {
			return err
		}
		for _, f := range scriptFiles {
			fmt.Printf("  %s %s\n", ok.Render("✓"), f)
		}
		absDir, _ := filepath.Abs(dir)
		fmt.Println()
		fmt.Println(ok.Render("  Script plugin scaffolded (" + lang + "): " + absDir))
		if openTarget != "" && openTarget != "none" {
			if openErr := openPluginDirectory(absDir, openTarget); openErr == nil {
				fmt.Printf("  %s Opened folder (%s)\n", ok.Render("✓"), openTarget)
			}
		}
		fmt.Println()
		fmt.Println(accent.Render("  Commands:"))
		fmt.Println(dim.Render("    cd " + dir))
		fmt.Println(dim.Render("    cs plugin validate .               # validate manifest & run script schema check"))
		fmt.Println(dim.Render("    cs scan --allow-unsigned           # after placing alongside cloudslash-plugin-script"))
		return nil
	}

	kitFiles, err := renderPluginKitFiles(opts, dir)
	if err != nil {
		return err
	}
	for _, f := range kitFiles {
		fmt.Printf("  %s %s\n", ok.Render("✓"), f)
	}

	// go.mod — plugins depend on the SDK and go-plugin, never on the core.
	goMod := fmt.Sprintf(`module github.com/%s/%s

go 1.26

require (
	github.com/wearedevilabs/cloudslash-plugin-sdk v1.1.0-beta.1
	github.com/hashicorp/go-plugin v1.7.0
)
`, opts.Author, pluginName)

	// Makefile
	makefile := fmt.Sprintf(`BINARY = %s

.PHONY: build test dev install clean

build:
	go build -o $(BINARY) .

test:
	go test -v ./...

dev:
	cs plugin dev

install: build
	mkdir -p ~/.cloudslash/plugins/%s
	cp $(BINARY) plugin.json ~/.cloudslash/plugins/%s/

clean:
	rm -f $(BINARY)
`, pluginName, name, name)

	envPrefix := strings.ToUpper(strings.ReplaceAll(name, "-", "_"))

	// manifest.yaml — used by `cs plugin publish` and `cs plugin verify`
	manifestYAML := fmt.Sprintf(`name: %s
version: 0.1.0
type: provider
description: %q
author: %s
license: Apache-2.0
repository: https://github.com/%s/%s
tags:
  - %s
  - %s
cloudslash_min_version: "2.0.0"
auth:
  summary: "Authenticate %s using an OS Keychain token (run: cs plugin auth %s)."
  env_vars:
    - %s_*
  methods:
    - type: secret
      label: "%s API Token (stored encrypted in OS Keychain)"
      env_var: %s_TOKEN
`, name, opts.Description, opts.Author, opts.Author, pluginName, name, opts.Category, displayName, name, envPrefix, displayName, envPrefix)

	// plugin.json — manifest v2, the npm-style distribution manifest.
	// `cs plugin publish --version=v0.1.0` automatically fills real SHA-256 digests and uploads all 4 platforms.
	pluginJSON := fmt.Sprintf(`{
  "schema_version": 2,
  "name": %q,
  "version": "0.1.0",
  "type": "provider",
  "description": %q,
  "author": { "name": %q },
  "tags": [%q, %q],
  "auth": {
    "summary": "Authenticate %s using an OS Keychain token (run: cs plugin auth %s).",
    "env_vars": ["%s_*"],
    "methods": [
      {
        "type": "secret",
        "label": "%s API Token (stored encrypted in OS Keychain)",
        "env_var": "%s_TOKEN"
      }
    ]
  },
  "capabilities": { "discovery": true, "remediation": true },
  "cloudslash_min_version": "2.0.0",
  "entrypoints": {
    "binary": { "command": %q, "protocol": "grpc+goplugin" }
  },
  "assets": [
    { "platform": "linux/amd64", "url": "https://github.com/%s/%s/releases/download/v0.1.0/%s_linux_amd64", "sha256": "0000000000000000000000000000000000000000000000000000000000000000" },
    { "platform": "linux/arm64", "url": "https://github.com/%s/%s/releases/download/v0.1.0/%s_linux_arm64", "sha256": "0000000000000000000000000000000000000000000000000000000000000000" },
    { "platform": "darwin/amd64", "url": "https://github.com/%s/%s/releases/download/v0.1.0/%s_darwin_amd64", "sha256": "0000000000000000000000000000000000000000000000000000000000000000" },
    { "platform": "darwin/arm64", "url": "https://github.com/%s/%s/releases/download/v0.1.0/%s_darwin_arm64", "sha256": "0000000000000000000000000000000000000000000000000000000000000000" }
  ]
}
`, name, opts.Description, opts.Author, name, opts.Category,
		displayName, name, envPrefix, displayName, envPrefix,
		pluginName,
		opts.Author, pluginName, pluginName,
		opts.Author, pluginName, pluginName,
		opts.Author, pluginName, pluginName,
		opts.Author, pluginName, pluginName,
	)

	// Write static utility files for compilation and dependencies.
	for _, item := range []struct{ name, content string }{
		{"go.mod", goMod},
		{"Makefile", makefile},
		{"manifest.yaml", manifestYAML},
		{"plugin.json", pluginJSON},
	} {
		path := filepath.Join(dir, item.name)
		if err := os.WriteFile(path, []byte(item.content), 0644); err != nil {
			return fmt.Errorf("failed to write %s: %w", item.name, err)
		}
		fmt.Printf("  %s %s\n", ok.Render("✓"), item.name)
	}

	absDir, _ := filepath.Abs(dir)
	fmt.Println()
	fmt.Println(ok.Render("  Plugin scaffolded: " + absDir))

	if autoInstall {
		fmt.Println()
		fmt.Println(title.Render("BUILDING & INSTALLING LOCALLY..."))
		installDir, buildErr := buildAndInstallPluginDir(cmd.Context(), absDir)
		if buildErr != nil {
			fmt.Printf("  %s Auto-build skipped: %v\n", pubWarn.Render("⚠"), buildErr)
			fmt.Println(dim.Render("  You can build manually anytime with: cd " + dir + " && cs plugin dev"))
		} else {
			fmt.Printf("  %s Installed live into %s\n", ok.Render("✓"), installDir)
		}
	}

	if openTarget != "" && openTarget != "none" {
		if openErr := openPluginDirectory(absDir, openTarget); openErr == nil {
			fmt.Printf("  %s Opened folder (%s)\n", ok.Render("✓"), openTarget)
		}
	}

	fmt.Println()
	fmt.Println(accent.Render("  What's inside & how to build:"))
	fmt.Println(dim.Render("    • Read AGENTS.md inside the folder — full CRN, SDK v1.1.0-beta.1, S.A.U. & AI-assistant rules"))
	fmt.Println(dim.Render("    • Edit main.go  — implement Scan() (and optional Remediate()/Unwind())"))
	fmt.Println()
	fmt.Println(accent.Render("  Commands:"))
	fmt.Println(dim.Render("    cd " + dir))
	fmt.Println(dim.Render("    go test -v ./...                   # run unit tests"))
	fmt.Println(dim.Render("    cs plugin dev                      # rebuild & install into ~/.cloudslash/plugins/" + name + "/"))
	fmt.Println(dim.Render("    cs tui --allow-unsigned            # see your plugin's nodes, waste & graph LIVE in the TUI"))
	fmt.Println(dim.Render("    cs plugin publish --version=v0.1.0 # build all 4 platforms & publish a GitHub Release"))

	return nil
}

// pluginData provides context required to generate template parameters.
type pluginData struct {
	Name       string // e.g. "Acme-cloud"
	StructName string // valid Go identifier, e.g. "AcmeCloud"
	NameLower  string // e.g. "acme-cloud"
}

func toPascalIdent(s string) string {
	var b strings.Builder
	upper := true
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			if upper && r >= 'a' && r <= 'z' {
				r -= 'a' - 'A'
			}
			b.WriteRune(r)
			upper = false
		} else {
			upper = true
		}
	}
	res := b.String()
	if res == "" || (res[0] >= '0' && res[0] <= '9') {
		return "Custom" + res
	}
	return res
}

// renderPluginTemplate scaffolds the universal plugin code for any resource, signal, or system,
// with Scan() and S.A.U. Unwind() / ApplyQuarantine() / CheckReversibility() hooks.
func renderPluginTemplate(providerName, outputDir string) error {
	nameLower := strings.ToLower(providerName)
	data := pluginData{
		Name:       providerName,
		StructName: toPascalIdent(providerName),
		NameLower:  nameLower,
	}

	type fileSpec struct {
		name string
		tmpl string
	}

	specs := []fileSpec{
		{name: "main.go", tmpl: pluginMainTmpl},
		{name: "README.md", tmpl: pluginReadmeTmpl},
	}

	for _, spec := range specs {
		t, err := template.New("plugin").Parse(spec.tmpl)
		if err != nil {
			return fmt.Errorf("renderPluginTemplate: parse %q: %w", spec.name, err)
		}

		var buf bytes.Buffer
		if err := t.Execute(&buf, data); err != nil {
			return fmt.Errorf("renderPluginTemplate: template %q: %w", spec.name, err)
		}

		dest := filepath.Join(outputDir, spec.name)
		if err := os.WriteFile(dest, buf.Bytes(), 0644); err != nil {
			return fmt.Errorf("renderPluginTemplate: write %s: %w", dest, err)
		}
	}

	return nil
}

func runPluginDev(cmd *cobra.Command, args []string) error {
	mf, err := loadPublishManifest()
	if err != nil {
		return err
	}
	binName := fmt.Sprintf("cloudslash-plugin-%s", mf.Name)
	fmt.Println(pubTitle.Render("CLOUDSLASH PLUGIN DEV"))
	fmt.Printf("  Syncing dependencies & building %s (%s)...\n", binName, mf.Name)

	tidyCmd := exec.CommandContext(cmd.Context(), "go", "mod", "tidy")
	tidyCmd.Stdout = os.Stdout
	tidyCmd.Stderr = os.Stderr
	if err := tidyCmd.Run(); err != nil {
		return fmt.Errorf("go mod tidy failed: %w", err)
	}

	buildCmd := exec.CommandContext(cmd.Context(), "go", "build", "-o", binName, ".")
	buildCmd.Stdout = os.Stdout
	buildCmd.Stderr = os.Stderr
	if err := buildCmd.Run(); err != nil {
		return fmt.Errorf("go build failed: %w", err)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	installDir := filepath.Join(home, ".cloudslash", "plugins", mf.Name)
	if err := os.MkdirAll(installDir, 0755); err != nil {
		return err
	}

	binBytes, err := os.ReadFile(binName)
	if err != nil {
		return err
	}
	destBin := filepath.Join(installDir, binName)
	if err := os.WriteFile(destBin, binBytes, 0755); err != nil {
		return err
	}
	if pjBytes, err := os.ReadFile("plugin.json"); err == nil {
		_ = os.WriteFile(filepath.Join(installDir, "plugin.json"), pjBytes, 0644)
	}

	fmt.Printf("  %s Installed to %s\n", pubOK.Render("✓"), installDir)
	fmt.Println(pubDim.Render("  Run `cloudslash scan --allow-unsigned` to test your plugin live."))
	return nil
}

// pluginMainTmpl contains a compilable universal gRPC plugin skeleton.
// Only 2 core workflows to implement: Scan() and Unwind() (via ApplyQuarantine / CheckReversibility).
const pluginMainTmpl = `// Code generated by cloudslash plugin create. DO NOT EDIT the header.
package main

import (
	"context"
	"fmt"

	"github.com/hashicorp/go-plugin"
	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared"
	pb "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
)

// {{.StructName}}Provider implements the CloudSlash universal gRPC provider & remediator plugin interfaces.
type {{.StructName}}Provider struct {
	pb.UnimplementedProviderServer
	pb.UnimplementedRemediatorServer
}

func (p *{{.StructName}}Provider) Handshake(_ context.Context, req *pb.HandshakeRequest) (*pb.HandshakeResponse, error) {
	compatible := req != nil && req.CoreVersion != ""
	return &pb.HandshakeResponse{Compatible: compatible, PluginVersion: "0.1.0", Message: "{{.Name}} plugin ready"}, nil
}

func (p *{{.StructName}}Provider) GetMetadata(_ context.Context, _ *pb.GetMetadataRequest) (*pb.GetMetadataResponse, error) {
	return &pb.GetMetadataResponse{
		PluginName:    "cloudslash-plugin-{{.NameLower}}",
		PluginVersion: "0.1.0",
		ProviderName:  "{{.Name}}",
		Capabilities: []*pb.Capability{
			{Name: "discovery", Version: "1.0.0", Available: true},
			{Name: "remediation", Version: "1.0.0", Available: true},
		},
	}, nil
}

// 1. Scan discovers any entities, signals, or waste and streams ScanResponse batches into the Universal Graph.
// Example CRN: "crn:devi:{{.NameLower}}:<scope>:<service>:<kind>:<namespace>:<id>"
func (p *{{.StructName}}Provider) Scan(req *pb.ScanRequest, stream pb.Provider_ScanServer) error {
	_ = req
	_ = stream

	// Quickstart: replace the error below with your API calls and stream batches:
	//
	//   props, _ := json.Marshal(map[string]any{
	//       "name":     "example-node",
	//       "region":   "us-east-1",
	//       "is_waste": true,
	//   })
	//   crn := "crn:devi:{{.NameLower}}:us-east-1:compute:instance:default:node-001"
	//   return stream.Send(&pb.ScanResponse{
	//       Nodes: []*pb.Node{
	//           {Crn: crn, Properties: props, Cost: 42.00},
	//       },
	//       Findings: []*pb.Finding{
	//           {
	//               Crn: crn, IsWaste: true, RiskScore: 70,
	//               Reason: "Idle for 14+ days", SuggestedAction: "stop",
	//               ProjectedSavingsUsd: 42.00,
	//           },
	//       },
	//   })

	return fmt.Errorf("{{.NameLower}} scan is not implemented")
}

// 2. Unwind captures the S.A.U. State Capsule so any optimization or cleanup is 100% reversible.
func (p *{{.StructName}}Provider) Unwind(crn string, properties map[string]string) (map[string]string, error) {
	capsule := map[string]string{"crn": crn, "sau_capsule": "v1"}
	for k, v := range properties {
		capsule[k] = v
	}
	return capsule, nil
}

// CheckReversibility tells S.A.U. whether this specific entity is safe to quarantine/unwind.
func (p *{{.StructName}}Provider) CheckReversibility(_ context.Context, req *pb.ReversibilityRequest) (*pb.ReversibilityProof, error) {
	// Report Safe only after the plugin can actually prove the action is reversible
	// (for example a real snapshot exists). Unsupported until you implement it.
	return &pb.ReversibilityProof{Safe: false, Reason: "{{.Name}} plugin has not implemented reversibility checks"}, nil
}

// ApplyQuarantine executes the S.A.U. quarantine transition and returns the State Capsule manifest.
func (p *{{.StructName}}Provider) ApplyQuarantine(_ context.Context, req *pb.QuarantineRequest) (*pb.QuarantineResponse, error) {
	// Unsupported until implemented. Only return Success after the resource has
	// really been moved into a hold state; never report success for a no-op.
	return &pb.QuarantineResponse{Success: false}, fmt.Errorf("{{.Name}} plugin does not implement quarantine")
}

// Remediate executes (or dry-runs) a reviewed action such as stop, start, or delete on a target CRN.
func (p *{{.StructName}}Provider) Remediate(_ context.Context, req *pb.RemediateRequest) (*pb.RemediateResponse, error) {
	if req == nil || req.Crn == "" {
		return &pb.RemediateResponse{Success: false, Error: "missing CRN"}, nil
	}
	return &pb.RemediateResponse{
		Success: false,
		Error:   "{{.NameLower}} remediation is not implemented",
	}, nil
}

func main() {
	impl := &{{.StructName}}Provider{}
	plugin.Serve(&plugin.ServeConfig{
		HandshakeConfig: shared.Handshake,
		Plugins: map[string]plugin.Plugin{
			"provider":   &shared.ProviderPlugin{Impl: impl},
			"remediator": &shared.RemediatorPlugin{Impl: impl},
		},
		GRPCServer: plugin.DefaultGRPCServer,
	})
}
`

// pluginReadmeTmpl contains the developer instructions for a new plugin.
const pluginReadmeTmpl = `# cloudslash-plugin-{{.NameLower}}

CloudSlash provider plugin for **{{.Name}}** (Apache-2.0, built on ` + "`github.com/wearedevilabs/cloudslash-plugin-sdk v1.1.0-beta.1`" + `).

> Tip: See **[AGENTS.md](./AGENTS.md)** for the full CRN grammar, SDK v1.1.0-beta.1 proto reference, TUI property keys, and AI-assistant authoring rules.

## Quickstart

` + "```bash" + `
go test -v ./...                       # run unit tests
cs plugin dev                          # compile & install into ~/.cloudslash/plugins/{{.NameLower}}/
cs tui --allow-unsigned                # inspect discovered resources, waste & topology live in the TUI
cs scan --allow-unsigned --format=json # run headless JSON scan
` + "```" + `

## Implement Scan

Stream ` + "`pb.Node`" + `, ` + "`pb.Edge`" + `, and ` + "`pb.Finding`" + ` batches inside ` + "`Scan()`" + ` in ` + "`main.go`" + `:

` + "```go" + `
crn := "crn:devi:{{.NameLower}}:us-east-1:compute:instance:default:node-01"
props, _ := json.Marshal(map[string]any{
    "name":             "node-01",
    "region":           "us-east-1",
    "is_waste":         true,
    "monthly_cost_usd": 42.0,
})
return stream.Send(&pb.ScanResponse{
    Nodes: []*pb.Node{
        {Crn: crn, Properties: props, Cost: 42.0},
    },
    Findings: []*pb.Finding{
        {
            Crn: crn, IsWaste: true, RiskScore: 70,
            Reason: "Idle for 14+ days", SuggestedAction: "stop",
            ProjectedSavingsUsd: 42.0,
        },
    },
})
` + "```" + `

## Architecture

` + "```text" + `
CloudSlash Core                  Plugin binary (child process)
  │  Handshake()  ──────────────►  │
  │  Scan()       ──────────────►  │  provider discovery (read-only)
  │               ◄─ ScanResponse  │  nodes + edges + findings
  │  Remediate()  ──────────────►  │  optional S.A.U. reversible action
` + "```" + `

Full guide: https://docs.cloudslash.dev/building-plugins

## Publish & share (all 4 platforms)

` + "```bash" + `
GITHUB_TOKEN=<token> cs plugin publish --version=v0.1.0
` + "```" + `

` + "`cs plugin publish`" + ` cross-compiles ` + "`darwin/linux`" + ` × ` + "`arm64/amd64`" + `, generates SHA-256 digests + v2 ` + "`plugin.json`" + `, and publishes a GitHub Release that anyone can install with ` + "`cs plugin install github:<owner>/cloudslash-plugin-{{.NameLower}}`" + `.
`

func runRegistrySearch(cmd *cobra.Command, args []string) error {
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00FF99"))
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#9D8FB0"))
	typeBadge := func(t registry.PackageType) string {
		switch t {
		case registry.PackageTypePlugin:
			return lipgloss.NewStyle().Foreground(lipgloss.Color("#6D28D9")).Bold(true).Render("plugin")
		case registry.PackageTypePolicy:
			return lipgloss.NewStyle().Foreground(lipgloss.Color("#F5A623")).Bold(true).Render("policy")
		default:
			return string(t)
		}
	}

	query := ""
	if len(args) > 0 {
		query = args[0]
	}

	results, err := registry.NewCatalogClient().Search(query, registryTypeFilter)
	if err != nil {
		return fmt.Errorf("search failed: %w", err)
	}

	if len(results) == 0 {
		fmt.Println(dim.Render("No packages found."))
		return nil
	}

	fmt.Println(title.Render("CLOUDSLASH REGISTRY"))
	fmt.Println()
	fmt.Printf("  %-22s %-8s %-10s %s\n",
		dim.Render("NAME"), dim.Render("TYPE"), dim.Render("VERSION"), dim.Render("DESCRIPTION"))
	fmt.Println(dim.Render("  " + strings.Repeat("─", 70)))

	for _, pkg := range results {
		fmt.Printf("  %-22s %-8s %-10s %s\n",
			pkg.Name, typeBadge(registry.PackageType(pkg.Type)), pkg.Version,
			truncStrReg(pkg.Description, 40))
	}

	fmt.Printf("\n  %s\n", dim.Render(fmt.Sprintf("%d packages found", len(results))))
	return nil
}

func runRegistryInstall(cmd *cobra.Command, args []string) error {
	return runRegistryInstallByName(cmd.Context(), args[0])
}

// runRegistryInstallByName routes plugin installations consistently,
// allowing both manual CLI execution and interactive wizard prompts.
//
// Accepted refs (npm-style):
//
//	plugin install aws                    # registry, latest
//	plugin install aws@^2.0.0             # registry, semver range
//	plugin install github:owner/repo      # peer-to-peer from GitHub
//	plugin install github:owner/repo@v1   # peer-to-peer, pinned ref
//	plugin install owner/repo             # legacy GitHub-release form
func runRegistryInstallByName(ctx context.Context, name string) error {
	ok := lipgloss.NewStyle().Foreground(lipgloss.Color("#A8E6CF")).Bold(true)
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#9D8FB0"))
	progress := lipgloss.NewStyle().Foreground(lipgloss.Color("#F5A623"))
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#FF6B9D"))

	fmt.Println(progress.Render(fmt.Sprintf("  Resolving %s...", name)))

	res, err := ops.Install(ctx, name)
	if err != nil {
		fmt.Println(errStyle.Render(fmt.Sprintf("  Install failed: %s", err)))
		return err
	}

	switch {
	case res.Manifest != nil:
		if res.PeerToPeer {
			fmt.Println(dim.Render("  Source: peer-to-peer from GitHub (not registry-verified)."))
		}
		fmt.Println(ok.Render(fmt.Sprintf("  Installed %s %s (%s)", res.Manifest.Name, res.Manifest.Version, res.Manifest.Type)))
		fmt.Println(dim.Render("  Sandbox: strict per-plugin env isolation (" + strings.Join(ops.InspectPluginAuth(res.Manifest.Name).AllowedEnv, ", ") + ")"))
		fmt.Println(dim.Render("  Connect: " + ops.PluginConnectHint(res.Manifest.Name)))
		fmt.Println(dim.Render("  The plugin is discovered automatically on the next scan."))
	case res.DestPath != "":
		fmt.Println(ok.Render(fmt.Sprintf("  Installed plugin to %s", res.DestPath)))
		fmt.Println(dim.Render("  The plugin is discovered automatically on the next scan."))
	default:
		switch res.Kind {
		case "plugin":
			fmt.Println(ok.Render(fmt.Sprintf("  Installed plugin '%s' to %s", name, res.InstallDir)))
			fmt.Println(dim.Render("  The plugin is discovered automatically on the next scan."))
		case "policy":
			fmt.Println(ok.Render(fmt.Sprintf("  Installed policy '%s' to %s", name, res.InstallDir)))
			fmt.Println(dim.Render("  Policy will be evaluated on next scan."))
		}
	}
	return nil
}

func runRegistryList(cmd *cobra.Command, args []string) error {
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00FF99"))
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#9D8FB0"))
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#A8E6CF")).Bold(true)
	pluginBadge := lipgloss.NewStyle().Foreground(lipgloss.Color("#6D28D9")).Bold(true)
	policyBadge := lipgloss.NewStyle().Foreground(lipgloss.Color("#F5A623")).Bold(true)

	home, _ := os.UserHomeDir()
	baseDir := filepath.Join(home, ".cloudslash")

	fmt.Println(title.Render("INSTALLED PACKAGES"))
	fmt.Println()

	found := false

	// Verify which plugins are actively loaded vs just sitting on disk.
	discovered := plugin.DiscoverAll()
	loadedSet := make(map[string]bool)
	for _, p := range discovered {
		loadedSet[strings.ToLower(p.Name)] = true
	}

	pluginDir := filepath.Join(baseDir, "plugins")
	if entries, err := os.ReadDir(pluginDir); err == nil {
		seenPlugins := make(map[string]bool)
		for _, e := range entries {
			var pluginName string
			if e.IsDir() {
				pluginName = e.Name()
			} else if strings.HasPrefix(e.Name(), "cloudslash-plugin-") {
				pluginName = strings.TrimPrefix(e.Name(), "cloudslash-plugin-")
			} else {
				continue
			}

			normName := strings.ToLower(pluginName)
			if seenPlugins[normName] {
				continue
			}
			seenPlugins[normName] = true

			status := dim.Render("installed")
			if e.IsDir() {
				if _, dErr := os.Stat(filepath.Join(pluginDir, e.Name(), ".disabled")); dErr == nil {
					status = dim.Render("disabled")
				} else if loadedSet[normName] {
					status = okStyle.Render("active")
				}
			} else if loadedSet[normName] {
				status = okStyle.Render("active")
			}
			fmt.Printf("  %-22s %s  %s\n", pluginName, pluginBadge.Render("plugin"), status)
			found = true
		}
	}

	// Iterate over local policy packs.
	policyDir := filepath.Join(baseDir, "policies")
	if entries, err := os.ReadDir(policyDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			// Consider the policy active only if the mandatory rules file exists.
			rulesPath := filepath.Join(policyDir, e.Name(), "rules.yaml")
			status := dim.Render("installed")
			if _, err := os.Stat(rulesPath); err == nil {
				status = okStyle.Render("active")
			}
			fmt.Printf("  %-22s %s  %s\n", e.Name(), policyBadge.Render("policy"), status)
			found = true
		}
	}

	if !found {
		fmt.Println(dim.Render("  No packages installed."))
		fmt.Println(dim.Render("  Run 'cs plugin search' to browse available packages."))
	}

	return nil
}

func runRegistryUninstall(cmd *cobra.Command, args []string) error {
	name := args[0]
	ok := lipgloss.NewStyle().Foreground(lipgloss.Color("#A8E6CF")).Bold(true)
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#FF6B9D"))

	kind, err := ops.Uninstall(name)
	if err != nil {
		fmt.Println(errStyle.Render(fmt.Sprintf("  %v", err)))
		return nil
	}

	fmt.Println(ok.Render(fmt.Sprintf("  Uninstalled %s '%s'", kind, name)))
	return nil
}

// truncStrReg safely cuts strings.
// Defined locally to prevent import loops with the TUI package.
func truncStrReg(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	if maxLen < 4 {
		return s[:maxLen]
	}
	return s[:maxLen-3] + "..."
}

// publishManifest is the expected shape of manifest.yaml in a plugin repository.
// Authors fill this in; cs plugin publish reads it to populate the release metadata.
type publishManifest struct {
	Name             string   `yaml:"name"`
	Version          string   `yaml:"version"`
	Description      string   `yaml:"description"`
	Author           string   `yaml:"author"`
	License          string   `yaml:"license"`
	Tags             []string `yaml:"tags"`
	CloudSlashMinVer string   `yaml:"cloudslash_min_version"`
}

var (
	publishVersion    string
	publishSkipSign   bool
	publishNoRegPR    bool
	publishGHToken    string
	publishPlatforms  string
	publishEd25519Key string
)

// Lipgloss palette — consistent with the rest of the CLI's futureglass aesthetic.
var (
	pubTitle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00FF99"))
	pubDim   = lipgloss.NewStyle().Foreground(lipgloss.Color("#9D8FB0"))
	pubOK    = lipgloss.NewStyle().Foreground(lipgloss.Color("#A8E6CF")).Bold(true)
	pubWarn  = lipgloss.NewStyle().Foreground(lipgloss.Color("#F5A623"))
	pubFail  = lipgloss.NewStyle().Foreground(lipgloss.Color("#FF6B9D")).Bold(true)
)

var pluginPublishCmd = &cobra.Command{
	Use:   "publish",
	Short: "Publish a plugin to the CloudSlash Registry",
	Long: `Cross-compiles the plugin for all supported platforms, generates SHA-256
checksums, creates a GitHub Release with the binaries as assets, and prints
the catalog listing URL. CloudSlash does not take ownership of the source.

The publish workflow:
  1. Reads manifest.yaml in the current directory
  2. Cross-compiles for all target platforms (CGO_ENABLED=0)
  3. Generates checksums.txt
  4. Signs binaries with Cosign (if installed, skippable)
  5. Creates a GitHub Release and uploads all dist/ assets
  6. Prints catalog listing instructions

Examples:
  cs plugin publish --version=v1.0.0
  cs plugin publish --version=v1.2.0 --skip-signing
  cs plugin publish --version=v2.0.0 --github-token=ghp_xxx`,
	RunE: runPluginPublish,
}

func initPluginSection_1() {
	pluginPublishCmd.Flags().StringVar(&publishVersion, "version", "", "Semver release tag, e.g. v1.0.0 (required)")
	pluginPublishCmd.Flags().BoolVar(&publishSkipSign, "skip-signing", false, "Skip Cosign binary signing")
	pluginPublishCmd.Flags().BoolVar(&publishNoRegPR, "no-registry-pr", false, "Skip registry submission instructions")
	pluginPublishCmd.Flags().StringVar(&publishGHToken, "github-token", "", "GitHub personal access token (falls back to GITHUB_TOKEN env)")
	pluginPublishCmd.Flags().StringVar(&publishPlatforms, "platforms", "linux/amd64,linux/arm64,darwin/amd64,darwin/arm64", "Comma-separated target platforms")
	pluginPublishCmd.Flags().StringVar(&publishEd25519Key, "ed25519-key", "", "Hex-encoded Ed25519 private key or seed for native signing (falls back to CLOUDSLASH_ED25519_PRIVATE_KEY env)")

	PluginCmd.AddCommand(pluginPublishCmd)
}

func runPluginPublish(cmd *cobra.Command, args []string) error {
	if publishVersion == "" {
		return errors.New("--version is required, e.g. --version=v1.0.0")
	}
	if !strings.HasPrefix(publishVersion, "v") {
		return fmt.Errorf("version must start with 'v' (got: %q)", publishVersion)
	}

	// --- 1. Read and validate manifest.yaml ---------------------------------

	mf, err := loadPublishManifest()
	if err != nil {
		return err
	}

	fmt.Println(pubTitle.Render("CLOUDSLASH PLUGIN PUBLISH"))
	fmt.Printf("  Plugin:  %s\n", mf.Name)
	fmt.Printf("  Version: %s\n", publishVersion)
	fmt.Printf("  Author:  %s\n", mf.Author)
	fmt.Println()

	// --- 2. Cross-compile for all target platforms --------------------------

	if err := os.MkdirAll("dist", 0755); err != nil {
		return fmt.Errorf("creating dist/ directory: %w", err)
	}

	platforms := strings.Split(publishPlatforms, ",")
	var binaries []string

	fmt.Println(pubTitle.Render("Building binaries..."))
	for _, plat := range platforms {
		plat = strings.TrimSpace(plat)
		parts := strings.SplitN(plat, "/", 2)
		if len(parts) != 2 {
			fmt.Printf("  %s skipping malformed platform %q\n", pubWarn.Render("⚠"), plat)
			continue
		}
		goos, goarch := parts[0], parts[1]

		// Convention: cloudslash-plugin-{name}_{os}_{arch}
		outName := fmt.Sprintf("dist/cloudslash-plugin-%s_%s_%s", mf.Name, goos, goarch)

		fmt.Printf("  Building %s/%s...\n", goos, goarch)

		buildCmd := exec.Command("go", "build",
			"-o", outName,
			"-ldflags", fmt.Sprintf("-X main.Version=%s", publishVersion),
			".",
		)
		// CGO_ENABLED=0 is essential for static cross-compiled binaries that run
		// on the target without needing a matching libc version.
		buildCmd.Env = append(os.Environ(),
			"GOOS="+goos,
			"GOARCH="+goarch,
			"CGO_ENABLED=0",
		)
		buildCmd.Stdout = os.Stdout
		buildCmd.Stderr = os.Stderr

		if err := buildCmd.Run(); err != nil {
			return fmt.Errorf("build failed for %s/%s: %w", goos, goarch, err)
		}

		fmt.Printf("  %s %s\n", pubOK.Render("✓"), outName)
		binaries = append(binaries, outName)
	}
	fmt.Println()

	// --- 3. Generate checksums.txt ------------------------------------------

	fmt.Println(pubTitle.Render("Generating checksums..."))
	checksumPath := "dist/checksums.txt"
	if err := generateChecksums(binaries, checksumPath); err != nil {
		return fmt.Errorf("generating checksums: %w", err)
	}
	fmt.Printf("  %s %s\n\n", pubOK.Render("✓"), checksumPath)

	// --- 4. Sign with Ed25519 and/or Cosign (optional) ----------------------

	if !publishSkipSign {
		edKey := publishEd25519Key
		if edKey == "" {
			edKey = os.Getenv("CLOUDSLASH_ED25519_PRIVATE_KEY")
		}
		if edKey != "" {
			fmt.Println(pubTitle.Render("Signing checksums with Ed25519..."))
			checksumBytes, readErr := os.ReadFile(checksumPath)
			if readErr == nil {
				sigHex, pubHex, signErr := signPayloadEd25519(edKey, checksumBytes)
				if signErr != nil {
					return fmt.Errorf("ed25519 signing failed: %w", signErr)
				}
				_ = os.WriteFile(checksumPath+".ed25519.sig", []byte(sigHex+"\n"), 0644)
				_ = os.WriteFile(checksumPath+".ed25519.pub", []byte(pubHex+"\n"), 0644)
				fmt.Printf("  %s Signed %s (pub: %s...)\n\n", pubOK.Render("✓"), checksumPath, pubHex[:16])
			}
		}

		if cosignPath, lookErr := exec.LookPath("cosign"); lookErr == nil {
			fmt.Println(pubTitle.Render("Signing with Cosign..."))
			for _, bin := range binaries {
				bundlePath := bin + ".bundle"
				signCmd := exec.Command(cosignPath,
					"sign-blob",
					"--bundle", bundlePath,
					bin,
				)
				signCmd.Stdout = os.Stdout
				signCmd.Stderr = os.Stderr
				if err := signCmd.Run(); err != nil {
					fmt.Printf("  %s signing %s: %v\n", pubWarn.Render("⚠"), filepath.Base(bin), err)
				} else {
					fmt.Printf("  %s Signed %s\n", pubOK.Render("✓"), filepath.Base(bin))
				}
			}
			fmt.Println()
		} else {
			fmt.Printf("  %s cosign not found — skipping signing.\n", pubWarn.Render("⚠"))
			fmt.Println(pubDim.Render("  Install: https://docs.sigstore.dev/system_config/installation"))
			fmt.Println()
		}
	}

	// --- 5. Get GitHub token ------------------------------------------------

	ghToken := publishGHToken
	if ghToken == "" {
		ghToken = os.Getenv("GITHUB_TOKEN")
	}
	if ghToken == "" {
		return errors.New("GitHub token required. Set GITHUB_TOKEN env var or use --github-token")
	}

	// --- 6. Detect owner/repo from git remote --------------------------------

	owner, repoName, err := detectGitHubRepo()
	if err != nil {
		return fmt.Errorf("detecting github repo: %w; ensure the 'origin' remote points to a GitHub repository", err)
	}

	fmt.Printf("%s Creating GitHub Release %s on %s/%s...\n",
		pubTitle.Render("Releasing"),
		publishVersion, owner, repoName,
	)

	// --- 6.5. Generate manifest v2 (plugin.json) with real digests -----------

	fmt.Println(pubTitle.Render("Generating plugin.json (manifest v2)..."))
	if err := generatePluginJSON(mf, owner, repoName, publishVersion, binaries, publishPlatforms); err != nil {
		return fmt.Errorf("generating plugin.json: %w", err)
	}
	fmt.Printf("  %s plugin.json (repo root + dist/)\n\n", pubOK.Render("✓"))

	// --- 7. Create the GitHub Release ----------------------------------------

	uploadURL, err := createGitHubRelease(ghToken, owner, repoName, publishVersion, mf.Description)
	if err != nil {
		return fmt.Errorf("creating release: %w", err)
	}
	fmt.Printf("  %s Release created\n\n", pubOK.Render("✓"))

	// --- 8. Upload all dist/ assets ------------------------------------------

	fmt.Println(pubTitle.Render("Uploading assets..."))

	// Include everything in dist/ — binaries, .bundle files, checksums.txt.
	distEntries, err := os.ReadDir("dist")
	if err != nil {
		return fmt.Errorf("reading dist/ directory: %w", err)
	}
	for _, entry := range distEntries {
		if entry.IsDir() {
			continue
		}
		assetPath := filepath.Join("dist", entry.Name())
		fmt.Printf("  Uploading %s...\n", entry.Name())
		if uploadErr := uploadReleaseAsset(ghToken, uploadURL, assetPath, entry.Name()); uploadErr != nil {
			fmt.Printf("  %s upload failed for %s: %v\n", pubFail.Render("✗"), entry.Name(), uploadErr)
		} else {
			fmt.Printf("  %s %s\n", pubOK.Render("✓"), entry.Name())
		}
	}
	fmt.Println()

	// --- 9. Registry submission instructions ---------------------------------

	if !publishNoRegPR {
		fmt.Println(pubTitle.Render("Next: List the release in the community catalog"))
		fmt.Println(pubDim.Render("  Your source and binaries stay in your GitHub repository."))
		fmt.Println()
		fmt.Println("  Open https://registry.cloudslash.dev/publish and sign in.")
		fmt.Printf("  Repository: https://github.com/%s/%s\n", owner, repoName)
		fmt.Printf("  Release:    https://github.com/%s/%s/releases/tag/%s\n", owner, repoName, publishVersion)
		fmt.Println("  Add the hosted gRPC endpoint, or a release binary URL and its SHA-256 checksum.")
		fmt.Println()
	}

	// --- Final summary -------------------------------------------------------

	fmt.Printf("%s Plugin %s %s published!\n",
		pubOK.Render("✓"),
		pubTitle.Render(mf.Name),
		publishVersion,
	)
	fmt.Printf("  https://github.com/%s/%s/releases/tag/%s\n", owner, repoName, publishVersion)

	return nil
}

// loadPublishManifest reads and validates manifest.yaml from the current directory.
func loadPublishManifest() (publishManifest, error) {
	data, err := os.ReadFile("manifest.yaml")
	if errors.Is(err, os.ErrNotExist) {
		return publishManifest{}, errors.New(
			"manifest.yaml not found in current directory.\n" +
				"Create one with at minimum: name, version, description, author, license",
		)
	}
	if err != nil {
		return publishManifest{}, fmt.Errorf("reading manifest.yaml: %w", err)
	}

	var mf publishManifest
	if err := yaml.Unmarshal(data, &mf); err != nil {
		return publishManifest{}, fmt.Errorf("parsing manifest.yaml: %w", err)
	}
	if mf.Name == "" {
		return publishManifest{}, errors.New("manifest.yaml: 'name' field is required")
	}
	return mf, nil
}

// generateChecksums computes SHA-256 for each binary and writes checksums.txt in
// the same format as `sha256sum` output, which pkg/registry/resolver.go expects.
func generateChecksums(files []string, outPath string) error {
	var sb strings.Builder
	for _, f := range files {
		sum, err := sha256File(f)
		if err != nil {
			return fmt.Errorf("hashing %s: %w", f, err)
		}
		sb.WriteString(fmt.Sprintf("%s  %s\n", sum, filepath.Base(f)))
	}
	return os.WriteFile(outPath, []byte(sb.String()), 0644)
}

// generatePluginJSON builds the manifest v2 (plugin.json) from the freshly
// built binaries, with real SHA-256 digests and canonical GitHub Release URLs.
// It writes the manifest to the repo root (for `plugin install github:...`)
// and into dist/ (uploaded as a release asset for the registry crawler).
func generatePluginJSON(mf publishManifest, owner, repo, version string, binaries []string, platforms string) error {
	m := &manifest.Manifest{
		SchemaVersion:        manifest.SchemaVersion,
		Name:                 mf.Name,
		Version:              strings.TrimPrefix(version, "v"),
		Type:                 "provider",
		Description:          mf.Description,
		Author:               &manifest.Person{Name: mf.Author},
		Tags:                 mf.Tags,
		CloudSlashMinVersion: mf.CloudSlashMinVer,
		Source:               "github:" + owner + "/" + repo,
		Entrypoints: &manifest.Entrypoints{
			Binary: &manifest.BinaryEntrypoint{
				Command:  fmt.Sprintf("cloudslash-plugin-%s", mf.Name),
				Protocol: manifest.ProtocolGoPlugin,
			},
		},
	}

	for _, bin := range binaries {
		base := filepath.Base(bin) // cloudslash-plugin-{name}_{os}_{arch}
		trimmed := strings.TrimPrefix(base, fmt.Sprintf("cloudslash-plugin-%s_", mf.Name))
		platform := strings.ReplaceAll(trimmed, "_", "/")
		sum, err := sha256File(bin)
		if err != nil {
			return err
		}
		size := int64(0)
		if info, statErr := os.Stat(bin); statErr == nil {
			size = info.Size()
		}
		m.Assets = append(m.Assets, manifest.Asset{
			Platform:  platform,
			URL:       fmt.Sprintf("https://github.com/%s/%s/releases/download/%s/%s", owner, repo, version, base),
			SHA256:    sum,
			SizeBytes: size,
		})
	}

	if err := manifest.WriteFile("plugin.json", m); err != nil {
		return err
	}
	return manifest.WriteFile(filepath.Join("dist", "plugin.json"), m)
}

// sha256File returns the lowercase hex SHA-256 digest of the file at path.
func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

// signPayloadEd25519 signs payload using a hex-encoded 32-byte Ed25519 seed or 64-byte private key.
func signPayloadEd25519(keyHex string, payload []byte) (sigHex string, pubKeyHex string, err error) {
	rawKey, err := hex.DecodeString(strings.TrimSpace(keyHex))
	if err != nil {
		return "", "", fmt.Errorf("invalid hex key: %w", err)
	}
	var priv ed25519.PrivateKey
	switch len(rawKey) {
	case ed25519.SeedSize:
		priv = ed25519.NewKeyFromSeed(rawKey)
	case ed25519.PrivateKeySize:
		priv = ed25519.PrivateKey(rawKey)
	default:
		return "", "", fmt.Errorf("ed25519 key must be %d-byte seed or %d-byte private key", ed25519.SeedSize, ed25519.PrivateKeySize)
	}
	sig := ed25519.Sign(priv, payload)
	pub := priv.Public().(ed25519.PublicKey)
	return hex.EncodeToString(sig), hex.EncodeToString(pub), nil
}

// detectGitHubRepo extracts owner and repo name from the git origin remote URL.
// Handles both HTTPS and SSH remote formats.
func detectGitHubRepo() (owner, repo string, err error) {
	out, err := exec.Command("git", "remote", "get-url", "origin").Output()
	if err != nil {
		return "", "", fmt.Errorf("git remote get-url origin: %w", err)
	}

	raw := strings.TrimSpace(string(out))
	raw = strings.TrimSuffix(raw, ".git")

	// HTTPS: https://github.com/owner/repo
	if idx := strings.Index(raw, "github.com/"); idx >= 0 {
		rest := raw[idx+len("github.com/"):]
		parts := strings.SplitN(rest, "/", 2)
		if len(parts) == 2 {
			return parts[0], parts[1], nil
		}
	}

	// SSH: git@github.com:owner/repo
	if idx := strings.Index(raw, "github.com:"); idx >= 0 {
		rest := raw[idx+len("github.com:"):]
		parts := strings.SplitN(rest, "/", 2)
		if len(parts) == 2 {
			return parts[0], parts[1], nil
		}
	}

	return "", "", fmt.Errorf("cannot parse GitHub owner/repo from remote: %q", raw)
}

// ghReleasePayload is the request body for the GitHub Releases create endpoint.
type ghReleasePayload struct {
	TagName string `json:"tag_name"`
	Name    string `json:"name"`
	Body    string `json:"body"`
	Draft   bool   `json:"draft"`
}

// createGitHubRelease calls the GitHub Releases API and returns the upload_url
// (template suffix stripped) for subsequent asset uploads.
func createGitHubRelease(token, owner, repo, tag, body string) (string, error) {
	payload := ghReleasePayload{
		TagName: tag,
		Name:    fmt.Sprintf("Plugin release %s", tag),
		Body:    body,
		Draft:   false,
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	url := fmt.Sprintf("https://api.github.com/repos/%s/%s/releases", owner, repo)
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "token "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("GitHub API HTTP %d: %s", resp.StatusCode, string(respBody))
	}

	var result struct {
		UploadURL string `json:"upload_url"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return "", fmt.Errorf("parsing release response: %w", err)
	}

	// GitHub returns upload_url with a {?name,label} template — strip it.
	uploadURL := strings.SplitN(result.UploadURL, "{", 2)[0]
	return uploadURL, nil
}

// uploadReleaseAsset streams a file to the GitHub Release assets endpoint.
func uploadReleaseAsset(token, uploadURL, filePath, name string) error {
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()

	url := fmt.Sprintf("%s?name=%s", uploadURL, name)
	req, err := http.NewRequest(http.MethodPost, url, f)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "token "+token)
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")

	client := &http.Client{Timeout: 5 * time.Minute} // large binaries can be slow
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("upload HTTP %d: %s", resp.StatusCode, string(body))
	}
	return nil
}

// pluginStatusCmd shows plugins published by the current user.
var pluginStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show your published plugins",
	Long: `Display all plugins you have published to the CloudSlash Registry.
Requires authentication (cs login).

Examples:
  cs plugin status`,
	RunE: runPluginStatus,
}

// pluginVerifyCmd verifies a plugin before publishing.
var pluginVerifyCmd = &cobra.Command{
	Use:   "verify",
	Short: "Verify a plugin manifest and binary before publishing",
	Long: `Run validation checks on the plugin in the current directory:
- Manifest schema validation
- Binary existence and checksum
- Required fields (name, version, type, repository)

Examples:
  cs plugin verify`,
	RunE: runPluginVerify,
}

func initPluginSection_2() {
	PluginCmd.AddCommand(pluginStatusCmd)
	PluginCmd.AddCommand(pluginVerifyCmd)
	PluginCmd.AddCommand(pluginValidateCmd)
}

func runPluginStatus(cmd *cobra.Command, args []string) error {
	token, err := auth.LoadToken()
	if err != nil {
		return fmt.Errorf("authentication required\n  Run: cs login\n  Docs: docs.cloudslash.dev/plugins/publishing")
	}
	if token.ExpiresAt.Before(time.Now()) {
		return fmt.Errorf("session expired — run: cs login")
	}

	apiURL := "https://api.cloudslash.dev/v1/registry/my-plugins"
	req, _ := http.NewRequest("GET", apiURL, nil)
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to reach registry: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == 401 {
		return fmt.Errorf("authentication failed\n  Token may be expired. Run: cs login")
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("registry returned %d", resp.StatusCode)
	}

	var result struct {
		Plugins []struct {
			PluginName  string  `json:"plugin_name"`
			DisplayName string  `json:"display_name"`
			Version     string  `json:"version"`
			Type        string  `json:"type"`
			Downloads   int     `json:"downloads"`
			Rating      float64 `json:"rating"`
			Status      string  `json:"status"`
			CreatedAt   string  `json:"created_at"`
		} `json:"plugins"`
		Total int `json:"total"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return fmt.Errorf("failed to parse response: %w", err)
	}

	if len(result.Plugins) == 0 {
		fmt.Println("You haven't published any plugins yet.")
		fmt.Println("\nPublish your first plugin:")
		fmt.Println("  cs plugin publish")
		fmt.Println("  Web: https://registry.cloudslash.dev/publish")
		return nil
	}

	headerStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("8"))
	accentStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("6"))

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, headerStyle.Render("PLUGIN\tVERSION\tTYPE\tDOWNLOADS\tRATING\tSTATUS"))
	for _, p := range result.Plugins {
		name := p.DisplayName
		if name == "" {
			name = p.PluginName
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%.1f\t%s\n",
			accentStyle.Render(name), p.Version, p.Type, p.Downloads, p.Rating, p.Status)
	}
	w.Flush()

	fmt.Printf("\n%d plugins published. Manage: https://registry.cloudslash.dev/account\n", result.Total)
	return nil
}

func runPluginVerify(cmd *cobra.Command, args []string) error {
	fmt.Println("Verifying plugin...")

	manifestPath := "manifest.yaml"
	if _, err := os.Stat(manifestPath); os.IsNotExist(err) {
		manifestPath = "manifest.json"
		if _, err := os.Stat(manifestPath); os.IsNotExist(err) {
			return fmt.Errorf("FAIL: No manifest found. Expected manifest.yaml or manifest.json")
		}
	}

	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return fmt.Errorf("FAIL: Cannot read manifest: %w", err)
	}

	var manifest map[string]interface{}
	if err := yaml.Unmarshal(data, &manifest); err != nil {
		return fmt.Errorf("FAIL: Invalid manifest format: %w", err)
	}

	checks := []struct {
		field   string
		message string
	}{
		{"name", "Plugin name is required"},
		{"version", "Version is required (semver format)"},
		{"type", "Plugin type is required (provider, heuristic, policy, cost, carbon, etc.)"},
		{"description", "Description is required"},
		{"repository", "Repository URL is required"},
	}

	passStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	failStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("9"))

	allPassed := true
	for _, check := range checks {
		if val, ok := manifest[check.field]; ok && val != "" {
			fmt.Printf("  %s %s: %v\n", passStyle.Render("✓"), check.field, val)
		} else {
			fmt.Printf("  %s %s: %s\n", failStyle.Render("✗"), check.field, check.message)
			allPassed = false
		}
	}

	binaryPaths := []string{"plugin", "plugin.exe", "cloudslash-plugin"}
	hasBinary := false
	for _, bp := range binaryPaths {
		if _, err := os.Stat(bp); err == nil {
			hasBinary = true
			info, _ := os.Stat(bp)
			fmt.Printf("  %s binary: %s (%d bytes)\n", passStyle.Render("✓"), bp, info.Size())
			break
		}
	}
	if !hasBinary {
		fmt.Printf("  %s binary: No plugin binary found (will be built on publish)\n", failStyle.Render("!"))
	}

	if allPassed {
		fmt.Printf("\n%s Plugin verification passed. Ready to publish.\n", passStyle.Render("✓"))
		fmt.Printf("  Publish: cs plugin publish\n")
	} else {
		fmt.Printf("\n%s Plugin verification failed. Fix the issues above.\n", failStyle.Render("✗"))
		fmt.Printf("  Docs: docs.cloudslash.dev/plugins/manifest\n")
	}

	return nil
}
