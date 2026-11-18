// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/version"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
)

var (
	upgradeCheck bool
	upgradeForce bool
)

var UpgradeCmd = &cobra.Command{
	Use:   "upgrade",
	Short: "Check for and install CloudSlash updates",
	Long:  `Checks GitHub Releases for the latest version and offers to download and replace the current binary.`,
	RunE:  runUpgrade,
}

func init() {
	UpgradeCmd.Flags().BoolVar(&upgradeCheck, "check", false, "Only check for updates, don't install")
	UpgradeCmd.Flags().BoolVar(&upgradeForce, "force", false, "Skip confirmation prompt (for CI)")
}

type githubRelease struct {
	TagName string `json:"tag_name"`
	Name    string `json:"name"`
	Body    string `json:"body"`
	Assets  []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

func runUpgrade(cmd *cobra.Command, args []string) error {
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00FF99"))
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#9D8FB0"))
	val := lipgloss.NewStyle().Foreground(lipgloss.Color("#F5A623")).Bold(true)
	ok := lipgloss.NewStyle().Foreground(lipgloss.Color("#A8E6CF")).Bold(true)

	fmt.Println(title.Render("CLOUDSLASH UPGRADE"))
	fmt.Printf("  %-18s %s\n", "Current version", val.Render(version.Current))

	// Fetch latest release from GitHub.
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get("https://api.github.com/repos/wearedevilabs/CloudSlash-Core/releases/latest")
	if err != nil {
		return fmt.Errorf("failed to check for updates: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub API returned HTTP %d", resp.StatusCode)
	}

	var release githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return fmt.Errorf("failed to parse release info: %w", err)
	}

	latest := strings.TrimPrefix(release.TagName, "v")
	current := strings.TrimPrefix(version.Current, "v")

	fmt.Printf("  %-18s %s\n", "Latest version", val.Render(release.TagName))

	if latest == current {
		fmt.Println()
		fmt.Println(ok.Render("  Already up to date."))
		return nil
	}

	// Show changelog preview.
	if release.Body != "" {
		fmt.Println()
		fmt.Println(dim.Render("  Changelog:"))
		lines := strings.Split(release.Body, "\n")
		limit := 8
		if len(lines) < limit {
			limit = len(lines)
		}
		for _, line := range lines[:limit] {
			fmt.Printf("  %s\n", dim.Render(line))
		}
		if len(lines) > 8 {
			fmt.Printf("  %s\n", dim.Render("..."))
		}
	}

	if upgradeCheck {
		fmt.Println()
		fmt.Println(dim.Render("  Use 'cs upgrade' (without --check) to install."))
		return nil
	}

	// Find the binary for this platform.
	targetAsset := fmt.Sprintf("cloudslash-%s-%s", runtime.GOOS, runtime.GOARCH)
	var downloadURL string
	for _, asset := range release.Assets {
		if strings.Contains(asset.Name, targetAsset) {
			downloadURL = asset.BrowserDownloadURL
			break
		}
	}

	if downloadURL == "" {
		fmt.Println()
		fmt.Println(dim.Render(fmt.Sprintf("  No pre-built binary found for %s-%s.", runtime.GOOS, runtime.GOARCH)))
		fmt.Println(dim.Render("  Build from source: go install github.com/DrSkyle/cloudslash/v2/cmd/cloudslash-cli@latest"))
		return nil
	}

	// Confirmation prompt.
	if !upgradeForce {
		fmt.Println()
		fmt.Printf("  Upgrade to %s? [Y/n]: ", release.TagName)
		reader := bufio.NewReader(os.Stdin)
		input, _ := reader.ReadString('\n')
		input = strings.TrimSpace(strings.ToLower(input))
		if input == "n" || input == "no" {
			fmt.Println(dim.Render("  Cancelled."))
			return nil
		}
	}

	fmt.Printf("  Downloading %s...\n", targetAsset)

	// Download the binary.
	dlResp, err := client.Get(downloadURL)
	if err != nil {
		return fmt.Errorf("download failed: %w", err)
	}
	defer dlResp.Body.Close()

	if dlResp.StatusCode != http.StatusOK {
		return fmt.Errorf("download returned HTTP %d", dlResp.StatusCode)
	}

	// Get current binary path for atomic swap.
	execPath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("cannot determine binary location: %w", err)
	}

	// Write to temp file, then rename (atomic swap).
	tmpPath := execPath + ".new"
	tmpFile, err := os.Create(tmpPath)
	if err != nil {
		return fmt.Errorf("cannot create temp file: %w", err)
	}

	buf := make([]byte, 32*1024)
	for {
		n, readErr := dlResp.Body.Read(buf)
		if n > 0 {
			tmpFile.Write(buf[:n])
		}
		if readErr != nil {
			break
		}
	}
	tmpFile.Close()

	// Mark executable.
	if err := os.Chmod(tmpPath, 0755); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("chmod failed: %w", err)
	}

	// Atomic rename.
	if err := os.Rename(tmpPath, execPath); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("failed to replace binary: %w", err)
	}

	fmt.Println(ok.Render(fmt.Sprintf("  Upgraded to %s", release.TagName)))
	return nil
}
