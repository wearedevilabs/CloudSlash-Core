// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/aibridge"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/policy"
	"github.com/DrSkyle/cloudslash/v2/pkg/snap"
	"github.com/spf13/cobra"
)

var (
	askMaxChars int
	askOpen     string
	askNoRedact bool
	askContinue string
	askPrintURL bool
	askApply    bool
)

// AskCmd generates a compact, redacted context capsule from the local snapshot
// so users can consult any AI chat (ChatGPT, Claude, Gemini, Perplexity) with
// zero LLM API keys.
var AskCmd = &cobra.Command{
	Use:   "ask <question>",
	Short: "Build a redacted context capsule for any AI chat (zero API keys)",
	Long: `Builds a compact, deterministic, redacted context capsule from your latest
local CloudSlash snapshot (~/.cloudslash/graph.snap).

Sensitive account IDs (including inside ARNs and CRNs), emails, IPv4/IPv6
addresses, and sensitive tag values are replaced with stable pseudonyms
(acct-1, res-1, email-1, ip-1, val-1). The reversible mapping is saved locally
at ~/.cloudslash/ai/capsules/<capsuleID>.json (mode 0600).

No LLM API calls are ever made by CloudSlash. Copy/paste the AI's reply back
into 'cs ai paste' to query, explain, or compile a dry-run reviewable plan.

Examples:
  cs ask "what is my biggest waste?"
  cs ask "propose a safe quarantine plan" --open chatgpt
  cs ask "explain those idle seats" --continue cap_a1b2c3d4e5f6 --open claude
  cs ask "top waste" --print-url --max-chars 5000`,
	Args: cobra.ArbitraryArgs,
	RunE: runAsk,
}

func init() {
	AskCmd.Flags().IntVar(&askMaxChars, "max-chars", aibridge.DefaultMaxChars, "Maximum character budget for the generated capsule prompt")
	AskCmd.Flags().StringVar(&askOpen, "open", "", "Open the prompt in a browser AI chat: chatgpt, claude, gemini, or perplexity")
	AskCmd.Flags().BoolVar(&askNoRedact, "no-redact", false, "Disable pseudonymization (explicit opt-in; sends raw identifiers)")
	AskCmd.Flags().StringVar(&askContinue, "continue", "", "Reuse pseudonyms from an existing capsule ID")
	AskCmd.Flags().BoolVar(&askPrintURL, "print-url", false, "Print the constructed browser chat URL to stderr")
	AskCmd.Flags().BoolVar(&askApply, "apply", false, "Alias for 'cs ai paste' to read and validate an AI response from clipboard")
}

func runAsk(cmd *cobra.Command, args []string) error {
	if askApply && len(args) == 0 {
		return runAIPaste(cmd, nil)
	}
	question := strings.TrimSpace(strings.Join(args, " "))
	if question == "" {
		return fmt.Errorf("missing question: usage 'cs ask \"<question>\"'")
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("resolve home directory: %w", err)
	}
	baseDir := filepath.Join(home, ".cloudslash")

	g, _, err := snap.Load(baseDir)
	if err != nil {
		return fmt.Errorf("load local snapshot: %w", err)
	}
	if g == nil {
		return fmt.Errorf("no local snapshot found in %s — run 'cs scan' first", baseDir)
	}

	var prior *aibridge.Mapping
	if strings.TrimSpace(askContinue) != "" {
		prior, err = aibridge.LoadMapping(baseDir, strings.TrimSpace(askContinue))
		if err != nil {
			return err
		}
	}

	sources, rules, _ := policy.LoadActivePolicies(config.RulesFile)
	var policyFiles []string
	for _, s := range sources {
		policyFiles = append(policyFiles, filepath.Base(s.Path))
	}
	var policyRules []string
	for _, r := range rules {
		if strings.TrimSpace(r.ID) != "" {
			policyRules = append(policyRules, fmt.Sprintf("%s (%s): %s", r.ID, r.Action, r.Description))
		}
	}

	capsule, red, err := aibridge.BuildCapsule(g, aibridge.CapsuleOptions{
		Question:     question,
		MaxChars:     askMaxChars,
		NoRedact:     askNoRedact,
		PriorMapping: prior,
		PolicyFiles:  policyFiles,
		PolicyRules:  policyRules,
	})
	if err != nil {
		return err
	}

	mapPath, err := aibridge.SaveMapping(baseDir, red.Mapping())
	if err != nil {
		return err
	}

	prompt := aibridge.FormatCapsulePrompt(capsule)
	fmt.Println(prompt)

	copied := aibridge.CopyClipboard(prompt) == nil
	if copied {
		fmt.Fprintf(os.Stderr, "\n[cloudslash] capsule %s saved (%s) and copied to clipboard.\n", capsule.CapsuleID, mapPath)
	} else {
		fmt.Fprintf(os.Stderr, "\n[cloudslash] capsule %s saved (%s). Clipboard unavailable — copy the prompt above.\n", capsule.CapsuleID, mapPath)
	}
	if askNoRedact {
		fmt.Fprintln(os.Stderr, "[cloudslash] warning: --no-redact is set; raw identifiers were included in the capsule.")
	}
	if capsule.Truncated {
		fmt.Fprintf(os.Stderr, "[cloudslash] note: capsule truncated to %d/%d findings to fit --max-chars=%d.\n", len(capsule.Findings), capsule.TotalFindings, askMaxChars)
	}

	target := strings.ToLower(strings.TrimSpace(askOpen))
	if target != "" || askPrintURL {
		urlTarget := target
		if urlTarget == "" {
			urlTarget = "chatgpt"
		}
		chatURL, fallback, uErr := aibridge.BuildChatURL(urlTarget, prompt)
		if uErr != nil {
			return uErr
		}
		fmt.Fprintf(os.Stderr, "[cloudslash] URL (%s): %s\n", urlTarget, chatURL)
		if fallback {
			fmt.Fprintf(os.Stderr, "[cloudslash] note: %s uses clipboard fallback (URL too long or unsupported query param) — paste the capsule into the chat.\n", urlTarget)
		}
		if target != "" {
			if bErr := aibridge.OpenBrowser(chatURL); bErr != nil {
				fmt.Fprintf(os.Stderr, "[cloudslash] note: could not open browser automatically (%v) — open the URL above manually.\n", bErr)
			}
		}
	}

	fmt.Fprintf(os.Stderr, "[cloudslash] next: copy the AI's reply and run 'cs ai paste' (or 'cs ai paste -' to read stdin).\n")

	if askApply {
		return runAIPaste(cmd, nil)
	}
	return nil
}
