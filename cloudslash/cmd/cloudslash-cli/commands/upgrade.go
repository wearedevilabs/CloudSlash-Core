// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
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
	Long:  `Checks GitHub Releases for the latest version, verifies SHA-256 checksums, and replaces the current binary (or delegates to Homebrew if installed via brew).`,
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

func releaseRepo() string {
	if r := strings.TrimSpace(os.Getenv("CLOUDSLASH_RELEASE_REPO")); r != "" {
		return r
	}
	return "wearedevilabs/CloudSlash-Core"
}

func platformArchiveName() string {
	osPart := "Linux"
	if runtime.GOOS == "darwin" {
		osPart = "Darwin"
	}
	archPart := runtime.GOARCH
	if archPart == "amd64" {
		archPart = "x86_64"
	}
	return fmt.Sprintf("cloudslash_%s_%s.tar.gz", osPart, archPart)
}

func runUpgrade(cmd *cobra.Command, args []string) error {
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#6E9BFF"))
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#7B879A"))
	val := lipgloss.NewStyle().Foreground(lipgloss.Color("#FBBF24")).Bold(true)
	ok := lipgloss.NewStyle().Foreground(lipgloss.Color("#34D399")).Bold(true)

	fmt.Println(title.Render("CLOUDSLASH UPGRADE"))
	fmt.Printf("  %-18s %s\n", "Current version", val.Render(version.Current))

	// Detect Homebrew installation and delegate cleanly.
	if execPath, err := os.Executable(); err == nil {
		resolved, _ := filepath.EvalSymlinks(execPath)
		if strings.Contains(resolved, "/Cellar/cloudslash/") || strings.Contains(resolved, "/homebrew/Cellar/cloudslash/") {
			if !upgradeCheck {
				fmt.Println(dim.Render("  Homebrew installation detected — running 'brew upgrade wearedevilabs/tap/cloudslash'..."))
				brewCmd := exec.CommandContext(cmd.Context(), "brew", "upgrade", "wearedevilabs/tap/cloudslash")
				brewCmd.Stdout = os.Stdout
				brewCmd.Stderr = os.Stderr
				return brewCmd.Run()
			}
		}
	}

	repo := releaseRepo()
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Get("https://api.github.com/repos/" + repo + "/releases/latest")
	if err != nil {
		return fmt.Errorf("failed to check for updates: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub API returned HTTP %d for %s", resp.StatusCode, repo)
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

	if release.Body != "" {
		fmt.Println()
		fmt.Println(dim.Render("  Changelog:"))
		lines := strings.Split(release.Body, "\n")
		for i, line := range lines {
			if i >= 8 {
				fmt.Printf("  %s\n", dim.Render("..."))
				break
			}
			fmt.Printf("  %s\n", dim.Render(line))
		}
	}

	if upgradeCheck {
		fmt.Println()
		fmt.Println(dim.Render("  Run 'cs upgrade' (or 'brew upgrade wearedevilabs/tap/cloudslash') to install."))
		return nil
	}

	wantArchive := platformArchiveName()
	var archiveURL, checksumURL string
	for _, asset := range release.Assets {
		if asset.Name == wantArchive {
			archiveURL = asset.BrowserDownloadURL
		}
		if asset.Name == "checksums.txt" {
			checksumURL = asset.BrowserDownloadURL
		}
	}
	if archiveURL == "" {
		return fmt.Errorf("no pre-built archive %s found in release %s", wantArchive, release.TagName)
	}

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

	fmt.Printf("  Downloading %s...\n", wantArchive)
	dlResp, err := client.Get(archiveURL)
	if err != nil {
		return fmt.Errorf("download failed: %w", err)
	}
	defer dlResp.Body.Close()
	if dlResp.StatusCode != http.StatusOK {
		return fmt.Errorf("download returned HTTP %d", dlResp.StatusCode)
	}
	archiveBytes, err := io.ReadAll(dlResp.Body)
	if err != nil {
		return fmt.Errorf("read archive: %w", err)
	}

	// Verify SHA-256 against checksums.txt if published.
	if checksumURL != "" {
		csResp, err := client.Get(checksumURL)
		if err == nil && csResp.StatusCode == http.StatusOK {
			csBody, _ := io.ReadAll(csResp.Body)
			csResp.Body.Close()
			var expected string
			for _, line := range strings.Split(string(csBody), "\n") {
				fields := strings.Fields(line)
				if len(fields) >= 2 && fields[1] == wantArchive {
					expected = strings.ToLower(fields[0])
					break
				}
			}
			if expected != "" {
				sum := sha256.Sum256(archiveBytes)
				got := hex.EncodeToString(sum[:])
				if got != expected {
					return fmt.Errorf("SHA-256 mismatch for %s: expected %s, got %s", wantArchive, expected, got)
				}
				fmt.Println(ok.Render("  SHA-256 verified."))
			}
		} else if csResp != nil {
			csResp.Body.Close()
		}
	}

	// Extract the `cloudslash` binary from the .tar.gz archive.
	binBytes, err := extractBinaryFromTarGz(archiveBytes, "cloudslash")
	if err != nil {
		return fmt.Errorf("extract archive: %w", err)
	}

	execPath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("cannot determine binary location: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(execPath); err == nil {
		execPath = resolved
	}

	tmpPath := execPath + ".new"
	if err := os.WriteFile(tmpPath, binBytes, 0o755); err != nil {
		return fmt.Errorf("cannot write new binary: %w", err)
	}
	if err := os.Rename(tmpPath, execPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("failed to replace binary: %w", err)
	}

	fmt.Println(ok.Render(fmt.Sprintf("  Upgraded to %s", release.TagName)))
	return nil
}

func extractBinaryFromTarGz(data []byte, targetName string) ([]byte, error) {
	gzr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer gzr.Close()
	tr := tar.NewReader(gzr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if filepath.Base(hdr.Name) == targetName && hdr.Typeflag == tar.TypeReg {
			return io.ReadAll(tr)
		}
	}
	return nil, fmt.Errorf("binary %q not found in archive", targetName)
}
