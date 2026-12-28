// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestValidatePluginDir_ValidScriptPlugin(t *testing.T) {
	dir := t.TempDir()
	manifest := `name: cloudslash-plugin-demo
version: "0.1.0"
description: "Demo script scanner"
provider: "demo"
capabilities:
  - discovery
`
	script := `#!/usr/bin/env bash
cat <<EOF
{
  "provider": "demo",
  "account": "acct-1",
  "resources": [
    {
      "id": "res-1",
      "type": "volume",
      "service": "storage",
      "region": "us-east-1",
      "cost_monthly": 12.5,
      "tags": {"env": "prod"},
      "properties": {"attached": false}
    }
  ]
}
EOF
`
	writeTestFile(t, dir, "manifest.yaml", manifest, 0o644)
	writeTestFile(t, dir, "scan.sh", script, 0o755)

	rep := validatePluginDir(context.Background(), dir, pluginValidateOptions{Timeout: 10 * time.Second})
	if !rep.Valid {
		t.Fatalf("expected valid report, got errors: %+v", rep.Errors)
	}
	if rep.Kind != "script" || rep.Entrypoint != "scan.sh" || !rep.RanScript || rep.ResourceCount != 1 {
		t.Fatalf("unexpected report: %+v", rep)
	}
	if len(rep.Warnings) != 0 {
		t.Fatalf("expected no warnings, got: %+v", rep.Warnings)
	}
}

func TestValidatePluginDir_MissingRequiredFields(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "manifest.yaml", "provider: demo\n", 0o644)
	writeTestFile(t, dir, "scan.sh", "#!/usr/bin/env bash\necho '{\"provider\":\"demo\",\"account\":\"a\",\"resources\":[]}'\n", 0o755)

	rep := validatePluginDir(context.Background(), dir, pluginValidateOptions{SkipRun: true})
	if rep.Valid {
		t.Fatal("expected validation failure for missing name/version/description")
	}
	for _, check := range []string{"name", "version", "description"} {
		if !hasIssueCheck(rep.Errors, check) {
			t.Errorf("expected error for %q, got: %+v", check, rep.Errors)
		}
	}
}

func TestValidatePluginDir_UppercaseNameRejected(t *testing.T) {
	dir := t.TempDir()
	manifest := `name: CloudSlash-Plugin-Demo
version: "1.0.0"
description: "Invalid uppercase name"
provider: "demo"
`
	writeTestFile(t, dir, "manifest.yaml", manifest, 0o644)
	writeTestFile(t, dir, "go.mod", "module example.com/demo\n\ngo 1.26\n", 0o644)

	rep := validatePluginDir(context.Background(), dir, pluginValidateOptions{})
	if rep.Valid {
		t.Fatal("expected validation failure for uppercase plugin name")
	}
	if !hasIssueCheck(rep.Errors, "name") {
		t.Fatalf("expected name error, got: %+v", rep.Errors)
	}
}

func TestValidatePluginDir_MalformedJSONAndMissingIDType(t *testing.T) {
	manifest := `name: cloudslash-plugin-bad
version: "0.1.0"
description: "Bad output test"
provider: "bad"
`
	t.Run("malformed json", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, dir, "manifest.yaml", manifest, 0o644)
		writeTestFile(t, dir, "scan.sh", "#!/usr/bin/env bash\necho '{not json'\n", 0o755)

		rep := validatePluginDir(context.Background(), dir, pluginValidateOptions{Timeout: 10 * time.Second})
		if rep.Valid || !hasIssueCheck(rep.Errors, "output") {
			t.Fatalf("expected output error for malformed JSON, got: valid=%v errors=%+v", rep.Valid, rep.Errors)
		}
	})

	t.Run("trailing content after json", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, dir, "manifest.yaml", manifest, 0o644)
		writeTestFile(t, dir, "scan.sh", "#!/usr/bin/env bash\nprintf '{\"resources\":[]}\nextra'\n", 0o755)

		rep := validatePluginDir(context.Background(), dir, pluginValidateOptions{Timeout: 10 * time.Second})
		if rep.Valid || !hasIssueCheck(rep.Errors, "output") {
			t.Fatalf("expected output error for trailing stdout, got: valid=%v errors=%+v", rep.Valid, rep.Errors)
		}
	})

	t.Run("missing id and type", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, dir, "manifest.yaml", manifest, 0o644)
		writeTestFile(t, dir, "scan.sh", "#!/usr/bin/env bash\necho '{\"provider\":\"bad\",\"account\":\"a\",\"resources\":[{\"region\":\"us-east-1\",\"cost_monthly\":\"nope\"}]}'\n", 0o755)

		rep := validatePluginDir(context.Background(), dir, pluginValidateOptions{Timeout: 10 * time.Second})
		if rep.Valid {
			t.Fatal("expected failure for missing id/type and bad cost_monthly")
		}
		for _, check := range []string{"resources[0].id", "resources[0].type", "resources[0].cost_monthly"} {
			if !hasIssueCheck(rep.Errors, check) {
				t.Errorf("expected error for %q, got: %+v", check, rep.Errors)
			}
		}
	})

	t.Run("duplicate resource warns", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, dir, "manifest.yaml", manifest, 0o644)
		writeTestFile(t, dir, "scan.sh", "#!/usr/bin/env bash\necho '{\"provider\":\"bad\",\"account\":\"a\",\"resources\":[{\"id\":\"x\",\"type\":\"disk\",\"service\":\"storage\",\"region\":\"us-east-1\"},{\"id\":\"x\",\"type\":\"disk\",\"service\":\"storage\",\"region\":\"us-east-1\"}]}'\n", 0o755)

		rep := validatePluginDir(context.Background(), dir, pluginValidateOptions{Timeout: 10 * time.Second})
		if !rep.Valid {
			t.Fatalf("expected valid report with duplicate warning, got errors: %+v", rep.Errors)
		}
		if !hasIssueCheck(rep.Warnings, "resources[1]") {
			t.Fatalf("expected duplicate warning, got: %+v", rep.Warnings)
		}
	})
}

