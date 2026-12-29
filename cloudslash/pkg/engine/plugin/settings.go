// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package plugin

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"

	sdkmanifest "github.com/wearedevilabs/cloudslash-plugin-sdk/manifest"
)

// AllPluginsScope applies a setting to every plugin that declares its key.
const AllPluginsScope = "*"

var (
	userSettingsMu sync.RWMutex
	userSettings   map[string]map[string]string
)

// SetUserSettings installs the settings the user passed on the command line,
// keyed by lower-case plugin name (or AllPluginsScope) and then setting key.
// Every plugin launch and scan in this process reads them.
func SetUserSettings(s map[string]map[string]string) {
	userSettingsMu.Lock()
	userSettings = s
	userSettingsMu.Unlock()
}

// UserSettings returns the installed user settings.
func UserSettings() map[string]map[string]string {
	userSettingsMu.RLock()
	defer userSettingsMu.RUnlock()
	return userSettings
}

// ParseSettingFlags parses repeated "<plugin>.<key>=<value>" arguments. Use
// "*" as the plugin to apply a key to every plugin that declares it.
func ParseSettingFlags(items []string) (map[string]map[string]string, error) {
	out := map[string]map[string]string{}
	for _, item := range items {
		name, value, ok := strings.Cut(item, "=")
		if !ok {
			return nil, fmt.Errorf("invalid --set %q: want <plugin>.<key>=<value>", item)
		}
		scope, key, ok := strings.Cut(strings.TrimSpace(name), ".")
		scope, key = strings.ToLower(strings.TrimSpace(scope)), strings.TrimSpace(key)
		if !ok || scope == "" || key == "" {
			return nil, fmt.Errorf("invalid --set %q: want <plugin>.<key>=<value>", item)
		}
		if out[scope] == nil {
			out[scope] = map[string]string{}
		}
		out[scope][key] = value
	}
	return out, nil
}

// ResolvedSettings is what a plugin receives: Config goes into every
// ScanRequest, Env is added to the plugin process environment.
type ResolvedSettings struct {
	Config map[string]string
	Env    []string
}

// ResolveSettings merges user-provided values with the plugin's declared
// settings. Precedence: --set <plugin>.<key>, then --set *.<key>, then the
// declared environment variable of the host. It rejects keys the plugin did
// not declare and reports missing required settings.
func ResolveSettings(pluginNames []string, declared []sdkmanifest.Setting, user map[string]map[string]string, hostEnv func(string) string) (ResolvedSettings, error) {
	if hostEnv == nil {
		hostEnv = os.Getenv
	}
	names := make([]string, 0, len(pluginNames))
	for _, n := range pluginNames {
		if n = strings.ToLower(strings.TrimSpace(n)); n != "" {
			names = append(names, n)
		}
	}
	display := "plugin"
	if len(names) > 0 {
		display = names[0]
	}

	known := make(map[string]sdkmanifest.Setting, len(declared))
	var knownKeys []string
	for _, s := range declared {
		known[s.Key] = s
		knownKeys = append(knownKeys, s.Key)
	}
	sort.Strings(knownKeys)

	explicit := map[string]string{}
	for _, n := range names {
		for k, v := range user[n] {
			if _, ok := known[k]; !ok {
				if len(knownKeys) == 0 {
					return ResolvedSettings{}, fmt.Errorf("plugin %q declares no settings, so --set %s.%s is not valid", display, n, k)
				}
				return ResolvedSettings{}, fmt.Errorf("plugin %q has no setting %q (known: %s)", display, k, strings.Join(knownKeys, ", "))
			}
			explicit[k] = v
		}
	}

	res := ResolvedSettings{Config: map[string]string{}}
	var missing []string
	for _, s := range declared {
		val, ok := explicit[s.Key]
		if !ok {
			val, ok = user[AllPluginsScope][s.Key]
		}
		if !ok && s.Env != "" {
			if v := hostEnv(s.Env); v != "" {
				val, ok = v, true
			}
		}
		if !ok || val == "" {
			if s.Required {
				hint := fmt.Sprintf("--set %s.%s=<value>", display, s.Key)
				if s.Env != "" {
					hint += " or " + s.Env
				}
				missing = append(missing, fmt.Sprintf("%s (%s)", s.Key, hint))
			}
			continue
		}
		res.Config[s.Key] = val
		if s.Env != "" {
			res.Env = append(res.Env, s.Env+"="+val)
		}
	}
	if len(missing) > 0 {
		return ResolvedSettings{}, fmt.Errorf("plugin %q needs: %s", display, strings.Join(missing, "; "))
	}
	return res, nil
}
