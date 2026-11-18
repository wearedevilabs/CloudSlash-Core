// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/certificate"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/plugin"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/audit"
	"github.com/DrSkyle/cloudslash/v2/pkg/snap"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var doctorFix bool

var DoctorCmd = &cobra.Command{
	Use:   "doctor",
	Short: "Run dynamic system health diagnostics and auto-fix issues",
	Long:  `Checks your CloudSlash environment — validates credentials, cross-references plugins with providers, and verifies local stores. Use --fix to auto-repair detected issues.`,
	RunE:  runDoctor,
}

func init() {
	DoctorCmd.Flags().BoolVar(&doctorFix, "fix", false, "Attempt to automatically fix detected issues")
}

type checkResult struct {
	name    string
	status  string // "ok", "warn", "error", "fixed"
	detail  string
	fixable bool
	fixHint string
}

func runDoctor(cmd *cobra.Command, args []string) error {
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#A8E6CF")).Bold(true)
	warnStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#F5A623")).Bold(true)
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#FF6B9D")).Bold(true)
	fixStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#6D28D9")).Bold(true)
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#9D8FB0"))
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00FF99")).MarginBottom(1)
	section := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#6D28D9")).MarginTop(1)

	badge := func(r checkResult) string {
		switch r.status {
		case "ok":
			return okStyle.Render("[OK]")
		case "warn":
			return warnStyle.Render("[WARN]")
		case "fixed":
			return fixStyle.Render("[FIXED]")
		default:
			return errStyle.Render("[ERROR]")
		}
	}

	fmt.Println(title.Render("CLOUDSLASH DOCTOR"))
	if doctorFix {
		fmt.Println(fixStyle.Render("  Auto-fix mode enabled"))
	}
	fmt.Println()

	home, _ := os.UserHomeDir()
	csDir := filepath.Join(home, ".cloudslash")
	var checks []checkResult
	fixed := 0

	// ─── SECTION 1: CORE INFRASTRUCTURE ───────────────────────────
	fmt.Println(section.Render("  Core Infrastructure"))

	// Verify data directories exist.
	requiredDirs := []string{"plugins", "policies", "snapshots", "graph", "history"}
	missingDirs := []string{}
	for _, sub := range requiredDirs {
		if _, err := os.Stat(filepath.Join(csDir, sub)); os.IsNotExist(err) {
			missingDirs = append(missingDirs, sub)
		}
	}
	if len(missingDirs) > 0 {
		if doctorFix {
			for _, sub := range missingDirs {
				os.MkdirAll(filepath.Join(csDir, sub), 0755)
			}
			checks = append(checks, checkResult{"Data directory", "fixed", fmt.Sprintf("created %d missing dirs", len(missingDirs)), false, ""})
			fixed++
		} else {
			checks = append(checks, checkResult{"Data directory", "error", fmt.Sprintf("missing: %s", strings.Join(missingDirs, ", ")), true, "create missing directories"})
		}
	} else {
		checks = append(checks, checkResult{"Data directory", "ok", csDir, false, ""})
	}

	// Check for base configuration.
	configPath := filepath.Join(csDir, "config.yaml")
	if _, err := os.Stat(configPath); err == nil {
		checks = append(checks, checkResult{"Config file", "ok", configPath, false, ""})
	} else {
		if doctorFix {
			minConfig := "# CloudSlash Configuration\nsnapshot_retention_days: 90\n"
			os.MkdirAll(csDir, 0755)
			os.WriteFile(configPath, []byte(minConfig), 0644)
			checks = append(checks, checkResult{"Config file", "fixed", "created default config", false, ""})
			fixed++
		} else {
			checks = append(checks, checkResult{"Config file", "warn", "missing", true, "create default config.yaml"})
		}
	}

	// Verify local graph store.
	dbPath := filepath.Join(csDir, "graph")
	if info, err := os.Stat(dbPath); err == nil && info.IsDir() {
		var totalSize int64
		filepath.Walk(dbPath, func(_ string, info os.FileInfo, _ error) error {
			if info != nil && !info.IsDir() {
				totalSize += info.Size()
			}
			return nil
		})
		sizeMB := float64(totalSize) / (1024 * 1024)
		checks = append(checks, checkResult{"BadgerDB", "ok", fmt.Sprintf("%.1f MB", sizeMB), false, ""})
	} else {
		if doctorFix {
			os.MkdirAll(dbPath, 0755)
			checks = append(checks, checkResult{"BadgerDB", "fixed", "created empty graph store", false, ""})
			fixed++
		} else {
			checks = append(checks, checkResult{"BadgerDB", "warn", "not initialized", true, "run 'cloudslash init'"})
		}
	}

	// ─── SECTION 2: LOCAL STORES ──────────────────────────────────
	fmt.Println()
	for _, c := range checks {
		renderCheck(c, badge, dim, fixStyle, doctorFix)
	}
	checks = nil

	fmt.Println()
	fmt.Println(section.Render("  Local Stores"))

	// The daemon is gone; health now means the local stores a standalone CLI
	// depends on: snapshots, audit ledger, and installed plugins.
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	csDir = filepath.Join(home, ".cloudslash")

	snapStart := time.Now()
	if _, meta, err := snap.Load(csDir); err != nil || meta == nil {
		checks = append(checks, checkResult{"Snapshot store", "warn", "no scan snapshot yet (run 'cloudslash scan')", true, "run 'cloudslash scan'"})
	} else {
		checks = append(checks, checkResult{"Snapshot store", "ok", fmt.Sprintf("%d nodes, %d waste (%dms)", meta.NodeCount, meta.WasteCount, time.Since(snapStart).Milliseconds()), false, ""})
	}

	if auditStore, err := audit.OpenDefault(); err == nil {
		events, _ := auditStore.List(0)
		auditStore.Close()
		checks = append(checks, checkResult{"Audit ledger", "ok", fmt.Sprintf("%d events", len(events)), false, ""})
	} else {
		checks = append(checks, checkResult{"Audit ledger", "error", "cannot open ~/.cloudslash/audit", false, ""})
	}

	for _, c := range checks {
		renderCheck(c, badge, dim, fixStyle, doctorFix)
	}
	checks = nil

	// ─── SECTION 3: CLOUD PROVIDERS (Dynamic) ─────────────────────
	fmt.Println()
	fmt.Println(section.Render("  Cloud Providers"))

	// Cross-reference installed plugins with credentials.
	discoveredPlugins := plugin.DiscoverAll()
	pluginSet := make(map[string]bool)
	for _, p := range discoveredPlugins {
		pluginSet[strings.ToLower(p.Name)] = true
	}

	// Each plugin can declare how it detects credentials via a well-known manifest.
	// If no manifest exists, fall back to common credential heuristics.
	type providerCheck struct {
		name       string
		credPaths  []string
		envVars    []string
		cliCheck   string
		pluginName string
	}

	// Build a dynamic provider checklist from discovered plugins. We still ship a
	// small set of known detection patterns so doctor can give useful hints, but
	// the loop is driven by whatever plugins are installed rather than a fixed list.
	knownDetectors := map[string]providerCheck{
		"aws": {
			name:       "AWS",
			credPaths:  []string{filepath.Join(home, ".aws", "credentials"), filepath.Join(home, ".aws", "config")},
			envVars:    []string{"AWS_ACCESS_KEY_ID", "AWS_PROFILE", "AWS_SHARED_CREDENTIALS_FILE"},
			cliCheck:   "aws sts get-caller-identity",
			pluginName: "aws",
		},
		"gcp": {
			name:       "GCP",
			credPaths:  []string{filepath.Join(home, ".config", "gcloud", "application_default_credentials.json")},
			envVars:    []string{"GOOGLE_APPLICATION_CREDENTIALS", "CLOUDSDK_CONFIG"},
			cliCheck:   "gcloud auth list --filter=status:ACTIVE --format=value(account)",
			pluginName: "gcp",
		},
		"azure": {
			name:       "Azure",
			credPaths:  []string{filepath.Join(home, ".azure", "azureProfile.json")},
			envVars:    []string{"AZURE_SUBSCRIPTION_ID", "AZURE_CLIENT_ID"},
			cliCheck:   "az account show --query name -o tsv",
			pluginName: "azure",
		},
		"k8s": {
			name:       "Kubernetes",
			credPaths:  []string{filepath.Join(home, ".kube", "config")},
			envVars:    []string{"KUBECONFIG"},
			cliCheck:   "kubectl cluster-info",
			pluginName: "k8s",
		},
	}

	providers := make([]providerCheck, 0, len(discoveredPlugins))
	for _, p := range discoveredPlugins {
		id := strings.TrimPrefix(strings.ToLower(p.Name), "cloudslash-plugin-")
		if det, ok := knownDetectors[id]; ok {
			providers = append(providers, det)
		} else {
			providers = append(providers, providerCheck{
				name:       p.Name,
				credPaths:  nil,
				envVars:    []string{strings.ToUpper(id) + "_CREDENTIALS"},
				cliCheck:   "",
				pluginName: id,
			})
		}
	}

	for _, prov := range providers {
		hasCreds := false
		credSource := ""

		// Look for credential files.
		for _, path := range prov.credPaths {
			if _, err := os.Stat(path); err == nil {
				hasCreds = true
				credSource = filepath.Base(path)
				break
			}
		}

		// Look for credential env vars.
		if !hasCreds {
			for _, env := range prov.envVars {
				if val := os.Getenv(env); val != "" {
					hasCreds = true
					credSource = fmt.Sprintf("$%s", env)
					break
				}
			}
		}

		hasPlugin := pluginSet["cloudslash-plugin-"+prov.pluginName] || pluginSet[prov.pluginName]

		if hasCreds && hasPlugin {
			// Try to actually use the credentials.
			detail := fmt.Sprintf("creds: %s, plugin: loaded", credSource)
			status := "ok"

			// Run CLI validation if the tool is installed.
			if prov.cliCheck != "" {
				parts := strings.Fields(prov.cliCheck)
				if _, lookErr := exec.LookPath(parts[0]); lookErr == nil {
					cmd := exec.Command(parts[0], parts[1:]...)
					cmd.Env = os.Environ()
					output, err := cmd.CombinedOutput()
					if err != nil {
						status = "warn"
						detail = fmt.Sprintf("creds: %s, plugin: loaded — CLI validation failed: %s",
							credSource, strings.TrimSpace(string(output)))
					} else {
						identity := strings.TrimSpace(string(output))
						if len(identity) > 40 {
							identity = identity[:37] + "..."
						}
						detail = fmt.Sprintf("verified (%s), plugin: loaded", identity)
					}
				}
			}

			checks = append(checks, checkResult{prov.name, status, detail, false, ""})

		} else if hasCreds && !hasPlugin {
			// Warn if credentials exist but plugin is missing.
			checks = append(checks, checkResult{
				prov.name, "warn",
				fmt.Sprintf("creds: %s — but plugin not installed", credSource),
				true,
				fmt.Sprintf("run 'cloudslash plugin install %s'", prov.pluginName),
			})

		} else if !hasCreds && hasPlugin {
			// Warn if plugin exists but credentials are missing.
			checks = append(checks, checkResult{
				prov.name, "warn",
				"plugin loaded — but no credentials found",
				true,
				fmt.Sprintf("configure %s credentials", prov.name),
			})
		}
	}

	for _, c := range checks {
		renderCheck(c, badge, dim, fixStyle, doctorFix)
	}
	if len(checks) == 0 {
		fmt.Printf("  %-20s %s  %s\n", "", dim.Render("—"), dim.Render("no cloud providers detected"))
	}
	checks = nil

	// ─── SECTION 4: PLUGINS ───────────────────────────────────────
	fmt.Println()
	fmt.Println(section.Render("  Plugins"))

	if len(discoveredPlugins) > 0 {
		for _, p := range discoveredPlugins {
			checks = append(checks, checkResult{p.Name, "ok", p.BinaryPath, false, ""})
		}
	} else {
		checks = append(checks, checkResult{"Plugins", "warn", "none discovered", true, "run 'cloudslash plugin search' to find plugins"})
	}

	for _, c := range checks {
		renderCheck(c, badge, dim, fixStyle, doctorFix)
	}
	checks = nil

	// ─── SECTION 5: HISTORY & DATA ───────────────────────────────
	fmt.Println()
	fmt.Println(section.Render("  History & Data"))

	// Check the SAU history ledger.
	histPath := filepath.Join(csDir, "history")
	if _, err := os.Stat(histPath); err == nil {
		entries, _ := os.ReadDir(histPath)
		checks = append(checks, checkResult{"s.a.u state", "ok", fmt.Sprintf("%d saga entries", len(entries)), false, ""})
	} else {
		if doctorFix {
			os.MkdirAll(histPath, 0755)
			checks = append(checks, checkResult{"s.a.u state", "fixed", "created history directory", false, ""})
			fixed++
		} else {
			checks = append(checks, checkResult{"s.a.u state", "warn", "not initialized", true, "create history directory"})
		}
	}

	// Check snapshot history.
	snapDir := filepath.Join(csDir, "snapshots")
	snapshots := snap.ListSnapshots(snapDir)
	if len(snapshots) > 0 {
		// Apply retention policy.
		retentionDays := viper.GetInt("snapshot_retention_days")
		if retentionDays == 0 {
			retentionDays = 90
		}
		checks = append(checks, checkResult{"Snapshots", "ok",
			fmt.Sprintf("%d snapshots (retention: %d days)", len(snapshots), retentionDays), false, ""})
	} else {
		checks = append(checks, checkResult{"Snapshots", "warn", "no history yet — run a scan", false, ""})
	}

	// Check trend data size.
	trendPath := filepath.Join(csDir, "trend.jsonl")
	if info, err := os.Stat(trendPath); err == nil {
		lines := 0
		if f, ferr := os.Open(trendPath); ferr == nil {
			buf := make([]byte, 32*1024)
			for {
				n, _ := f.Read(buf)
				if n == 0 {
					break
				}
				for _, b := range buf[:n] {
					if b == '\n' {
						lines++
					}
				}
			}
			f.Close()
		}
		sizeMB := float64(info.Size()) / (1024 * 1024)
		checks = append(checks, checkResult{"Trend data", "ok",
			fmt.Sprintf("%d entries (%.1f MB)", lines, sizeMB), false, ""})
	} else {
		checks = append(checks, checkResult{"Trend data", "warn", "no cost trend history", false, ""})
	}

	// Alert on stale scans.
	_, meta, _ := snap.Load(csDir)
	if meta != nil {
		age := time.Since(meta.SavedAt)
		ageStr := formatDuration(age)
		status := "ok"
		detail := fmt.Sprintf("%s ago — %d nodes, %d waste, $%.0f/mo savings",
			ageStr, meta.NodeCount, meta.WasteCount, meta.TotalSavings)
		if age > 7*24*time.Hour {
			status = "warn"
			detail += " — STALE, consider re-scanning"
		} else if age > 24*time.Hour {
			status = "warn"
			detail += " — getting old"
		}
		checks = append(checks, checkResult{"Last scan", status, detail, false, ""})
	} else {
		checks = append(checks, checkResult{"Last scan", "warn", "never scanned", true, "run 'cloudslash scan'"})
	}

	for _, c := range checks {
		renderCheck(c, badge, dim, fixStyle, doctorFix)
	}

	// ─── SECTION 6: HEALTH ────────────────────────────────────────
	fmt.Println()
	fmt.Println(section.Render("  Health"))

	// Liability certificate keypair.
	privKey := filepath.Join(csDir, "keys", "signing.key")
	pubKey := filepath.Join(csDir, "keys", "signing.pub")
	if _, err := os.Stat(privKey); err == nil {
		if _, err := os.Stat(pubKey); err == nil {
			checks = append(checks, checkResult{"Signing keypair", "ok", privKey, false, ""})
		} else {
			checks = append(checks, checkResult{"Signing keypair", "warn", "private key exists but public key missing", true, "run 'cloudslash init' to regenerate"})
		}
	} else {
		if doctorFix {
			fmt.Println(fixStyle.Render("    → Generating Ed25519 keypair..."))
			privFix := filepath.Join(csDir, "keys", "signing.key")
			pubFix := filepath.Join(csDir, "keys", "signing.pub")
			if kp, kpErr := certificate.LoadOrGenerate(privFix, pubFix); kpErr == nil {
				checks = append(checks, checkResult{"Signing keypair", "fixed", fmt.Sprintf("generated (fingerprint: %s)", kp.Fingerprint), false, ""})
				fixed++
			} else {
				checks = append(checks, checkResult{"Signing keypair", "error", kpErr.Error(), false, ""})
			}
		} else {
			checks = append(checks, checkResult{"Signing keypair", "warn", "not found", true, "run 'cloudslash init'"})
		}
	}

	// EDP contract files.
	contractsDir := filepath.Join(csDir, "contracts")
	if entries, err := os.ReadDir(contractsDir); err == nil && len(entries) > 0 {
		jsonCount := 0
		for _, e := range entries {
			if !e.IsDir() && filepath.Ext(e.Name()) == ".json" {
				jsonCount++
			}
		}
		if jsonCount > 0 {
			checks = append(checks, checkResult{"EDP contracts", "ok", fmt.Sprintf("%d contract(s) in %s", jsonCount, contractsDir), false, ""})
		} else {
			checks = append(checks, checkResult{"EDP contracts", "warn", "directory exists but no .json contracts found", false, ""})
		}
	} else {
		checks = append(checks, checkResult{"EDP contracts", "warn", "no contracts dir (~/.cloudslash/contracts/)", false, "optional — add EDP/CUD JSON files to enable breach detection"})
	}

	// Org-map for chargeback attribution.
	orgMapPath := filepath.Join(csDir, "org-map.yaml")
	if _, err := os.Stat(orgMapPath); err == nil {
		checks = append(checks, checkResult{"Org map", "ok", orgMapPath, false, ""})
	} else {
		checks = append(checks, checkResult{"Org map", "warn", "not configured", false, "optional — add org-map.yaml for team attribution & chargeback reports"})
	}

	for _, c := range checks {
		renderCheck(c, badge, dim, fixStyle, doctorFix)
	}
	checks = nil

	// ─── VERDICT ──────────────────────────────────────────────────

	fmt.Println()
	if fixed > 0 {
		fmt.Println(fixStyle.Render(fmt.Sprintf("  Auto-fixed %d issues", fixed)))
	}

	// Render the final summary.
	fmt.Println(okStyle.Render("  Diagnostics complete."))

	return nil
}

func renderCheck(c checkResult, badge func(checkResult) string, dim, fixStyle lipgloss.Style, fixing bool) {
	label := fmt.Sprintf("  %-20s", c.name)
	detail := dim.Render(c.detail)
	if c.fixable && !fixing {
		detail += fixStyle.Render("  → " + c.fixHint)
	}
	fmt.Printf("%s %s  %s\n", label, badge(c), detail)
}

func formatDuration(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}