func TestValidatePluginDir_GoPluginManifestCheck(t *testing.T) {
	dir := t.TempDir()
	manifest := `name: cloudslash-plugin-mygo
version: "1.2.3"
description: "Go scanner plugin"
provider: "mygo"
permissions:
  mygo:
    read:
      - instances:list
`
	writeTestFile(t, dir, "manifest.yaml", manifest, 0o644)
	writeTestFile(t, dir, "go.mod", "module example.com/cloudslash-plugin-mygo\n\ngo 1.26\n", 0o644)

	rep := validatePluginDir(context.Background(), dir, pluginValidateOptions{})
	if !rep.Valid {
		t.Fatalf("expected valid uncompiled Go plugin report, got errors: %+v", rep.Errors)
	}
	if rep.Kind != "go" || rep.Entrypoint != "" {
		t.Fatalf("unexpected Go plugin report: %+v", rep)
	}
	if !hasIssueCheck(rep.Warnings, "binary") {
		t.Fatalf("expected warning about missing compiled binary, got: %+v", rep.Warnings)
	}

	// Once binary exists, warning disappears.
	writeTestFile(t, dir, "cloudslash-plugin-mygo", "#!/bin/sh\n", 0o755)
	rep2 := validatePluginDir(context.Background(), dir, pluginValidateOptions{})
	if !rep2.Valid || rep2.Entrypoint != "cloudslash-plugin-mygo" || hasIssueCheck(rep2.Warnings, "binary") {
		t.Fatalf("expected clean compiled Go plugin report, got: %+v", rep2)
	}
}

func TestValidatePluginDir_EnvOverride(t *testing.T) {
	dir := t.TempDir()
	manifest := `name: cloudslash-plugin-envtest
version: "0.1.0"
description: "Env override test"
provider: "envtest"
`
	script := `#!/usr/bin/env bash
printf '{"provider":"envtest","account":"%s","resources":[{"id":"r1","type":"item","service":"s","region":"global"}]}\n' "${CLOUDSLASH_ACCOUNT:-missing}"
`
	writeTestFile(t, dir, "manifest.yaml", manifest, 0o644)
	writeTestFile(t, dir, "scan.sh", script, 0o755)

	rep := validatePluginDir(context.Background(), dir, pluginValidateOptions{
		Env:     []string{"CLOUDSLASH_ACCOUNT=custom"},
		Timeout: 10 * time.Second,
	})
	if !rep.Valid || rep.ResourceCount != 1 {
		t.Fatalf("expected valid report with --env, got: %+v", rep)
	}

	// Invalid --env without '=' fails.
	repBad := validatePluginDir(context.Background(), dir, pluginValidateOptions{
		Env:     []string{"INVALID_ENV"},
		Timeout: 10 * time.Second,
	})
	if repBad.Valid || !hasIssueCheck(repBad.Errors, "env") {
		t.Fatalf("expected env error, got: %+v", repBad)
	}
}

func writeTestFile(t *testing.T, dir, name, content string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), mode); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func hasIssueCheck(issues []PluginValidationIssue, check string) bool {
	for _, iss := range issues {
		if iss.Check == check || strings.HasPrefix(iss.Check, check) && iss.Check == check {
			return true
		}
	}
	return false
}
