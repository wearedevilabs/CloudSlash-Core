package commands

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPluginScaffoldHasValidGoAndFailsBeforeScanImplementation(t *testing.T) {
	dir := t.TempDir()
	if err := renderPluginTemplate("Demo", dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "main.go")
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.AllErrors)
	if err != nil {
		t.Fatalf("generated plugin is not valid Go: %v", err)
	}
	if file.Name.Name != "main" {
		t.Fatalf("generated package = %q", file.Name.Name)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `return fmt.Errorf("demo scan is not implemented")`) {
		t.Fatal("generated scan must fail explicitly until implemented")
	}
	if !strings.Contains(string(data), `GetMetadata(`) || !strings.Contains(string(data), `Name: "discovery"`) {
		t.Fatal("generated plugin must declare its runtime capabilities")
	}
	if !strings.Contains(string(data), `Unwind(`) || !strings.Contains(string(data), `CheckReversibility(`) || !strings.Contains(string(data), `ApplyQuarantine(`) {
		t.Fatal("generated universal plugin must include Unwind and S.A.U. reversibility hooks")
	}
}

func TestPluginScaffoldHyphenatedNameProducesValidGo(t *testing.T) {
	dir := t.TempDir()
	if err := renderPluginTemplate("Acme-cloud", dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "main.go")
	if _, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.AllErrors); err != nil {
		t.Fatalf("hyphenated plugin generated invalid Go: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "type AcmeCloudProvider struct") {
		t.Fatalf("expected PascalCase struct name AcmeCloudProvider, got:\n%s", string(data))
	}
}

func TestPluginKitStarterGeneratesValidGoTestsAndAgentsGuide(t *testing.T) {
	dir := t.TempDir()
	opts := pluginScaffoldOptions{
		Name:        "Omg",
		StructName:  "Omg",
		NameLower:   "omg",
		RepoName:    "cloudslash-plugin-omg",
		Author:      "DrSkyle",
		Category:    "cloud",
		Description: "Omg provider plugin",
		Starter:     true,
	}
	files, err := renderPluginKitFiles(opts, dir)
	if err != nil {
		t.Fatalf("renderPluginKitFiles failed: %v", err)
	}
	if len(files) != 4 {
		t.Fatalf("expected 4 kit files, got %v", files)
	}
	for _, goFile := range []string{"main.go", "main_test.go"} {
		if _, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, goFile), nil, parser.AllErrors); err != nil {
			t.Fatalf("%s is not valid Go: %v", goFile, err)
		}
	}
	mainBytes, _ := os.ReadFile(filepath.Join(dir, "main.go"))
	if !strings.Contains(string(mainBytes), "stream.Send(&pb.ScanResponse{") || !strings.Contains(string(mainBytes), "crn:devi:omg:") {
		t.Fatalf("starter main.go missing runnable Scan() sample")
	}
	agentsBytes, _ := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if !strings.Contains(string(agentsBytes), "crn:devi:omg:") || !strings.Contains(string(agentsBytes), "ProjectedSavingsUsd") {
		t.Fatalf("AGENTS.md missing CRN / SDK guidance")
	}
}

func TestPluginScaffoldAllLanguagesValidate(t *testing.T) {
	if _, err := normalizePluginLang("invalid"); err == nil {
		t.Fatal("expected error for unsupported --lang")
	}
	if got, err := normalizePluginLang(""); err != nil || got != "go" {
		t.Fatalf("expected empty lang to default to go, got %q err=%v", got, err)
	}

	opts := pluginScaffoldOptions{
		Name:        "Acme",
		StructName:  "Acme",
		NameLower:   "acme",
		RepoName:    "cloudslash-plugin-acme",
		Author:      "example",
		Category:    "cloud",
		Description: "Acme provider plugin",
		Starter:     true,
	}

	// Go
	goDir := t.TempDir()
	if _, err := renderPluginKitFiles(opts, goDir); err != nil {
		t.Fatalf("go scaffold failed: %v", err)
	}
	for _, f := range []string{"main.go", "main_test.go"} {
		if _, err := parser.ParseFile(token.NewFileSet(), filepath.Join(goDir, f), nil, parser.AllErrors); err != nil {
			t.Fatalf("go scaffold %s invalid: %v", f, err)
		}
	}

	// Script languages: python, node, bash — each must pass validatePluginDir with execution enabled.
	for _, tc := range []struct {
		lang   string
		script string
	}{
		{"python", "scan.py"},
		{"node", "scan.js"},
		{"bash", "scan.sh"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			dir := t.TempDir()
			files, err := renderScriptPluginFiles(opts, tc.lang, dir)
			if err != nil {
				t.Fatalf("renderScriptPluginFiles(%s): %v", tc.lang, err)
			}
			if len(files) != 3 {
				t.Fatalf("expected 3 files for %s, got %v", tc.lang, files)
			}
			info, err := os.Stat(filepath.Join(dir, tc.script))
			if err != nil {
				t.Fatalf("missing script %s: %v", tc.script, err)
			}
			if info.Mode()&0o111 == 0 {
				t.Fatalf("expected %s to be executable, mode=%v", tc.script, info.Mode())
			}

			rep := validatePluginDir(context.Background(), dir, pluginValidateOptions{Timeout: 10 * time.Second})
			if !rep.Valid {
				t.Fatalf("scaffolded %s plugin failed validation: errors=%+v warnings=%+v", tc.lang, rep.Errors, rep.Warnings)
			}
			if rep.Kind != "script" || rep.Entrypoint != tc.script || !rep.RanScript || rep.ResourceCount != 1 {
				t.Fatalf("unexpected validation report for %s: %+v", tc.lang, rep)
			}
			if len(rep.Warnings) != 0 {
				t.Fatalf("unexpected warnings for scaffolded %s plugin: %+v", tc.lang, rep.Warnings)
			}
		})
	}
}

