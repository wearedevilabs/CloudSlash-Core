// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"encoding/json"
	"fmt"

	"github.com/DrSkyle/cloudslash/v2/pkg/demo"
	"github.com/spf13/cobra"
)

var (
	demoJSON     bool
	demoScenario string
	demoName     string
)

// DemoCmd shows what CloudSlash finds in a fictional account.
var DemoCmd = &cobra.Command{
	Use:   "demo",
	Short: "See what CloudSlash finds in a realistic fake cloud account (no credentials)",
	Long: `Scans a fictional account and prints a ranked list of waste with monthly savings,
what depends on each resource (blast radius) and whether the delete can be undone.
Nothing is read from or changed in any real account.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		path := demoScenario
		if path == "" {
			p, err := demo.FindScenario(demoName)
			if err != nil {
				return err
			}
			path = p
		}
		sc, err := demo.LoadScenario(path)
		if err != nil {
			return err
		}
		r := demo.Analyze(sc)
		if demoJSON {
			b, err := json.MarshalIndent(r, "", "  ")
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), string(b))
			return nil
		}
		fmt.Fprint(cmd.OutOrStdout(), demo.Render(r))
		return nil
	},
}

func init() {
	DemoCmd.Flags().StringVar(&demoScenario, "scenario", "", "Path to a demo scenario JSON file")
	DemoCmd.Flags().StringVar(&demoName, "name", "starter", "Name of a scenario in the registry demos folder")
	DemoCmd.Flags().BoolVar(&demoJSON, "json", false, "Print the report as JSON")
}
