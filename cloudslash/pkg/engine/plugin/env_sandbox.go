// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package plugin

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	sdkmanifest "github.com/wearedevilabs/cloudslash-plugin-sdk/manifest"
)

// safeBaseEnvKeys is the strict OS/runtime baseline every isolated plugin
// subprocess receives. No user credentials, API tokens, or database URLs are
// ever included here.
var safeBaseEnvKeys = map[string]bool{
	"PATH":                    true,
	"HOME":                    true,
	"USER":                    true,
	"LOGNAME":                 true,
	"SHELL":                   true,
	"TERM":                    true,
	"COLORTERM":               true,
	"LANG":                    true,
	"TZ":                      true,
	"TMPDIR":                  true,
	"TEMP":                    true,
	"TMP":                     true,
	"HTTP_PROXY":              true,
	"HTTPS_PROXY":             true,
	"NO_PROXY":                true,
	"http_proxy":              true,
	"https_proxy":             true,
	"no_proxy":                true,
	"SSL_CERT_FILE":           true,
	"SSL_CERT_DIR":            true,
	"SYSTEMROOT":              true,
	"USERPROFILE":             true,
	"APPDATA":                 true,
	"LOCALAPPDATA":            true,
	"COMSPEC":                 true,
	"CLOUDSLASH_HOME":         true,
	"CLOUDSLASH_PLUGIN_MAGIC": true,
}

func isSafeBaseEnvKey(key string) bool {
	if safeBaseEnvKeys[key] {
		return true
	}
	return strings.HasPrefix(key, "LC_") || strings.HasPrefix(key, "XDG_")
}

// MinimalBaseEnv strips all non-baseline environment variables from hostEnv.
// Used for version/preflight probes that require zero provider credentials.
func MinimalBaseEnv(hostEnv []string) []string {
	out := make([]string, 0, 24)
	for _, entry := range hostEnv {
		k, _, ok := strings.Cut(entry, "=")
		if ok && isSafeBaseEnvKey(k) {
			out = append(out, entry)
		}
	}
	return out
}

// isValidEnvPattern enforces that a manifest-declared env pattern is specific
// enough that a plugin cannot bypass isolation with "*" or a 1-letter wildcard.
func isValidEnvPattern(pattern string) bool {
	p := strings.TrimSpace(pattern)
	if p == "" || p == "*" {
		return false
	}
	if strings.HasSuffix(p, "*") {
		prefix := strings.TrimSuffix(p, "*")
		// Require at least 3 chars ending in '_' (e.g. "AWS_*", "GITHUB_*", "DD_*").
		if len(prefix) < 3 || !strings.HasSuffix(prefix, "_") {
			return false
		}
		return validEnvKey(strings.TrimSuffix(prefix, "_"))
	}
	return validEnvKey(p)
}

func envKeyMatchesPattern(key, pattern string) bool {
	if strings.HasSuffix(pattern, "*") {
		prefix := strings.TrimSuffix(pattern, "*")
		return strings.HasPrefix(key, prefix)
	}
	return key == pattern
}

// AllowedEnvPatterns returns the strict environment-variable allowlist for a
// plugin. If the plugin declares an `auth` contract in plugin.json/manifest.yaml,
// only those validated patterns + method env vars are allowed. For legacy plugins
// without an `auth` contract, Core enforces the generic provider-agnostic prefix
// `<UPPER_PLUGIN_NAME>_*` so cross-provider credentials are still blocked.
func AllowedEnvPatterns(pluginName string, auth *sdkmanifest.AuthSpec) []string {
	seen := make(map[string]bool)
	var out []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if isValidEnvPattern(p) && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}

	if auth != nil {
		for _, p := range auth.EnvVars {
			add(p)
		}
		for _, m := range auth.Methods {
			if m.EnvVar != "" {
				add(m.EnvVar)
			}
		}
	}

	if len(out) == 0 {
		// Generic cloud-agnostic fallback: `<UPPER_PLUGIN_NAME>_*`
		clean := strings.ToUpper(strings.ReplaceAll(sanitizePluginKey(pluginName), "-", "_"))
		if len(clean) >= 2 {
			add(clean + "_*")
		}
	}

	sort.Strings(out)
	return out
}