func TestSignPayloadEd25519(t *testing.T) {
	seed := bytesRepeat(0x42, ed25519.SeedSize)
	seedHex := hex.EncodeToString(seed)
	payload := []byte("cloudslash-plugin-universalchecksums")

	sigHex, pubHex, err := signPayloadEd25519(seedHex, payload)
	if err != nil {
		t.Fatalf("signPayloadEd25519 failed: %v", err)
	}
	sig, _ := hex.DecodeString(sigHex)
	pub, _ := hex.DecodeString(pubHex)
	if !ed25519.Verify(ed25519.PublicKey(pub), payload, sig) {
		t.Fatal("ed25519 signature verification failed")
	}
}

func bytesRepeat(b byte, n int) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = b
	}
	return out
}

func TestWriteAIPluginFromPaste(t *testing.T) {
	paste := "Sure! Here is your scanner:\n\n" +
		"```cloudslash-plugin manifest.yaml\n" +
		"name: \"cloudslash-plugin-demo\"\n" +
		"version: \"0.1.0\"\n" +
		"description: \"Read-only demo scanner\"\n" +
		"author: \"Test\"\n" +
		"license: \"Apache-2.0\"\n" +
		"provider: \"demo\"\n" +
		"capabilities:\n  - \"discovery\"\n" +
		"```\n\n" +
		"```cloudslash-plugin scan.py\n" +
		"#!/usr/bin/env python3\n" +
		"import json\n" +
		"print(json.dumps({\"provider\":\"demo\",\"account\":\"test\",\"resources\":[{\"id\":\"r-1\",\"type\":\"item\",\"service\":\"core\",\"region\":\"global\",\"cost_monthly\":0}]}))\n" +
		"```\n"

	dir := filepath.Join(t.TempDir(), "cloudslash-plugin-demo")
	written, report, err := writeAIPluginFromPaste(context.Background(), dir, paste, pluginValidateOptions{Timeout: 10 * time.Second})
	if err != nil {
		t.Fatalf("writeAIPluginFromPaste failed: %v", err)
	}
	if len(written) != 2 || written[0] != "manifest.yaml" || written[1] != "scan.py" {
		t.Fatalf("unexpected written files: %v", written)
	}
	info, err := os.Stat(filepath.Join(dir, "scan.py"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&0o111 == 0 {
		t.Fatalf("expected scan.py to be executable, mode=%v", info.Mode())
	}
	if !report.Valid || !report.RanScript || report.ResourceCount != 1 {
		t.Fatalf("expected valid report with 1 resource, got %+v", report)
	}

	// Reject path traversal without creating output directory.
	badDir := filepath.Join(t.TempDir(), "should-not-exist")
	traversal := "```cloudslash-plugin ../escape.py\nprint(1)\n```\n"
	if _, _, err := writeAIPluginFromPaste(context.Background(), badDir, traversal, pluginValidateOptions{SkipRun: true}); err == nil {
		t.Fatal("expected traversal rejection")
	}
	if _, err := os.Stat(badDir); !os.IsNotExist(err) {
		t.Fatal("directory must not be created on rejected paste")
	}

	// Reject disallowed filename.
	disallowed := "```cloudslash-plugin install.sh\necho nope\n```\n"
	if _, _, err := writeAIPluginFromPaste(context.Background(), badDir, disallowed, pluginValidateOptions{SkipRun: true}); err == nil {
		t.Fatal("expected disallowed filename rejection")
	}
}
