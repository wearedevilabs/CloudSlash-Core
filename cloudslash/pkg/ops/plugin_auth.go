// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package ops

import (
	"fmt"
	"os"
	"strings"

	sdkmanifest "github.com/wearedevilabs/cloudslash-plugin-sdk/manifest"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/plugin"
)

// PluginAuthVarStatus reports where one allowed credential variable is sourced
// without ever exposing its secret value.
type PluginAuthVarStatus struct {
	EnvVar string
	Source string // "env" | "keychain" | "unset"
}

// PluginAuthSummary describes a plugin's declared auth contract, strict env
// sandbox allowlist, and current credential status.
type PluginAuthSummary struct {
	PluginName     string
	Summary        string
	AllowedEnv     []string
	ExplicitPolicy bool // true when manifest declared an auth contract
	Methods        []sdkmanifest.AuthMethod
	SecretVars     []PluginAuthVarStatus
}

// InspectPluginAuth loads the installed plugin's manifest (if present) and
// computes its strict env sandbox rules and current credential status.
func InspectPluginAuth(name string) *PluginAuthSummary {
	norm := strings.ToLower(strings.TrimSpace(name))
	var auth *sdkmanifest.AuthSpec
	if dir, err := findInstalledPluginDir(norm); err == nil {
		if pm, mErr := plugin.LoadManifest(dir); mErr == nil && pm != nil {
			auth = pm.Auth
		}
	}

	patterns := plugin.AllowedEnvPatterns(norm, auth)
	secretVars := plugin.DeclaredSecretVars(norm, auth)

	var statuses []PluginAuthVarStatus
	for _, v := range secretVars {
		src := "unset"
		if os.Getenv(v) != "" {
			src = "env"
		} else if _, ok := plugin.LoadPluginSecret(norm, v); ok {
			src = "keychain"
		}
		statuses = append(statuses, PluginAuthVarStatus{EnvVar: v, Source: src})
	}

	summary := ""
	var methods []sdkmanifest.AuthMethod
	if auth != nil {
		summary = auth.Summary
		methods = auth.Methods
	}

	return &PluginAuthSummary{
		PluginName:     norm,
		Summary:        summary,
		AllowedEnv:     patterns,
		ExplicitPolicy: auth != nil,
		Methods:        methods,
		SecretVars:     statuses,
	}
}

// PluginConnectHint returns a concise, provider-agnostic one-line connection
// tip derived strictly from the plugin's own declared auth contract.
func PluginConnectHint(name string) string {
	info := InspectPluginAuth(name)
	for _, m := range info.Methods {
		if m.Type == "cli" && strings.TrimSpace(m.LoginCmd) != "" {
			return fmt.Sprintf("run '%s' or 'cs plugin auth %s'", m.LoginCmd, info.PluginName)
		}
	}
	return fmt.Sprintf("run 'cs plugin auth %s'", info.PluginName)
}
