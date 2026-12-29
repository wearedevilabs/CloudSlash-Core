// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"text/template"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/aibridge"
)

type pluginScaffoldOptions struct {
	Name        string // e.g. "Omg"
	StructName  string // e.g. "Omg"
	NameLower   string // e.g. "omg"
	RepoName    string // e.g. "cloudslash-plugin-omg"
	Author      string // GitHub handle / org
	Category    string // cloud, database, k8s, saas, custom
	Description string
	Starter     bool // true = working sample Scan() out of the box
}

func isInteractiveTerminal() bool {
	fi, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

// detectDefaultAuthor returns a clean GitHub-safe handle from git/gh config,
// falling back to "yourname".
func detectDefaultAuthor() string {
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()

	for _, args := range [][]string{
		{"git", "config", "--get", "github.user"},
		{"git", "config", "--get", "user.name"},
	} {
		out, err := exec.CommandContext(ctx, args[0], args[1:]...).Output()
		if err == nil {
			clean := sanitizeHandle(string(out))
			if clean != "" {
				return clean
			}
		}
	}
	return "yourname"
}

var nonHandleCharRe = regexp.MustCompile(`[^a-zA-Z0-9-]+`)

func sanitizeHandle(s string) string {
	s = strings.TrimSpace(s)
	s = nonHandleCharRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	return s
}

func openPluginDirectory(dir, target string) error {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		absDir = dir
	}
	switch target {
	case "", "none":
		return nil
	case "cursor":
		return exec.Command("cursor", absDir).Start()
	case "code":
		return exec.Command("code", absDir).Start()
	case "finder", "files":
		switch runtime.GOOS {
		case "darwin":
			return exec.Command("open", absDir).Start()
		case "linux":
			return exec.Command("xdg-open", absDir).Start()
		case "windows":
			return exec.Command("explorer", absDir).Start()
		}
	}
	return nil
}

func buildAndInstallPluginDir(ctx context.Context, dir string) (string, error) {
	origDir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if err := os.Chdir(dir); err != nil {
		return "", err
	}
	defer func() { _ = os.Chdir(origDir) }()

	mf, err := loadPublishManifest()
	if err != nil {
		return "", err
	}
	binName := fmt.Sprintf("cloudslash-plugin-%s", mf.Name)

	tidyCmd := exec.CommandContext(ctx, "go", "mod", "tidy")
	tidyCmd.Stdout = os.Stdout
	tidyCmd.Stderr = os.Stderr
	if err := tidyCmd.Run(); err != nil {
		return "", fmt.Errorf("go mod tidy failed: %w", err)
	}

	buildCmd := exec.CommandContext(ctx, "go", "build", "-o", binName, ".")
	buildCmd.Stdout = os.Stdout
	buildCmd.Stderr = os.Stderr
	if err := buildCmd.Run(); err != nil {
		return "", fmt.Errorf("go build failed: %w", err)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	installDir := filepath.Join(home, ".cloudslash", "plugins", mf.Name)
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		return "", err
	}

	binBytes, err := os.ReadFile(binName)
	if err != nil {
		return "", err
	}
	destBin := filepath.Join(installDir, binName)
	if err := os.WriteFile(destBin, binBytes, 0o755); err != nil {
		return "", err
	}
	if pjBytes, err := os.ReadFile("plugin.json"); err == nil {
		_ = os.WriteFile(filepath.Join(installDir, "plugin.json"), pjBytes, 0o644)
	}
	return installDir, nil
}

