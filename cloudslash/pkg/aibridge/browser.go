// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package aibridge

import (
	"fmt"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
)

// MaxChatURLChars caps encoded pre-filled chat URLs to avoid browser/server limits.
const MaxChatURLChars = 7000

// BuildChatURL constructs a pre-filled browser URL for supported AI chat targets.
// For gemini or when the encoded URL exceeds MaxChatURLChars, it returns the bare
// site URL and clipboardFallback=true.
func BuildChatURL(target, prompt string) (chatURL string, clipboardFallback bool, err error) {
	t := strings.ToLower(strings.TrimSpace(target))
	var baseSite, prefix string
	switch t {
	case "chatgpt":
		baseSite = "https://chatgpt.com/"
		prefix = "https://chatgpt.com/?q="
	case "claude":
		baseSite = "https://claude.ai/"
		prefix = "https://claude.ai/new?q="
	case "perplexity":
		baseSite = "https://www.perplexity.ai/"
		prefix = "https://www.perplexity.ai/search?q="
	case "gemini":
		return "https://gemini.google.com/", true, nil
	default:
		return "", false, fmt.Errorf("unsupported chat target %q (expected: chatgpt, claude, gemini, perplexity)", target)
	}

	full := prefix + url.QueryEscape(prompt)
	if len(full) > MaxChatURLChars {
		return baseSite, true, nil
	}
	return full, false, nil
}

// CopyClipboard performs a best-effort copy to the OS clipboard.
// Returns an error on headless Linux when no clipboard utility is available.
func CopyClipboard(text string) error {
	var candidates [][]string
	switch runtime.GOOS {
	case "darwin":
		candidates = [][]string{{"pbcopy"}}
	case "windows":
		candidates = [][]string{{"clip"}}
	default:
		candidates = [][]string{
			{"wl-copy"},
			{"xclip", "-selection", "clipboard"},
			{"xsel", "--clipboard", "--input"},
		}
	}
	for _, argv := range candidates {
		path, err := exec.LookPath(argv[0])
		if err != nil {
			continue
		}
		cmd := exec.Command(path, argv[1:]...)
		cmd.Stdin = strings.NewReader(text)
		if err := cmd.Run(); err == nil {
			return nil
		}
	}
	return fmt.Errorf("no usable clipboard utility found on %s", runtime.GOOS)
}

// ReadClipboard performs a best-effort read from the OS clipboard.
func ReadClipboard() (string, error) {
	var candidates [][]string
	switch runtime.GOOS {
	case "darwin":
		candidates = [][]string{{"pbpaste"}}
	case "windows":
		candidates = [][]string{{"powershell", "-NoProfile", "-Command", "Get-Clipboard"}}
	default:
		candidates = [][]string{
			{"wl-paste", "--no-newline"},
			{"xclip", "-selection", "clipboard", "-o"},
			{"xsel", "--clipboard", "--output"},
		}
	}
	for _, argv := range candidates {
		path, err := exec.LookPath(argv[0])
		if err != nil {
			continue
		}
		out, err := exec.Command(path, argv[1:]...).Output()
		if err == nil {
			return string(out), nil
		}
	}
	return "", fmt.Errorf("no usable clipboard utility found on %s (pass a file path or '-' for stdin)", runtime.GOOS)
}

// OpenBrowser opens targetURL with the OS default browser, degrading gracefully
// on headless Linux without panicking or blocking.
func OpenBrowser(targetURL string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		if _, err := exec.LookPath("open"); err != nil {
			return fmt.Errorf("open command not found")
		}
		cmd = exec.Command("open", targetURL)
	case "windows":
		cmd = exec.Command("cmd", "/c", "start", "", targetURL)
	default:
		if _, err := exec.LookPath("xdg-open"); err != nil {
			return fmt.Errorf("xdg-open not found (headless environment)")
		}
		cmd = exec.Command("xdg-open", targetURL)
	}
	return cmd.Start()
}