// DeclaredSecretVars returns the concrete env var names that Core should look
// up in the per-plugin OS Keychain namespace before launching the plugin.
func DeclaredSecretVars(pluginName string, auth *sdkmanifest.AuthSpec) []string {
	seen := make(map[string]bool)
	var vars []string
	add := func(v string) {
		v = strings.TrimSpace(v)
		if validEnvKey(v) && !seen[v] {
			seen[v] = true
			vars = append(vars, v)
		}
	}
	if auth != nil {
		for _, m := range auth.Methods {
			if m.EnvVar != "" {
				add(m.EnvVar)
			}
		}
		for _, p := range auth.EnvVars {
			if !strings.HasSuffix(p, "*") {
				add(p)
			}
		}
	}
	if len(vars) == 0 {
		clean := strings.ToUpper(strings.ReplaceAll(sanitizePluginKey(pluginName), "-", "_"))
		if len(clean) >= 2 {
			add(clean + "_TOKEN")
			add(clean + "_API_KEY")
		}
	}
	return vars
}

// BuildIsolatedPluginEnv constructs the scrubbed environment for a single
// plugin subprocess:
//  1. Minimal OS/runtime baseline (PATH, HOME, TMPDIR, proxy, TLS certs).
//  2. Only host env vars matching THIS plugin's declared allowlist.
//  3. Per-plugin OS Keychain secrets (injected only if not overridden in host env).
//
// Unrelated credentials (other providers' tokens, DATABASE_URL, LLM keys, etc.)
// are strictly stripped and never visible to the plugin process.
func BuildIsolatedPluginEnv(
	pluginName string,
	auth *sdkmanifest.AuthSpec,
	hostEnv []string,
	secretLoader func(pluginName, envVar string) (string, bool),
) []string {
	patterns := AllowedEnvPatterns(pluginName, auth)
	secretVars := DeclaredSecretVars(pluginName, auth)

	envMap := make(map[string]string, 32)
	for _, entry := range hostEnv {
		k, v, ok := strings.Cut(entry, "=")
		if !ok || k == "" {
			continue
		}
		if isSafeBaseEnvKey(k) {
			envMap[k] = v
			continue
		}
		for _, pat := range patterns {
			if envKeyMatchesPattern(k, pat) {
				envMap[k] = v
				break
			}
		}
	}

	// Inject OS Keychain secrets scoped strictly to THIS plugin (if not set in shell env).
	if secretLoader != nil {
		for _, key := range secretVars {
			if existing, ok := envMap[key]; ok && existing != "" {
				continue
			}
			if val, ok := secretLoader(pluginName, key); ok && val != "" {
				envMap[key] = val
			}
		}
	}

	keys := make([]string, 0, len(envMap))
	for k := range envMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+envMap[k])
	}
	return out
}

// LoadAuthSpecForBinary loads the plugin's declared AuthSpec from its sibling
// plugin.json or manifest.yaml file, returning nil if absent.
func LoadAuthSpecForBinary(binaryPath string) *sdkmanifest.AuthSpec {
	if binaryPath == "" {
		return nil
	}
	pm, err := LoadManifest(filepath.Dir(binaryPath))
	if err != nil || pm == nil {
		return nil
	}
	return pm.Auth
}

// isolatedPluginCmd creates an *exec.Cmd with a strictly sandboxed environment
// containing ONLY the OS baseline, this plugin's allowlisted env vars, and this
// plugin's OS Keychain secrets.
func isolatedPluginCmd(binaryPath, pluginName string) *exec.Cmd {
	cmd := exec.Command(binaryPath)
	auth := LoadAuthSpecForBinary(binaryPath)
	cmd.Env = BuildIsolatedPluginEnv(pluginName, auth, os.Environ(), LoadPluginSecret)
	// Settings the user passed with --set are exported under the variable names
	// the plugin declared, so the plugin's provider SDK sees them as usual.
	if pm, err := LoadManifest(filepath.Dir(binaryPath)); err == nil && pm != nil {
		if resolved, err := ResolveSettings([]string{pluginName, pm.Provider.Name, pm.Name}, pm.Settings, UserSettings(), nil); err == nil {
			cmd.Env = append(cmd.Env, resolved.Env...)
		}
	}
	return cmd
}