func renderPluginKitFiles(opts pluginScaffoldOptions, outputDir string) ([]string, error) {
	mainTmpl := pluginMainTmpl
	if opts.Starter {
		mainTmpl = pluginStarterMainTmpl
	}

	specs := []struct {
		name string
		tmpl string
		data any
	}{
		{name: "main.go", tmpl: mainTmpl, data: pluginData{Name: opts.Name, StructName: opts.StructName, NameLower: opts.NameLower}},
		{name: "main_test.go", tmpl: pluginTestTmpl, data: opts},
		{name: "AGENTS.md", tmpl: pluginAgentsMDTmpl, data: opts},
		{name: "README.md", tmpl: pluginReadmeTmpl, data: opts},
	}

	var written []string
	for _, spec := range specs {
		t, err := template.New(spec.name).Parse(spec.tmpl)
		if err != nil {
			return nil, fmt.Errorf("renderPluginKitFiles: parse %q: %w", spec.name, err)
		}
		var buf bytes.Buffer
		if err := t.Execute(&buf, spec.data); err != nil {
			return nil, fmt.Errorf("renderPluginKitFiles: execute %q: %w", spec.name, err)
		}
		dest := filepath.Join(outputDir, spec.name)
		if err := os.WriteFile(dest, buf.Bytes(), 0o644); err != nil {
			return nil, fmt.Errorf("renderPluginKitFiles: write %s: %w", dest, err)
		}
		written = append(written, spec.name)
	}
	return written, nil
}

func normalizePluginLang(raw string) (string, error) {
	lang := strings.ToLower(strings.TrimSpace(raw))
	if lang == "" {
		return "go", nil
	}
	switch lang {
	case "go", "python", "node", "bash":
		return lang, nil
	default:
		return "", fmt.Errorf("unsupported --lang %q (expected one of: go, python, node, bash)", raw)
	}
}

// writeAIPluginFromPaste extracts ```cloudslash-plugin blocks strictly against
// aibridge.AllowedPluginFiles, writes them into dir (chmod +x for scripts), and
// runs validatePluginDir automatically.
func writeAIPluginFromPaste(ctx context.Context, dir, raw string, opts pluginValidateOptions) ([]string, *PluginValidationReport, error) {
	files, err := aibridge.ExtractPluginBlocks(raw)
	if err != nil {
		return nil, nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, nil, fmt.Errorf("create plugin directory %s: %w", dir, err)
	}

	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		mode := os.FileMode(0o644)
		if aibridge.IsScriptPluginFile(name) {
			mode = 0o755
		}
		dest := filepath.Join(dir, name)
		if err := os.WriteFile(dest, []byte(files[name]), mode); err != nil {
			return nil, nil, fmt.Errorf("write %s: %w", dest, err)
		}
	}

	absDir, err := filepath.Abs(dir)
	if err != nil {
		absDir = dir
	}
	report := validatePluginDir(ctx, absDir, opts)
	return names, report, nil
}

