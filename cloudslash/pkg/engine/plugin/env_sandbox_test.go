// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package plugin

import (
	"strings"
	"testing"

	sdkmanifest "github.com/wearedevilabs/cloudslash-plugin-sdk/manifest"
)

func envSliceToMap(env []string) map[string]string {
	m := make(map[string]string, len(env))
	for _, e := range env {
		if k, v, ok := strings.Cut(e, "="); ok {
			m[k] = v
		}
	}
	return m
}

func TestPerPluginEnvIsolationBlocksCrossProviderSecrets(t *testing.T) {
	hostEnv := []string{
		"PATH=/usr/bin:/bin",
		"HOME=/Users/tester",
		"AWS_ACCESS_KEY_ID=AKIAFAKEKEY123456789",
		"AWS_SECRET_ACCESS_KEY=super-secret-aws-key",
		"GITHUB_TOKEN=ghp_supersecretgithubtoken",
		"DATABASE_URL=postgres://user:pass@host/db",
		"OPENAI_API_KEY=sk-secret-openai",
		"NOTION_TOKEN=ntn_only_for_notion",
	}

	// 1. Legacy plugin without auth spec ("notion") only gets NOTION_* + OS baseline
	notionEnv := envSliceToMap(BuildIsolatedPluginEnv("notion", nil, hostEnv, nil))
	if notionEnv["NOTION_TOKEN"] != "ntn_only_for_notion" {
		t.Fatalf("expected NOTION_TOKEN to pass through to notion plugin")
	}
	for _, forbidden := range []string{"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "GITHUB_TOKEN", "DATABASE_URL", "OPENAI_API_KEY"} {
		if _, leaked := notionEnv[forbidden]; leaked {
			t.Fatalf("SECURITY FAILURE: %s leaked into notion plugin env", forbidden)
		}
	}
	if notionEnv["PATH"] == "" || notionEnv["HOME"] == "" {
		t.Fatalf("expected minimal OS baseline (PATH, HOME) to be preserved")
	}

	// 2. Plugin with explicit auth contract + Keychain injection
	customAuth := &sdkmanifest.AuthSpec{
		EnvVars: []string{"MYAPP_*", "*", "A*"}, // "*" and "A*" must be rejected!
		Methods: []sdkmanifest.AuthMethod{
			{Type: "secret", Label: "API Token", EnvVar: "MYAPP_API_TOKEN"},
		},
	}
	keychain := func(pluginName, envVar string) (string, bool) {
		if pluginName == "myapp" && envVar == "MYAPP_API_TOKEN" {
			return "kc_secret_value", true
		}
		if pluginName == "github" && envVar == "GITHUB_TOKEN" {
			return "kc_github_token", true
		}
		return "", false
	}

	appEnv := envSliceToMap(BuildIsolatedPluginEnv("myapp", customAuth, hostEnv, keychain))
	if appEnv["MYAPP_API_TOKEN"] != "kc_secret_value" {
		t.Fatalf("expected Keychain secret MYAPP_API_TOKEN to be injected, got %q", appEnv["MYAPP_API_TOKEN"])
	}
	for _, forbidden := range []string{"AWS_SECRET_ACCESS_KEY", "GITHUB_TOKEN", "DATABASE_URL", "OPENAI_API_KEY", "NOTION_TOKEN"} {
		if _, leaked := appEnv[forbidden]; leaked {
			t.Fatalf("SECURITY FAILURE: wildcard bypass leaked %s into myapp plugin", forbidden)
		}
	}

	// 3. Explicit host env var takes precedence over Keychain (CI/override semantics)
	ghAuth := &sdkmanifest.AuthSpec{
		EnvVars: []string{"GITHUB_TOKEN"},
		Methods: []sdkmanifest.AuthMethod{{Type: "secret", EnvVar: "GITHUB_TOKEN"}},
	}
	ghEnv := envSliceToMap(BuildIsolatedPluginEnv("github", ghAuth, hostEnv, keychain))
	if ghEnv["GITHUB_TOKEN"] != "ghp_supersecretgithubtoken" {
		t.Fatalf("expected explicit shell GITHUB_TOKEN to take precedence, got %q", ghEnv["GITHUB_TOKEN"])
	}
	if _, leaked := ghEnv["AWS_SECRET_ACCESS_KEY"]; leaked {
		t.Fatalf("SECURITY FAILURE: AWS_SECRET_ACCESS_KEY leaked into github plugin")
	}
}

func TestMinimalBaseEnvStripsAllSecrets(t *testing.T) {
	hostEnv := []string{
		"PATH=/usr/bin",
		"HOME=/Users/tester",
		"AWS_SECRET_ACCESS_KEY=secret",
		"GITHUB_TOKEN=secret",
		"DATABASE_URL=secret",
	}
	base := envSliceToMap(MinimalBaseEnv(hostEnv))
	if base["PATH"] != "/usr/bin" || base["HOME"] != "/Users/tester" {
		t.Fatalf("expected PATH and HOME preserved, got %+v", base)
	}
	if len(base) != 2 {
		t.Fatalf("expected all secrets stripped from MinimalBaseEnv, got %+v", base)
	}
}
