// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
)

var (
	uninstallForce bool
	uninstallKeep  bool
)

var UninstallCmd = &cobra.Command{
	Use:   "uninstall",
	Short: "Remove CloudSlash from this system",
	Long: `Removes the CloudSlash data directory (~/.cloudslash) and
optionally removes the binary from PATH.

Use --keep-config to preserve your config.yaml and Slashfile.
Use --force to skip the confirmation prompt.`,
	RunE: runUninstall,
}

func init() {
	UninstallCmd.Flags().BoolVar(&uninstallForce, "force", false, "Skip confirmation prompt")
	UninstallCmd.Flags().BoolVar(&uninstallKeep, "keep-config", false, "Preserve config.yaml and .cloudslash.yaml")
}

func runUninstall(cmd *cobra.Command, args []string) error {
	home, _ := os.UserHomeDir()
	csDir := filepath.Join(home, ".cloudslash")

	warn := lipgloss.NewStyle().Foreground(lipgloss.Color("#F5A623")).Bold(true)
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#555555"))

	fmt.Println()
	fmt.Println(warn.Render("  CloudSlash Uninstall"))
	fmt.Println()

	// Show what will be removed.
	fmt.Println("  The following will be removed:")
	fmt.Println()

	items := []struct {
		path string
		desc string
		skip bool
	}{
		{filepath.Join(csDir, "graph"), "Graph database (BadgerDB)", false},
		{filepath.Join(csDir, "plugins"), "Installed plugins", false},
		{filepath.Join(csDir, "policies"), "Policy packs", false},
		{filepath.Join(csDir, "snapshots"), "Infrastructure snapshots", false},
		{filepath.Join(csDir, "history"), "s.a.u remediation history", false},
		{filepath.Join(csDir, "config.yaml"), "Configuration", uninstallKeep},
	}

	for _, item := range items {
		if item.skip {
			fmt.Printf("    %s %s\n", dim.Render("[keep]"), item.desc)
			continue
		}
		if _, err := os.Stat(item.path); err == nil {
			fmt.Printf("    %s %s\n", warn.Render("[remove]"), item.desc)
		}
	}

	// Check for CWD Slashfile.
	cwd, _ := os.Getwd()
	slashfilePath := filepath.Join(cwd, ".cloudslash.yaml")
	if _, err := os.Stat(slashfilePath); err == nil {
		if uninstallKeep {
			fmt.Printf("    %s Project Slashfile (.cloudslash.yaml)\n", dim.Render("[keep]"))
		} else {
			fmt.Printf("    %s Project Slashfile (.cloudslash.yaml)\n", warn.Render("[remove]"))
		}
	}

	fmt.Println()

	// Confirm unless --force.
	if !uninstallForce {
		fmt.Print("  Are you sure? This cannot be undone. [y/N]: ")
		reader := bufio.NewReader(os.Stdin)
		resp, _ := reader.ReadString('\n')
		if strings.TrimSpace(strings.ToLower(resp)) != "y" {
			fmt.Println("  Cancelled.")
			return nil
		}
		fmt.Println()
	}

	// 1. Remove data directories.
	for _, item := range items {
		if item.skip {
			continue
		}
		if _, err := os.Stat(item.path); err == nil {
			fmt.Printf("  Removing %s... ", item.desc)
			if err := os.RemoveAll(item.path); err != nil {
				fmt.Printf("failed (%v)\n", err)
			} else {
				fmt.Println("done")
			}
		}
	}

	// 2. Remove Slashfile if requested.
	if !uninstallKeep {
		if _, err := os.Stat(slashfilePath); err == nil {
			fmt.Print("  Removing .cloudslash.yaml... ")
			if err := os.Remove(slashfilePath); err != nil {
				fmt.Printf("failed (%v)\n", err)
			} else {
				fmt.Println("done")
			}
		}
	}

	// 3. Remove empty ~/.cloudslash dir if nothing left.
	entries, _ := os.ReadDir(csDir)
	if len(entries) == 0 {
		os.Remove(csDir)
	}

	fmt.Println()
	fmt.Println("  CloudSlash has been removed.")
	fmt.Println()

	// Find the binary location.
	binPath, _ := os.Executable()
	if binPath != "" {
		fmt.Printf("  To remove the binary:  rm %s\n", binPath)

		// Check for cs symlink next to it.
		dir := filepath.Dir(binPath)
		csLink := filepath.Join(dir, "cs")
		if target, err := os.Readlink(csLink); err == nil {
			if filepath.Base(target) == "cloudslash" || target == binPath {
				fmt.Printf("  To remove the alias:   rm %s\n", csLink)
			}
		}
	}
	fmt.Println()

	return nil
}