func renderScriptPluginFiles(opts pluginScaffoldOptions, lang, outputDir string) ([]string, error) {
	var scriptName, scriptBody, runHint string
	envPrefix := strings.ToUpper(strings.ReplaceAll(opts.NameLower, "-", "_"))

	switch lang {
	case "python":
		scriptName = "scan.py"
		runHint = "python3 scan.py | jq ."
		scriptBody = fmt.Sprintf(`#!/usr/bin/env python3
"""Read-only CloudSlash script plugin for %s."""
import json
import os
import sys


def main() -> None:
    # Plugin config keys arrive as CLOUDSLASH_<UPPERCASE_KEY> env vars.
    # Replace this sample payload with real API calls; send logs to stderr.
    account = os.environ.get("CLOUDSLASH_ACCOUNT", "local")
    _token = os.environ.get("CLOUDSLASH_%s_TOKEN", "")
    if not _token:
        print("tip: set CLOUDSLASH_%s_TOKEN for live API discovery", file=sys.stderr)

    payload = {
        "provider": %q,
        "account": account,
        "resources": [
            {
                "id": "example-resource-1",
                "type": "instance",
                "service": "compute",
                "region": "us-east-1",
                "cost_monthly": 0,
                # Optional waste finding fields (set is_waste=True only with real evidence):
                # "is_waste": False,
                # "waste_reason": "",
                # "risk_score": 0,
                # "suggested_action": "",
                # "projected_savings_usd": 0,
                "tags": {"env": "dev"},
                "properties": {
                    "state": "running",
                    "source_note": "starter sample — replace with real API data",
                },
            }
        ],
        # Optional top-level findings referencing resources by resource_id or crn:
        # "findings": [],
    }
    print(json.dumps(payload, indent=2))


if __name__ == "__main__":
    main()
`, opts.Name, envPrefix, envPrefix, opts.NameLower)
	case "node":
		scriptName = "scan.js"
		runHint = "node scan.js | jq ."
		scriptBody = fmt.Sprintf(`#!/usr/bin/env node
// Read-only CloudSlash script plugin for %s.
// Plugin config keys arrive as CLOUDSLASH_<UPPERCASE_KEY> env vars.
// Send diagnostics to stderr so stdout remains a single JSON object.

const account = process.env.CLOUDSLASH_ACCOUNT || "local";
const token = process.env.CLOUDSLASH_%s_TOKEN || "";
if (!token) {
  console.error("tip: set CLOUDSLASH_%s_TOKEN for live API discovery");
}

const payload = {
  provider: %q,
  account,
  resources: [
    {
      id: "example-resource-1",
      type: "instance",
      service: "compute",
      region: "us-east-1",
      cost_monthly: 0,
      // Optional waste finding fields (set is_waste: true only with real evidence):
      // is_waste: false,
      // waste_reason: "",
      // risk_score: 0,
      // suggested_action: "",
      // projected_savings_usd: 0,
      tags: { env: "dev" },
      properties: {
        state: "running",
        source_note: "starter sample — replace with real API data",
      },
    },
  ],
  // Optional top-level findings referencing resources by resource_id or crn:
  // findings: [],
};

console.log(JSON.stringify(payload, null, 2));
`, opts.Name, envPrefix, envPrefix, opts.NameLower)
	case "bash":
		scriptName = "scan.sh"
		runHint = "bash scan.sh | jq ."
		scriptBody = fmt.Sprintf(`#!/usr/bin/env bash
# Read-only CloudSlash script plugin for %s.
# Plugin config keys arrive as CLOUDSLASH_<UPPERCASE_KEY> env vars.
# Send diagnostics to stderr so stdout remains a single JSON object.
set -euo pipefail

account="${CLOUDSLASH_ACCOUNT:-local}"
if [[ -z "${CLOUDSLASH_%s_TOKEN:-}" ]]; then
  echo "tip: set CLOUDSLASH_%s_TOKEN for live API discovery" >&2
fi

cat <<EOF
{
  "provider": "%s",
  "account": "${account}",
  "resources": [
    {
      "id": "example-resource-1",
      "type": "instance",
      "service": "compute",
      "region": "us-east-1",
      "cost_monthly": 0,
      "tags": {"env": "dev"},
      "properties": {
        "state": "running",
        "source_note": "starter sample — replace with real API data"
      }
    }
  ],
  "findings": []
}
EOF
`, opts.Name, envPrefix, envPrefix, opts.NameLower)
	default:
		return nil, fmt.Errorf("unsupported script language %q", lang)
	}

	manifestYAML := fmt.Sprintf(`name: %q
version: "0.1.0"
description: %q
author: %q
license: "Apache-2.0"
provider: %q
capabilities:
  - "discovery"
tags:
  - %q
  - %q
`, opts.RepoName, opts.Description, opts.Author, opts.NameLower, opts.NameLower, opts.Category)

	readmeMD := fmt.Sprintf(`# %s

Read-only CloudSlash script plugin for **%s** (%s runtime, Apache-2.0).

## Contract

The plugin prints a single JSON object to stdout matching the CloudSlash
`+"`runtime/script`"+` contract and exits `+"`0`"+`. Diagnostics go to stderr.
Config values passed via CloudSlash arrive as `+"`CLOUDSLASH_<UPPERCASE_KEY>`"+`
environment variables (for example `+"`CLOUDSLASH_%s_TOKEN`"+`).

Optional waste findings can be emitted inline on each resource (`+"`is_waste`"+`,
`+"`waste_reason`"+`, `+"`risk_score`"+`, `+"`suggested_action`"+`, `+"`projected_savings_usd`"+`)
or in a top-level `+"`findings`"+` array referencing `+"`resource_id`"+` or `+"`crn`"+`.

## Validate & Test Locally

`+"```bash"+`
# Validate manifest and execute %s against the runtime schema
cs plugin validate .

# Run directly and inspect JSON output
%s

# Test with custom environment variables
cs plugin validate . --env CLOUDSLASH_%s_TOKEN=example --env CLOUDSLASH_ACCOUNT=sandbox
`+"```"+`

## Install Locally

Copy this directory alongside the `+"`cloudslash-plugin-script`"+` binary (named
`+"`%s`"+`) into `+"`~/.cloudslash/plugins/%s/`"+`, then run:

`+"```bash"+`
cs scan --allow-unsigned
`+"```"+`

Replace the starter resource in `+"`%s`"+` with real API discovery and real pricing
(leave `+"`cost_monthly: 0`"+` when pricing is not backed by API data).
`, opts.RepoName, opts.Name, lang, envPrefix, scriptName, runHint, envPrefix, opts.RepoName, opts.NameLower, scriptName)

	files := []struct {
		name    string
		content string
		mode    os.FileMode
	}{
		{name: "manifest.yaml", content: manifestYAML, mode: 0o644},
		{name: scriptName, content: scriptBody, mode: 0o755},
		{name: "README.md", content: readmeMD, mode: 0o644},
	}

	var written []string
	for _, f := range files {
		dest := filepath.Join(outputDir, f.name)
		if err := os.WriteFile(dest, []byte(f.content), f.mode); err != nil {
			return nil, fmt.Errorf("renderScriptPluginFiles: write %s: %w", dest, err)
		}
		written = append(written, f.name)
	}
	return written, nil
}

