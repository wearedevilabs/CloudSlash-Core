// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package aibridge

import (
	"errors"
	"fmt"
	"path"
	"strings"
)

// AllowedPluginFiles is the strict allowlist of filenames accepted by
// `cs plugin create <name> --from-paste`.
var AllowedPluginFiles = map[string]bool{
	"scan.py":       true,
	"scan.sh":       true,
	"scan.js":       true,
	"manifest.yaml": true,
	"README.md":     true,
}

// IsScriptPluginFile reports whether filename should be chmod +x on write.
func IsScriptPluginFile(filename string) bool {
	return filename == "scan.py" || filename == "scan.sh" || filename == "scan.js"
}

// Matches:
//   ```cloudslash-plugin filename=scan.py
//   ...
//   ```
// or
//   ```cloudslash-plugin scan.py
//   ...
//   ```
// or header on first line inside block: `file: scan.py` / `# file: scan.py`
// ExtractPluginBlocks parses ```cloudslash-plugin fenced blocks and strictly
// enforces AllowedPluginFiles (rejecting path traversal, subdirectories, and
// unexpected filenames).
func ExtractPluginBlocks(raw string) (map[string]string, error) {
	blocks := extractFencedBlocks(raw, "cloudslash-plugin")
	if len(blocks) == 0 {
		return nil, errors.New("no ```cloudslash-plugin fenced blocks found in input")
	}

	files := make(map[string]string, len(blocks))
	for i, blk := range blocks {
		filename, trimmedBody, err := parsePluginBlockHeader(blk.header, blk.body)
		if err != nil {
			return nil, fmt.Errorf("block %d: %w", i+1, err)
		}
		if err := validatePluginFilename(filename); err != nil {
			return nil, fmt.Errorf("block %d: %w", i+1, err)
		}
		if _, dup := files[filename]; dup {
			return nil, fmt.Errorf("duplicate ```cloudslash-plugin block for %q", filename)
		}
		files[filename] = trimmedBody + "\n"
	}
	return files, nil
}

func parsePluginBlockHeader(header, body string) (filename, content string, err error) {
	content = body
	if header != "" {
		h := header
		for _, prefix := range []string{"file=", "filename=", "path=", "name="} {
			if strings.HasPrefix(strings.ToLower(h), prefix) {
				h = strings.TrimSpace(h[len(prefix):])
				break
			}
		}
		h = strings.Trim(h, `"'`)
		if h != "" {
			return h, content, nil
		}
	}

	// Fallback: check first line inside block for `filename: <name>` or `file: <name>`.
	lines := strings.SplitN(body, "\n", 2)
	if len(lines) > 0 {
		first := strings.TrimSpace(lines[0])
		first = strings.TrimLeft(first, "#/")
		first = strings.TrimSpace(first)
		for _, prefix := range []string{"file:", "filename:", "file=", "filename="} {
			if strings.HasPrefix(strings.ToLower(first), prefix) {
				cand := strings.Trim(strings.TrimSpace(first[len(prefix):]), `"'`)
				if len(lines) == 2 {
					content = lines[1]
				} else {
					content = ""
				}
				return cand, content, nil
			}
		}
	}
	return "", "", errors.New("missing filename header (expected ```cloudslash-plugin <filename>)")
}

func validatePluginFilename(name string) error {
	if name == "" {
		return errors.New("empty filename")
	}
	if strings.Contains(name, "..") {
		return fmt.Errorf("path traversal rejected in filename %q", name)
	}
	if strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("subdirectories and path separators rejected in filename %q", name)
	}
	if path.Base(name) != name {
		return fmt.Errorf("unsafe filename %q", name)
	}
	if !AllowedPluginFiles[name] {
		return fmt.Errorf("filename %q is not allowed (allowed: scan.py, scan.sh, scan.js, manifest.yaml, README.md)", name)
	}
	return nil
}

// BuildPluginPromptCapsule returns a compact prompt instructing any AI chat to
// generate a read-only CloudSlash script plugin using ```cloudslash-plugin blocks.
func BuildPluginPromptCapsule(name, description, lang string, maxChars int) string {
	scriptFile := "scan.py"
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "node", "js":
		scriptFile = "scan.js"
	case "bash", "sh":
		scriptFile = "scan.sh"
	}

	var b strings.Builder
	b.WriteString("Build a read-only CloudSlash script plugin using ONLY standard library dependencies.\n\n")
	fmt.Fprintf(&b, "Plugin name: cloudslash-plugin-%s\n", name)
	fmt.Fprintf(&b, "Provider: %s\n", name)
	fmt.Fprintf(&b, "Preferred entrypoint: %s\n", scriptFile)
	fmt.Fprintf(&b, "System to scan: %s\n\n", description)

	b.WriteString("Contract (runtime/script):\n")
	b.WriteString("- Config arrives as CLOUDSLASH_<UPPERCASE_KEY> environment variables.\n")
	b.WriteString("- Write diagnostics ONLY to stderr. Exit 0 on success.\n")
	b.WriteString("- Print EXACTLY ONE JSON object to stdout:\n")
	b.WriteString(`  {"provider":"` + name + `","account":"stable-id","resources":[{"id":"res-1","type":"instance","service":"compute","region":"us-east-1","cost_monthly":0,"tags":{"env":"prod"},"properties":{"status":"stopped"}}]}` + "\n")
	b.WriteString("- Every resource requires non-empty `id` and `type`. Set `cost_monthly: 0` when pricing is not backed by real API data (never fabricate costs).\n")
	b.WriteString("- Support offline fixture mode via CLOUDSLASH_FIXTURE_PATH when practical.\n")
	b.WriteString("- Strictly read-only: never mutate external resources.\n\n")

	b.WriteString("Output format:\n")
	b.WriteString("Return ONLY fenced ```cloudslash-plugin <filename> blocks. Allowed filenames ONLY: scan.py, scan.sh, scan.js, manifest.yaml, README.md.\n")
	b.WriteString("No subdirectories, no extra files.\n\n")

	b.WriteString("Minimal example:\n")
	b.WriteString("```cloudslash-plugin manifest.yaml\n")
	fmt.Fprintf(&b, "name: \"cloudslash-plugin-%s\"\n", name)
	b.WriteString("version: \"0.1.0\"\n")
	fmt.Fprintf(&b, "description: \"Read-only %s scanner\"\n", name)
	b.WriteString("author: \"Your Name\"\n")
	b.WriteString("license: \"Apache-2.0\"\n")
	fmt.Fprintf(&b, "provider: %q\n", name)
	b.WriteString("capabilities:\n  - \"discovery\"\n")
	b.WriteString("```\n\n")
	b.WriteString("```cloudslash-plugin scan.py\n")
	b.WriteString("#!/usr/bin/env python3\nimport json, os\nprint(json.dumps({\"provider\": \"" + name + "\", \"account\": os.environ.get(\"CLOUDSLASH_ACCOUNT\", \"local\"), \"resources\": [{\"id\": \"example-1\", \"type\": \"resource\", \"service\": \"core\", \"region\": \"global\", \"cost_monthly\": 0, \"tags\": {}, \"properties\": {}}]}))\n")
	b.WriteString("```")

	out := b.String()
	if maxChars > 0 && len(out) > maxChars {
		return out[:maxChars]
	}
	return out
}
