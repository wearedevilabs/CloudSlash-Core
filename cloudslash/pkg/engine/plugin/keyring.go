// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package plugin

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
)

// KeychainServiceName returns the per-plugin OS Keychain namespace so secrets
// for one plugin are strictly isolated from every other plugin.
func KeychainServiceName(pluginName string) string {
	return "cloudslash.plugin." + sanitizePluginKey(pluginName)
}

func sanitizePluginKey(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimPrefix(s, "cloudslash-plugin-")
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func validEnvKey(k string) bool {
	if len(k) < 2 || len(k) > 128 {
		return false
	}
	for i, r := range k {
		isAlpha := (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || r == '_'
		isDigit := r >= '0' && r <= '9'
		if i == 0 && !isAlpha {
			return false
		}
		if !isAlpha && !isDigit {
			return false
		}
	}
	return true
}

// SavePluginSecret stores a credential exclusively in the OS-native encrypted
// keychain (macOS Keychain, Linux Secret Service, or Windows Credential Manager)
// under the plugin's isolated namespace. Secrets are never written to plaintext
// files or passed on process command lines where `ps` could observe them.
func SavePluginSecret(pluginName, envVar, value string) error {
	svc := KeychainServiceName(pluginName)
	if svc == "cloudslash.plugin." {
		return errors.New("invalid plugin name")
	}
	envVar = strings.TrimSpace(envVar)
	if !validEnvKey(envVar) {
		return fmt.Errorf("invalid environment variable name %q", envVar)
	}
	if value == "" {
		return errors.New("secret value cannot be empty")
	}

	switch runtime.GOOS {
	case "darwin":
		// Use `security -i` with stdin and `-X <hex>` so the secret never
		// appears in process argv (`ps`) and handles arbitrary characters safely.
		hexVal := hex.EncodeToString([]byte(value))
		cmd := exec.Command("security", "-i")
		cmd.Stdin = strings.NewReader(fmt.Sprintf("add-generic-password -U -s %s -a %s -X %s\n", svc, envVar, hexVal))
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("macOS Keychain store failed: %v (%s)", err, strings.TrimSpace(stderr.String()))
		}
		return nil

	case "linux":
		if _, err := exec.LookPath("secret-tool"); err != nil {
			return errors.New("Linux Secret Service ('secret-tool' / libsecret) not found; install libsecret-tools or export the env var in CI")
		}
		cmd := exec.Command("secret-tool", "store", "--label", fmt.Sprintf("CloudSlash %s (%s)", pluginName, envVar), "service", svc, "account", envVar)
		cmd.Stdin = strings.NewReader(value)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("Linux Secret Service store failed: %v (%s)", err, strings.TrimSpace(stderr.String()))
		}
		return nil

	default:
		return fmt.Errorf("OS keychain storage is not yet supported on %s; set %s in your environment", runtime.GOOS, envVar)
	}
}

// LoadPluginSecret retrieves a per-plugin secret from the OS encrypted keychain.
// Returns ("", false) cleanly when no secret is stored or keychain is unavailable.
func LoadPluginSecret(pluginName, envVar string) (string, bool) {
	svc := KeychainServiceName(pluginName)
	envVar = strings.TrimSpace(envVar)
	if svc == "cloudslash.plugin." || !validEnvKey(envVar) {
		return "", false
	}

	switch runtime.GOOS {
	case "darwin":
		cmd := exec.Command("security", "find-generic-password", "-s", svc, "-a", envVar, "-w")
		out, err := cmd.Output()
		if err != nil {
			return "", false
		}
		val := strings.TrimRight(string(out), "\r\n")
		if val == "" {
			return "", false
		}
		// macOS `security find-generic-password -w` outputs hex when the stored
		// value contains non-printable bytes; otherwise it outputs raw UTF-8.
		return val, true

	case "linux":
		if _, err := exec.LookPath("secret-tool"); err != nil {
			return "", false
		}
		cmd := exec.Command("secret-tool", "lookup", "service", svc, "account", envVar)
		out, err := cmd.Output()
		if err != nil {
			return "", false
		}
		val := strings.TrimRight(string(out), "\r\n")
		if val == "" {
			return "", false
		}
		return val, true

	default:
		return "", false
	}
}

// DeletePluginSecret removes a per-plugin secret from the OS encrypted keychain.
func DeletePluginSecret(pluginName, envVar string) error {
	svc := KeychainServiceName(pluginName)
	envVar = strings.TrimSpace(envVar)
	if svc == "cloudslash.plugin." || !validEnvKey(envVar) {
		return fmt.Errorf("invalid plugin/key %q/%q", pluginName, envVar)
	}

	switch runtime.GOOS {
	case "darwin":
		cmd := exec.Command("security", "delete-generic-password", "-s", svc, "-a", envVar)
		if err := cmd.Run(); err != nil {
			return nil // Already absent
		}
		return nil

	case "linux":
		if _, err := exec.LookPath("secret-tool"); err != nil {
			return nil
		}
		_ = exec.Command("secret-tool", "clear", "service", svc, "account", envVar).Run()
		return nil

	default:
		return nil
	}
}