// pluginStarterMainTmpl streams 2 realistic starter nodes + 1 waste finding + 1 edge
// so developers can immediately run `cs plugin dev && cs tui --allow-unsigned` and see
// their plugin live before swapping in their real API client.
const pluginStarterMainTmpl = `// Code generated by cloudslash plugin create --starter.
package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared"
	pb "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
	"github.com/hashicorp/go-plugin"
)

// {{.StructName}}Provider implements the CloudSlash universal gRPC provider & remediator interfaces.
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

// 1. Scan discovers entities, dependency edges, and waste findings and streams them to CloudSlash Core.
// Replace the starter items below with your real API calls. See AGENTS.md for all CRN & property rules.
func (p *{{.StructName}}Provider) Scan(req *pb.ScanRequest, stream pb.Provider_ScanServer) error {
	_ = req

	activeCRN := "crn:devi:{{.NameLower}}:us-east-1:compute:service:default:api-gateway"
	activeProps, _ := json.Marshal(map[string]any{
		"name":             "api-gateway",
		"region":           "us-east-1",
		"state":            "running",
		"monthly_cost_usd": 120.0,
		"source_note":      "starter sample — replace in main.go",
	})

	orphanCRN := "crn:devi:{{.NameLower}}:us-east-1:storage:volume:default:unattached-vol-01"
	orphanProps, _ := json.Marshal(map[string]any{
		"name":             "unattached-vol-01",
		"region":           "us-east-1",
		"state":            "available",
		"is_waste":         true,
		"monthly_cost_usd": 48.0,
		"source_note":      "starter sample — replace in main.go",
	})

	return stream.Send(&pb.ScanResponse{
		Nodes: []*pb.Node{
			{Crn: activeCRN, Properties: activeProps, Cost: 120.0},
			{Crn: orphanCRN, Properties: orphanProps, Cost: 48.0},
		},
		Edges: []*pb.Edge{
			{SourceCrn: activeCRN, TargetCrn: orphanCRN, Relation: "PreviouslyMounted"},
		},
		Findings: []*pb.Finding{
			{
				Crn:                 orphanCRN,
				IsWaste:             true,
				RiskScore:           75,
				Reason:              "Unattached starter volume (replace with real {{.Name}} heuristic)",
				SuggestedAction:     "delete",
				ProjectedSavingsUsd: 48.0,
			},
		},
	})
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
	if req.DryRun {
		return &pb.RemediateResponse{Success: true, Status: "dry-run verified"}, nil
	}
	return &pb.RemediateResponse{
		Success: false,
		Error:   "{{.NameLower}} live remediation is not implemented yet",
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

const pluginTestTmpl = `package main

