// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package plugin

import (
	"strings"
	"testing"

	sdkmanifest "github.com/wearedevilabs/cloudslash-plugin-sdk/manifest"
)

func TestParseSettingFlags(t *testing.T) {
	got, err := ParseSettingFlags([]string{"Alpha.profile=sandbox", "*.project_id=p1", "alpha.token=a=b"})
	if err != nil {
		t.Fatal(err)
	}
	if got["alpha"]["profile"] != "sandbox" || got["*"]["project_id"] != "p1" || got["alpha"]["token"] != "a=b" {
		t.Fatalf("unexpected parse: %v", got)
	}
	for _, bad := range []string{"profile=x", "alpha.=x", ".k=x", "alpha.k"} {
		if _, err := ParseSettingFlags([]string{bad}); err == nil {
			t.Fatalf("%q must be rejected", bad)
		}
	}
}

func TestResolveSettingsPrecedenceAndEnv(t *testing.T) {
	declared := []sdkmanifest.Setting{{Key: "profile", Env: "ALPHA_PROFILE"}, {Key: "project_id", Env: "ALPHA_PROJECT"}}
	host := func(k string) string {
		return map[string]string{"ALPHA_PROFILE": "from-env", "ALPHA_PROJECT": "env-project"}[k]
	}
	user := map[string]map[string]string{
		"alpha": {"profile": "explicit"},
		"*":     {"project_id": "shared", "profile": "shared-profile"},
	}
	res, err := ResolveSettings([]string{"alpha"}, declared, user, host)
	if err != nil {
		t.Fatal(err)
	}
	if res.Config["profile"] != "explicit" || res.Config["project_id"] != "shared" {
		t.Fatalf("precedence wrong: %v", res.Config)
	}
	if strings.Join(res.Env, ",") != "ALPHA_PROFILE=explicit,ALPHA_PROJECT=shared" {
		t.Fatalf("env wrong: %v", res.Env)
	}

	res, err = ResolveSettings([]string{"alpha"}, declared, nil, host)
	if err != nil || res.Config["profile"] != "from-env" {
		t.Fatalf("env fallback: %v %v", res, err)
	}
}

func TestResolveSettingsRejectsUnknownAndMissing(t *testing.T) {
	declared := []sdkmanifest.Setting{{Key: "project_id", Env: "ALPHA_PROJECT", Required: true}}
	none := func(string) string { return "" }

	if _, err := ResolveSettings([]string{"alpha"}, declared, map[string]map[string]string{"alpha": {"projct_id": "x"}}, none); err == nil ||
		!strings.Contains(err.Error(), "known: project_id") {
		t.Fatalf("typo must list known keys, got %v", err)
	}
	if _, err := ResolveSettings([]string{"alpha"}, declared, nil, none); err == nil ||
		!strings.Contains(err.Error(), "--set alpha.project_id=<value> or ALPHA_PROJECT") {
		t.Fatalf("missing required must say how to set it, got %v", err)
	}
	if _, err := ResolveSettings([]string{"beta"}, nil, map[string]map[string]string{"beta": {"k": "v"}}, none); err == nil {
		t.Fatal("setting for a plugin that declares none must fail")
	}
	// A wildcard key the plugin does not declare is ignored, not an error.
	if _, err := ResolveSettings([]string{"beta"}, nil, map[string]map[string]string{"*": {"project_id": "x"}}, none); err != nil {
		t.Fatalf("wildcard must be ignored by plugins that do not declare it: %v", err)
	}
}
