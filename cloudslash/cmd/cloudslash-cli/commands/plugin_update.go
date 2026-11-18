// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"fmt"

	"github.com/DrSkyle/cloudslash/v2/pkg/ops"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
)

func runPluginOutdated(cmd *cobra.Command, args []string) error {
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00FF99"))
	warn := lipgloss.NewStyle().Foreground(lipgloss.Color("#F5A623"))
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#9D8FB0"))

	fmt.Println(title.Render("OUTDATED PLUGINS"))
	fmt.Println()

	installed := ops.ListInstalledV2()
	if len(installed) == 0 {
		fmt.Println(dim.Render("  No manifest-v2 plugins installed."))
		fmt.Println(dim.Render("  (Legacy installs are not update-checked; reinstall via 'plugin install' to track updates.)"))
		return nil
	}

	outdated := ops.Outdated()
	for _, item := range outdated {
		arrow := fmt.Sprintf("%s -> %s", item.Current, item.Latest)
		fmt.Printf("  %-22s %s\n", item.Name, warn.Render(arrow))
		if item.Source != "" {
			fmt.Printf("  %-22s %s\n", "", dim.Render(item.Source))
		}
	}

	if len(outdated) == 0 {
		fmt.Println(dim.Render("  All plugins up to date."))
	}
	return nil
}

func runPluginUpdate(cmd *cobra.Command, args []string) error {
	ok := lipgloss.NewStyle().Foreground(lipgloss.Color("#A8E6CF")).Bold(true)
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#9D8FB0"))
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00FF99"))

	fmt.Println(title.Render("PLUGIN UPDATE"))
	fmt.Println()

	name := ""
	if len(args) == 1 {
		name = args[0]
	}

	results, err := ops.Update(name)
	if err != nil {
		return err
	}

	updated := 0
	for _, r := range results {
		switch {
		case r.Err != nil:
			fmt.Printf("  %-22s update failed: %v\n", r.Name, r.Err)
		case r.Skipped != "":
			fmt.Printf("  %-22s %s\n", r.Name, dim.Render(r.Skipped))
		default:
			fmt.Printf("  %-22s %s\n", r.Name, ok.Render(fmt.Sprintf("%s -> %s", r.From, r.To)))
			updated++
		}
	}

	if updated == 0 {
		fmt.Println(dim.Render("  Nothing to update."))
	}
	return nil
}