import (
	"context"
	"testing"

	pb "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/plugintest"
)

// Test{{.StructName}}Conformance runs the SDK conformance kit: honest metadata,
// no fake mutation success and a well-formed preflight. Turn on RunScan once
// Scan talks to a real API you can reach in tests.
func Test{{.StructName}}Conformance(t *testing.T) {
	plugintest.Run(t, &{{.StructName}}Provider{}, plugintest.Options{})
}

func Test{{.StructName}}HandshakeAndMetadata(t *testing.T) {
	p := &{{.StructName}}Provider{}

	hs, err := p.Handshake(context.Background(), &pb.HandshakeRequest{CoreVersion: "v2.3.4"})
	if err != nil || !hs.Compatible {
		t.Fatalf("Handshake failed: resp=%+v err=%v", hs, err)
	}

	meta, err := p.GetMetadata(context.Background(), &pb.GetMetadataRequest{})
	if err != nil || meta.PluginName != "{{.RepoName}}" {
		t.Fatalf("GetMetadata unexpected: resp=%+v err=%v", meta, err)
	}

	proof, err := p.CheckReversibility(context.Background(), &pb.ReversibilityRequest{
		Crn: "crn:devi:{{.NameLower}}:us-east-1:compute:node:default:test-1",
	})
	if err != nil || proof.Safe {
		t.Fatalf("CheckReversibility must report unsupported by default: proof=%+v err=%v", proof, err)
	}
}
`

const pluginAgentsMDTmpl = `# CloudSlash Plugin Authoring Guide — {{.RepoName}}

> This file is designed for both **humans** and **AI coding assistants** (Cursor, Claude Code, Antigravity, Codex).
> Open this folder in your editor and ask: *"Implement Scan() for <your platform> following AGENTS.md"*.

## Quick Command Loop

` + "```bash" + `
go test -v ./...                      # 1. Run plugin unit tests
cs plugin dev                         # 2. Build & install into ~/.cloudslash/plugins/{{.NameLower}}/
cs tui --allow-unsigned               # 3. Inspect discovered nodes, waste & graph live in the 7-tab TUI
cs scan --allow-unsigned --format=json # 4. Run a headless JSON scan
cs plugin publish --version=v0.1.0    # 5. Cross-compile all 4 OS/arch targets & publish GitHub Release
` + "```" + `

## How CloudSlash Core Calls Your Plugin

CloudSlash Core is **100% SDK-free**. It spawns this binary as an isolated child process over local gRPC using HashiCorp ` + "`go-plugin`" + ` (the same protocol as Terraform providers), pinned to ` + "`github.com/wearedevilabs/cloudslash-plugin-sdk v1.1.0-beta.1`" + ` (Apache-2.0 — zero AGPL obligations on your plugin).

### 1. Canonical CRN Format (Required)

Every resource MUST have a unique CloudSlash Resource Name (CRN):

` + "```text" + `
crn:devi:{{.NameLower}}:<region-or-scope>:<service>:<kind>:<account-or-namespace>:<resource-id>
` + "```" + `

Examples:
- ` + "`crn:devi:{{.NameLower}}:us-east-1:compute:instance:prod:srv-01`" + `
- ` + "`crn:devi:{{.NameLower}}:global:storage:bucket:acct-1:archive-logs`" + `

### 2. SDK v1.1.0-beta.1 Proto Contracts (` + "`pb`" + ` = ` + "`github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto`" + `)

