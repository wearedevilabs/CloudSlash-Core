// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/plugin"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

var (
	pluginValidateJSON    bool
	pluginValidateSkipRun bool
	pluginValidateEnv     []string
	pluginValidateTimeout time.Duration
)

var pluginValidateCmd = &cobra.Command{
	Use:   "validate [dir]",
	Short: "Validate a plugin manifest, entrypoint, and script runtime contract",
	Long: `Checks a plugin directory (default: current directory) against the CloudSlash
plugin contract:
  - Loads and validates plugin.json, manifest.yaml, or manifest.yml
  - Checks required fields (lowercase name, version, description, permissions shape)
  - Detects script plugins (scan.py, scan.sh, scan.js, scan) or Go plugins (go.mod / binary)
  - For script plugins, executes the entrypoint once (unless --skip-run) and validates
    stdout is a single JSON object matching the runtime/script schema

Examples:
  cs plugin validate
  cs plugin validate ./cloudslash-plugin-acme
  cs plugin validate --skip-run
  cs plugin validate --env API_TOKEN=test --json`,
	Args: cobra.MaximumNArgs(1),
	RunE: runPluginValidate,
}

func init() {
	pluginValidateCmd.Flags().BoolVar(&pluginValidateJSON, "json", false, "Emit machine-readable JSON validation report")
	pluginValidateCmd.Flags().BoolVar(&pluginValidateSkipRun, "skip-run", false, "Skip executing script plugin entrypoints")
	pluginValidateCmd.Flags().StringArrayVar(&pluginValidateEnv, "env", nil, "Extra environment variable KEY=VAL passed when running script plugins (repeatable)")
	pluginValidateCmd.Flags().DurationVar(&pluginValidateTimeout, "timeout", 30*time.Second, "Execution timeout for script plugin validation runs")
}

// PluginValidationIssue represents a single error or warning found during validation.
type PluginValidationIssue struct {
	Level   string `json:"level"` // "error" or "warning"
	Check   string `json:"check"`
	Message string `json:"message"`
}

// PluginValidationReport is the structured result of `cs plugin validate`.
type PluginValidationReport struct {
	Dir           string                  `json:"dir"`
	Kind          string                  `json:"kind"` // "script", "go", or "unknown"
	ManifestFile  string                  `json:"manifest_file,omitempty"`
	Name          string                  `json:"name,omitempty"`
	Version       string                  `json:"version,omitempty"`
	Provider      string                  `json:"provider,omitempty"`
	Entrypoint    string                  `json:"entrypoint,omitempty"`
	Runner        string                  `json:"runner,omitempty"`
	Executable    bool                    `json:"executable,omitempty"`
	RanScript     bool                    `json:"ran_script,omitempty"`
	ResourceCount int                     `json:"resource_count,omitempty"`
	Valid         bool                    `json:"valid"`
	Errors        []PluginValidationIssue `json:"errors,omitempty"`
	Warnings      []PluginValidationIssue `json:"warnings,omitempty"`
}

func (r *PluginValidationReport) addError(check, msg string) {
	r.Errors = append(r.Errors, PluginValidationIssue{Level: "error", Check: check, Message: msg})
}

func (r *PluginValidationReport) addWarning(check, msg string) {
	r.Warnings = append(r.Warnings, PluginValidationIssue{Level: "warning", Check: check, Message: msg})
}

type pluginValidateOptions struct {
	SkipRun bool
	Env     []string
	Timeout time.Duration
}