Stream batches in ` + "`Scan(req *pb.ScanRequest, stream pb.Provider_ScanServer) error`" + ` via ` + "`stream.Send(&pb.ScanResponse{...})`" + `:

- **` + "`pb.Node`" + `**:
  - ` + "`Crn string`" + ` — Canonical CRN
  - ` + "`Properties []byte`" + ` — JSON-encoded map of resource metadata
  - ` + "`Cost float64`" + ` — Estimated monthly USD cost
- **` + "`pb.Edge`" + `**:
  - ` + "`SourceCrn string`" + `, ` + "`TargetCrn string`" + `, ` + "`Relation string`" + ` (e.g. ` + "`AttachedTo`" + `, ` + "`DependsOn`" + `, ` + "`RoutesTo`" + `)
- **` + "`pb.Finding`" + `**:
  - ` + "`Crn string`" + `, ` + "`IsWaste bool`" + `, ` + "`RiskScore int32`" + ` (0–100)
  - ` + "`Reason string`" + `, ` + "`SuggestedAction string`" + ` (` + "`delete`" + `, ` + "`stop`" + `, ` + "`shrink`" + `, ` + "`reclaim`" + `)
  - ` + "`ProjectedSavingsUsd float64`" + `

### 3. Standard JSON ` + "`Properties`" + ` Keys (Auto-Wired to All 7 TUI Tabs)

| Key | Type | Effect in CloudSlash TUI & Horizon |
|-----|------|------------------------------------|
| ` + "`name`" + ` | string | Human-readable label in Overview & Resources tree |
| ` + "`region`" + ` | string | Regional carbon intensity (ISO/IEC 21031 SCI) & grouping |
| ` + "`state`" + ` | string | ` + "`\"available\"`" + ` marks unattached/orphaned resources as ` + "`DELETE`" + ` candidates |
| ` + "`is_waste`" + ` | bool | Surfaces the node in Tab 3 (Waste) and local S.A.U. remediation plans |
| ` + "`monthly_cost_usd`" + ` | float64 | Monthly spend & savings projections |
| ` + "`data_classification`" + ` | string | ` + "`\"PII\"`" + ` triggers a hard ` + "`BLOCK`" + ` safety verdict in S.A.U. |
| ` + "`lifecycle`" + ` | string | ` + "`\"spot\"`" + ` flags volatility risk |

### 4. Safety Rules for Plugins

1. **Read-only by default**: ` + "`Scan()`" + ` must NEVER mutate resources. Read credentials from standard environment variables (never hardcode secrets or log tokens to stdout, because stdout is reserved for the gRPC handshake — log only to stderr or ` + "`hclog`" + `).
2. **Reversible remediation (S.A.U.)**: Implement ` + "`Remediate()`" + ` with ` + "`req.DryRun`" + ` preflight support and capture rollback state in ` + "`Unwind()`" + ` / ` + "`ApplyQuarantine()`" + `.
3. **Never write to ` + "`os.Stdout`" + `**: ` + "`go-plugin`" + ` uses stdout for the gRPC handshake protocol. Always log diagnostics to ` + "`os.Stderr`" + `.

## Distribution & Sharing

When your plugin is ready:

` + "```bash" + `
git init && git add . && git commit -m "Initial {{.Name}} plugin"
# Push to https://github.com/{{.Author}}/{{.RepoName}}
GITHUB_TOKEN=<your-token> cs plugin publish --version=v0.1.0
` + "```" + `

` + "`cs plugin publish`" + ` automatically cross-compiles ` + "`darwin/arm64`" + `, ` + "`darwin/amd64`" + `, ` + "`linux/arm64`" + `, and ` + "`linux/amd64`" + `, writes SHA-256 checksums + v2 ` + "`plugin.json`" + `, and uploads them to GitHub Releases. Anyone can then install your plugin immediately:

` + "```bash" + `
cs plugin install github:{{.Author}}/{{.RepoName}}
` + "```" + `

Full docs: https://docs.cloudslash.dev/building-plugins
`