var (
	validPluginNameRe = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?$`)
	validSemverRe     = regexp.MustCompile(`^v?\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.-]+)?$`)
)

func runPluginValidate(cmd *cobra.Command, args []string) error {
	dir := "."
	if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
		dir = args[0]
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}

	report := validatePluginDir(cmd.Context(), absDir, pluginValidateOptions{
		SkipRun: pluginValidateSkipRun,
		Env:     pluginValidateEnv,
		Timeout: pluginValidateTimeout,
	})

	if pluginValidateJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			return err
		}
	} else {
		printPluginValidationReport(report)
	}

	if !report.Valid {
		return fmt.Errorf("plugin validation failed with %d error(s)", len(report.Errors))
	}
	return nil
}

func printPluginValidationReport(r *PluginValidationReport) {
	pass := lipgloss.NewStyle().Foreground(lipgloss.Color("10")).Bold(true)
	warn := lipgloss.NewStyle().Foreground(lipgloss.Color("11")).Bold(true)
	fail := lipgloss.NewStyle().Foreground(lipgloss.Color("9")).Bold(true)
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("8"))

	fmt.Printf("Validating plugin: %s\n", r.Dir)
	if r.ManifestFile != "" {
		fmt.Printf("  %s manifest: %s\n", pass.Render("✓"), r.ManifestFile)
	}
	if r.Name != "" {
		fmt.Printf("  %s name: %s\n", pass.Render("✓"), r.Name)
	}
	if r.Version != "" {
		fmt.Printf("  %s version: %s\n", pass.Render("✓"), r.Version)
	}
	if r.Provider != "" {
		fmt.Printf("  %s provider: %s\n", pass.Render("✓"), r.Provider)
	}
	if r.Kind != "" && r.Kind != "unknown" {
		detail := r.Entrypoint
		if r.Kind == "script" {
			execNote := "non-executable"
			if r.Executable {
				execNote = "executable"
			}
			if r.Runner != "" {
				detail = fmt.Sprintf("%s (invoked via %s, %s)", r.Entrypoint, r.Runner, execNote)
			} else {
				detail = fmt.Sprintf("%s (direct exec, %s)", r.Entrypoint, execNote)
			}
		} else if r.Entrypoint == "" {
			detail = "go.mod present (binary not yet compiled)"
		}
		fmt.Printf("  %s type: %s — %s\n", pass.Render("✓"), r.Kind, detail)
	}
	if r.RanScript {
		fmt.Printf("  %s script run: returned %d resource(s)\n", pass.Render("✓"), r.ResourceCount)
	}

	for _, w := range r.Warnings {
		fmt.Printf("  %s [%s] %s\n", warn.Render("!"), w.Check, w.Message)
	}
	for _, e := range r.Errors {
		fmt.Printf("  %s [%s] %s\n", fail.Render("✗"), e.Check, e.Message)
	}

	fmt.Println()
	if r.Valid {
		fmt.Printf("%s Plugin validation passed", pass.Render("✓"))
		if len(r.Warnings) > 0 {
			fmt.Printf(" %s", dim.Render(fmt.Sprintf("(%d warning(s))", len(r.Warnings))))
		}
		fmt.Println()
	} else {
		fmt.Printf("%s Plugin validation failed (%d error(s), %d warning(s))\n",
			fail.Render("✗"), len(r.Errors), len(r.Warnings))
	}
}

func validatePluginDir(ctx context.Context, dir string, opts pluginValidateOptions) *PluginValidationReport {
	report := &PluginValidationReport{
		Dir:  dir,
		Kind: "unknown",
	}

	info, err := os.Stat(dir)
	if err != nil {
		report.addError("dir", fmt.Sprintf("cannot access plugin directory: %v", err))
		return report
	}
	if !info.IsDir() {
		report.addError("dir", fmt.Sprintf("path %q is not a directory", dir))
		return report
	}

	// 1. Locate manifest using the same precedence as plugin.LoadManifest.
	var manifestFile string
	for _, candidate := range []string{"plugin.json", "manifest.yaml", "manifest.yml"} {
		if _, err := os.Stat(filepath.Join(dir, candidate)); err == nil {
			manifestFile = candidate
			break
		}
	}
	if manifestFile == "" {
		report.addError("manifest", "no manifest found (expected plugin.json, manifest.yaml, or manifest.yml)")
		return report
	}
	report.ManifestFile = manifestFile

	manifestPath := filepath.Join(dir, manifestFile)
	rawData, err := os.ReadFile(manifestPath)
	if err != nil {
		report.addError("manifest", fmt.Sprintf("failed to read %s: %v", manifestFile, err))
		return report
	}

	var rawMap map[string]any
	if manifestFile == "plugin.json" {
		if err := json.Unmarshal(rawData, &rawMap); err != nil {
			report.addError("manifest", fmt.Sprintf("invalid JSON in %s: %v", manifestFile, err))
			return report
		}
	} else {
		if err := yaml.Unmarshal(rawData, &rawMap); err != nil {
			report.addError("manifest", fmt.Sprintf("invalid YAML in %s: %v", manifestFile, err))
			return report
		}
	}

	// 2. Parse with the real core manifest loader.
	pm, loadErr := plugin.LoadManifest(dir)
	if loadErr != nil {
		report.addError("manifest", fmt.Sprintf("failed to parse %s: %v", manifestFile, loadErr))
	}

	// 3. Validate manifest metadata fields.
	if pm != nil {
		report.Name = pm.Name
		report.Version = pm.Version
		report.Provider = pm.Provider.Name

		if pm.Name == "" {
			report.addError("name", "manifest field 'name' is required")
		} else if !validPluginNameRe.MatchString(pm.Name) {
			report.addError("name", fmt.Sprintf("plugin name %q must be lowercase alphanumeric with hyphens only", pm.Name))
		}

		if pm.Version == "" {
			report.addError("version", "manifest field 'version' is required (semver, e.g. 0.1.0)")
		} else if !validSemverRe.MatchString(pm.Version) {
			report.addError("version", fmt.Sprintf("version %q is not valid semver (expected e.g. 0.1.0)", pm.Version))
		} else if strings.HasPrefix(pm.Version, "v") {
			report.addWarning("version", fmt.Sprintf("version %q has a leading 'v'; prefer bare semver (e.g. %s)", pm.Version, strings.TrimPrefix(pm.Version, "v")))
		}

		if strings.TrimSpace(pm.Description) == "" {
			report.addError("description", "manifest field 'description' is required")
		}
	} else if rawMap != nil {
		// Still inspect raw name/version/description when LoadManifest fails (e.g. missing name).
		name, _ := rawMap["name"].(string)
		if strings.TrimSpace(name) == "" {
			report.addError("name", "manifest field 'name' is required")
		} else if !validPluginNameRe.MatchString(name) {
			report.addError("name", fmt.Sprintf("plugin name %q must be lowercase alphanumeric with hyphens only", name))
		}
		version, _ := rawMap["version"].(string)
		if strings.TrimSpace(version) == "" {
			report.addError("version", "manifest field 'version' is required (semver, e.g. 0.1.0)")
		}
		desc, _ := rawMap["description"].(string)
		if strings.TrimSpace(desc) == "" {
			report.addError("description", "manifest field 'description' is required")
		}
	}

	if rawMap != nil {
		if perms, ok := rawMap["permissions"]; ok && perms != nil {
			validatePermissionsBlock(perms, report)
		}
	}

	// 4. Detect plugin kind: script runtime takes precedence over go.mod if scan.* exists.
	scriptFile, runner, scriptInfo := findScriptEntrypoint(dir)
	if scriptFile != "" {
		report.Kind = "script"
		report.Entrypoint = scriptFile
		report.Runner = runner
		report.Executable = (scriptInfo.Mode() & 0o111) != 0

		if report.Provider == "" {
			report.addWarning("provider", "manifest 'provider' is empty (script runtime defaults to \"script\")")
		}
		if runner == "" && !report.Executable {
			report.addError("entrypoint", fmt.Sprintf("%s is not executable; run chmod +x %s", scriptFile, scriptFile))
		} else if runner != "" {
			if _, lookErr := exec.LookPath(runner); lookErr != nil {
				report.addError("runner", fmt.Sprintf("required interpreter %q not found on PATH for %s", runner, scriptFile))
			}
		}

		if !opts.SkipRun && len(report.Errors) == 0 {
			runAndValidateScript(ctx, dir, scriptFile, runner, opts, report)
		}
	} else {
		_, goModErr := os.Stat(filepath.Join(dir, "go.mod"))
		hasGoMod := goModErr == nil
		binPath := findGoPluginBinary(dir, pm, rawMap)

		if hasGoMod || binPath != "" {
			report.Kind = "go"
			report.Entrypoint = binPath
			if binPath == "" {
				report.addWarning("binary", "go.mod found but no compiled plugin binary exists yet (run `go build` or `cs plugin dev`)")
			} else if binInfo, err := os.Stat(filepath.Join(dir, binPath)); err == nil && (binInfo.Mode()&0o111) == 0 {
				report.Executable = false
				report.addWarning("binary", fmt.Sprintf("binary %s is not marked executable", binPath))
			} else {
				report.Executable = true
			}
		} else {
			report.addError("entrypoint", "no plugin entrypoint found (expected scan.py/scan.sh/scan.js/scan for script plugins, or go.mod/binary for Go plugins)")
		}
	}

	report.Valid = len(report.Errors) == 0
	return report
}

func validatePermissionsBlock(perms any, report *PluginValidationReport) {
	switch p := perms.(type) {
	case map[string]any:
		if len(p) == 0 {
			report.addWarning("permissions", "permissions map is empty")
			return
		}
		for svc, actions := range p {
			if strings.TrimSpace(svc) == "" {
				report.addError("permissions", "permissions contains an empty service key")
				continue
			}
			actionMap, ok := actions.(map[string]any)
			if !ok {
				report.addError("permissions", fmt.Sprintf("permissions.%s must be a mapping of action -> list of strings", svc))
				continue
			}
			for act, list := range actionMap {
				if strings.TrimSpace(act) == "" {
					report.addError("permissions", fmt.Sprintf("permissions.%s contains an empty action key", svc))
					continue
				}
				items, ok := list.([]any)
				if !ok {
					report.addError("permissions", fmt.Sprintf("permissions.%s.%s must be a list of strings", svc, act))
					continue
				}
				for i, item := range items {
					s, ok := item.(string)
					if !ok || strings.TrimSpace(s) == "" {
						report.addError("permissions", fmt.Sprintf("permissions.%s.%s[%d] must be a non-empty string", svc, act, i))
					}
				}
			}
		}
	default:
		report.addError("permissions", "permissions must be a mapping of service -> action -> list of strings")
	}
}

func findScriptEntrypoint(dir string) (file string, runner string, info os.FileInfo) {
	candidates := []struct {
		file   string
		runner string
	}{
		{"scan.py", "python3"},
		{"scan.sh", "bash"},
		{"scan.js", "node"},
		{"scan", ""},
	}
	for _, c := range candidates {
		fi, err := os.Stat(filepath.Join(dir, c.file))
		if err == nil && !fi.IsDir() {
			return c.file, c.runner, fi
		}
	}
	return "", "", nil
}

func findGoPluginBinary(dir string, pm *plugin.PluginManifest, rawMap map[string]any) string {
	var candidates []string
	if rawMap != nil {
		if ep, ok := rawMap["entrypoint"].(string); ok && strings.TrimSpace(ep) != "" {
			candidates = append(candidates, strings.TrimPrefix(ep, "./"))
		}
	}
	if pm != nil && pm.Raw != nil && pm.Raw.Entrypoints != nil && pm.Raw.Entrypoints.Binary != nil {
		if cmd := strings.TrimSpace(pm.Raw.Entrypoints.Binary.Command); cmd != "" {
			candidates = append(candidates, strings.TrimPrefix(cmd, "./"))
		}
	}
	if pm != nil && pm.Name != "" {
		short := strings.TrimPrefix(pm.Name, "cloudslash-plugin-")
		candidates = append(candidates,
			"cloudslash-plugin-"+short,
			"cloudslash-plugin-"+short+".exe",
			pm.Name,
			pm.Name+".exe",
		)
	}
	candidates = append(candidates, "plugin", "plugin.exe", "cloudslash-plugin")

	for _, c := range candidates {
		p := filepath.Join(dir, c)
		fi, err := os.Stat(p)
		if err == nil && !fi.IsDir() {
			return c
		}
	}
	return ""
}

func runAndValidateScript(ctx context.Context, dir, scriptFile, runner string, opts pluginValidateOptions, report *PluginValidationReport) {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var cmd *exec.Cmd
	scriptPath := filepath.Join(dir, scriptFile)
	if runner != "" {
		cmd = exec.CommandContext(runCtx, runner, scriptPath)
	} else {
		cmd = exec.CommandContext(runCtx, scriptPath)
	}
	cmd.Dir = dir
	cmd.Env = os.Environ()
	for _, kv := range opts.Env {
		if !strings.Contains(kv, "=") {
			report.addError("env", fmt.Sprintf("invalid --env value %q (expected KEY=VAL)", kv))
			return
		}
		cmd.Env = append(cmd.Env, kv)
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	report.RanScript = true
	if runCtx.Err() == context.DeadlineExceeded {
		report.addError("run", fmt.Sprintf("script %s timed out after %s", scriptFile, timeout))
		return
	}
	if err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg != "" {
			report.addError("run", fmt.Sprintf("script %s exited with error: %v (stderr: %s)", scriptFile, err, errMsg))
		} else {
			report.addError("run", fmt.Sprintf("script %s exited with error: %v", scriptFile, err))
		}
		return
	}

	validateScriptJSONOutput(stdout.Bytes(), report)
}

func validateScriptJSONOutput(out []byte, report *PluginValidationReport) {
	trimmed := bytes.TrimSpace(out)
	if len(trimmed) == 0 {
		report.addError("output", "script stdout is empty; expected a single JSON object matching the runtime/script schema")
		return
	}

	dec := json.NewDecoder(bytes.NewReader(trimmed))
	var root map[string]json.RawMessage
	if err := dec.Decode(&root); err != nil {
		report.addError("output", fmt.Sprintf("script stdout is not a valid JSON object: %v", err))
		return
	}
	if root == nil {
		report.addError("output", "script stdout must be a JSON object, not null")
		return
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		report.addError("output", "script stdout must contain exactly one JSON object (unexpected trailing content)")
		return
	}

	provider := "script"
	if raw, ok := root["provider"]; ok {
		var p string
		if err := json.Unmarshal(raw, &p); err != nil {
			report.addError("output.provider", "provider must be a string")
		} else if strings.TrimSpace(p) == "" {
			report.addWarning("output.provider", "provider is empty (runtime defaults to \"script\")")
		} else {
			provider = strings.ToLower(strings.TrimSpace(p))
		}
	} else {
		report.addWarning("output.provider", "provider is omitted (runtime defaults to \"script\")")
	}

	account := "local"
	if raw, ok := root["account"]; ok {
		var a string
		if err := json.Unmarshal(raw, &a); err != nil {
			report.addError("output.account", "account must be a string")
		} else if strings.TrimSpace(a) == "" {
			report.addWarning("output.account", "account is empty (runtime defaults to \"local\")")
		} else {
			account = strings.TrimSpace(a)
		}
	} else {
		report.addWarning("output.account", "account is omitted (runtime defaults to \"local\")")
	}

	rawRes, ok := root["resources"]
	if !ok {
		report.addError("output.resources", "missing required field 'resources' (must be a JSON array)")
		return
	}
	var resources []json.RawMessage
	if err := json.Unmarshal(rawRes, &resources); err != nil {
		report.addError("output.resources", "field 'resources' must be a JSON array")
		return
	}
	if resources == nil {
		report.addError("output.resources", "field 'resources' must be a JSON array, not null")
		return
	}

	report.ResourceCount = len(resources)
	if len(resources) == 0 {
		report.addWarning("output.resources", "script returned 0 resources")
		return
	}

	seen := map[string]int{}
	for i, item := range resources {
		prefix := fmt.Sprintf("resources[%d]", i)
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(item, &obj); err != nil || obj == nil {
			report.addError(prefix, "each resource must be a JSON object")
			continue
		}

		var id, resType, service, region string

		if rawID, ok := obj["id"]; !ok {
			report.addError(prefix+".id", "missing required field 'id'")
		} else if err := json.Unmarshal(rawID, &id); err != nil || strings.TrimSpace(id) == "" {
			report.addError(prefix+".id", "'id' must be a non-empty string")
		}

		if rawType, ok := obj["type"]; !ok {
			report.addError(prefix+".type", "missing required field 'type'")
		} else if err := json.Unmarshal(rawType, &resType); err != nil || strings.TrimSpace(resType) == "" {
			report.addError(prefix+".type", "'type' must be a non-empty string")
		}

		if rawSvc, ok := obj["service"]; ok {
			if err := json.Unmarshal(rawSvc, &service); err != nil {
				report.addError(prefix+".service", "'service' must be a string")
			} else if strings.TrimSpace(service) == "" {
				report.addWarning(prefix+".service", "'service' is empty (runtime defaults to \"resource\")")
				service = "resource"
			}
		} else {
			report.addWarning(prefix+".service", "'service' is omitted (runtime defaults to \"resource\")")
			service = "resource"
		}

		if rawReg, ok := obj["region"]; ok {
			if err := json.Unmarshal(rawReg, &region); err != nil {
				report.addError(prefix+".region", "'region' must be a string")
			} else if strings.TrimSpace(region) == "" {
				report.addWarning(prefix+".region", "'region' is empty (runtime defaults to \"global\")")
				region = "global"
			}
		} else {
			report.addWarning(prefix+".region", "'region' is omitted (runtime defaults to \"global\")")
			region = "global"
		}

		if rawCost, ok := obj["cost_monthly"]; ok {
			var cost float64
			if err := json.Unmarshal(rawCost, &cost); err != nil {
				report.addError(prefix+".cost_monthly", "'cost_monthly' must be a number")
			} else if math.IsNaN(cost) || math.IsInf(cost, 0) || cost < 0 {
				report.addError(prefix+".cost_monthly", "'cost_monthly' must be a finite non-negative number")
			}
		}

		if rawTags, ok := obj["tags"]; ok && string(bytes.TrimSpace(rawTags)) != "null" {
			var tags map[string]string
			if err := json.Unmarshal(rawTags, &tags); err != nil {
				report.addError(prefix+".tags", "'tags' must be an object mapping strings to strings")
			}
		}

		if rawProps, ok := obj["properties"]; ok && string(bytes.TrimSpace(rawProps)) != "null" {
			var props map[string]any
			if err := json.Unmarshal(rawProps, &props); err != nil {
				report.addError(prefix+".properties", "'properties' must be a JSON object")
			}
		}

		if rawWaste, ok := obj["is_waste"]; ok && string(bytes.TrimSpace(rawWaste)) != "null" {
			var isWaste bool
			if err := json.Unmarshal(rawWaste, &isWaste); err != nil {
				report.addError(prefix+".is_waste", "'is_waste' must be a boolean")
			}
		}
		if rawReason, ok := obj["waste_reason"]; ok && string(bytes.TrimSpace(rawReason)) != "null" {
			var reason string
			if err := json.Unmarshal(rawReason, &reason); err != nil {
				report.addError(prefix+".waste_reason", "'waste_reason' must be a string")
			}
		}
		if rawRisk, ok := obj["risk_score"]; ok && string(bytes.TrimSpace(rawRisk)) != "null" {
			var risk int
			if err := json.Unmarshal(rawRisk, &risk); err != nil || risk < 0 || risk > 100 {
				report.addError(prefix+".risk_score", "'risk_score' must be an integer between 0 and 100")
			}
		}
		if rawAction, ok := obj["suggested_action"]; ok && string(bytes.TrimSpace(rawAction)) != "null" {
			var act string
			if err := json.Unmarshal(rawAction, &act); err != nil {
				report.addError(prefix+".suggested_action", "'suggested_action' must be a string")
			}
		}
		if rawSavings, ok := obj["projected_savings_usd"]; ok && string(bytes.TrimSpace(rawSavings)) != "null" {
			var savings float64
			if err := json.Unmarshal(rawSavings, &savings); err != nil {
				report.addError(prefix+".projected_savings_usd", "'projected_savings_usd' must be a number")
			} else if math.IsNaN(savings) || math.IsInf(savings, 0) || savings < 0 {
				report.addError(prefix+".projected_savings_usd", "'projected_savings_usd' must be a finite non-negative number")
			}
		}

		if strings.TrimSpace(id) != "" && strings.TrimSpace(resType) != "" {
			key := strings.Join([]string{provider, region, service, resType, account, id}, ":")
			if prev, exists := seen[key]; exists {
				report.addWarning(prefix, fmt.Sprintf("duplicate resource identity %q (same as resources[%d]; runtime deduplicates silently)", key, prev))
			} else {
				seen[key] = i
			}
		}
	}

	if rawFindings, ok := root["findings"]; ok && string(bytes.TrimSpace(rawFindings)) != "null" {
		var findings []json.RawMessage
		if err := json.Unmarshal(rawFindings, &findings); err != nil {
			report.addError("output.findings", "field 'findings' must be a JSON array")
			return
		}
		for i, item := range findings {
			prefix := fmt.Sprintf("findings[%d]", i)
			var f map[string]json.RawMessage
			if err := json.Unmarshal(item, &f); err != nil || f == nil {
				report.addError(prefix, "each finding must be a JSON object")
				continue
			}
			var fCRN, fResID string
			if raw, ok := f["crn"]; ok && string(bytes.TrimSpace(raw)) != "null" {
				if err := json.Unmarshal(raw, &fCRN); err != nil {
					report.addError(prefix+".crn", "'crn' must be a string")
				}
			}
			if raw, ok := f["resource_id"]; ok && string(bytes.TrimSpace(raw)) != "null" {
				if err := json.Unmarshal(raw, &fResID); err != nil {
					report.addError(prefix+".resource_id", "'resource_id' must be a string")
				}
			}
			if strings.TrimSpace(fCRN) == "" && strings.TrimSpace(fResID) == "" {
				report.addError(prefix, "each finding must specify 'resource_id' or 'crn'")
			}
			if raw, ok := f["is_waste"]; ok && string(bytes.TrimSpace(raw)) != "null" {
				var b bool
				if err := json.Unmarshal(raw, &b); err != nil {
					report.addError(prefix+".is_waste", "'is_waste' must be a boolean")
				}
			}
			if raw, ok := f["risk_score"]; ok && string(bytes.TrimSpace(raw)) != "null" {
				var risk int
				if err := json.Unmarshal(raw, &risk); err != nil || risk < 0 || risk > 100 {
					report.addError(prefix+".risk_score", "'risk_score' must be an integer between 0 and 100")
				}
			}
			if raw, ok := f["projected_savings_usd"]; ok && string(bytes.TrimSpace(raw)) != "null" {
				var savings float64
				if err := json.Unmarshal(raw, &savings); err != nil || math.IsNaN(savings) || math.IsInf(savings, 0) || savings < 0 {
					report.addError(prefix+".projected_savings_usd", "'projected_savings_usd' must be a finite non-negative number")
				}
			}
		}
	}
}
