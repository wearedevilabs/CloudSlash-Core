// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/approval"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/audit"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
)

var approveReason string

// ApprovalCmd groups the remediation approval workflow: list, approve, reject.
var ApprovalCmd = &cobra.Command{
	Use:   "approval",
	Short: "Approve or reject pending remediation requests",
}

// ApproveCmd lets an engineer approve a pending SAU remediation from the terminal.
// Mirrors the Slack button — same effect, different surface.
var ApproveCmd = &cobra.Command{
	Use:   "approve <request-id>",
	Short: "Approve a pending remediation request",
	Long: `Approves a pending SAU remediation that is waiting for human sign-off.

Quorum must still be reached for the remediation to proceed.
A single rejection from anyone cancels the request regardless of how many approved.

Examples:
  cloudslash approve req_a3f72c91
  cloudslash approve req_a3f72c91 --reason "reviewed — safe to delete"`,
	Args: cobra.ExactArgs(1),
	RunE: runApprove,
}

// RejectCmd vetoes a pending remediation. One veto = cancelled, always.
var RejectCmd = &cobra.Command{
	Use:   "reject <request-id>",
	Short: "Reject (veto) a pending remediation request",
	Long: `Rejects a pending SAU remediation. A single rejection cancels the entire
request regardless of how many approvals were already received.

Examples:
  cloudslash reject req_a3f72c91 --reason "this is a production database"`,
	Args: cobra.ExactArgs(1),
	RunE: runReject,
}

// PendingCmd lists all open approval requests so engineers know what needs a decision.
var PendingCmd = &cobra.Command{
	Use:   "list",
	Short: "List all pending remediation approval requests",
	RunE:  runPending,
}

func init() {
	ApproveCmd.Flags().StringVar(&approveReason, "reason", "", "Optional reason to attach to the approval")
	RejectCmd.Flags().StringVar(&approveReason, "reason", "", "Reason for rejection (recommended for audit trail)")

	ApprovalCmd.AddCommand(ApproveCmd)
	ApprovalCmd.AddCommand(RejectCmd)
	ApprovalCmd.AddCommand(PendingCmd)
	rootCmd.AddCommand(ApprovalCmd)
}

func openApprovalStore() (*approval.Store, error) {
	home, _ := os.UserHomeDir()
	return approval.NewStore(filepath.Join(home, ".cloudslash", "approvals"))
}

func runApprove(cmd *cobra.Command, args []string) error {
	reqID := args[0]
	store, err := openApprovalStore()
	if err != nil {
		return fmt.Errorf("cannot open approval store: %w", err)
	}
	defer store.Close()

	req, err := store.Get(reqID)
	if err != nil {
		return fmt.Errorf("request %s not found: %w", reqID, err)
	}

	auditLogger, auditErr := openAuditLogger()
	if auditErr != nil {
		return auditErr
	}
	if auditLogger != nil {
		defer auditLogger.Store().Close()
	}

	token, err := approval.GenerateToken()
	if err != nil {
		return err
	}
	sig := approval.Signature{
		SignerRole: currentUser(),
		Token:      token,
		Decision:   "approved",
		Reason:     approveReason,
	}
	if err := approval.ApplySignature(req, sig); err != nil {
		return fmt.Errorf("vote failed: %w", err)
	}
	if err := store.Save(req); err != nil {
		return err
	}

	if auditLogger != nil {
		_, _ = auditLogger.Log(cmd.Context(), audit.ActionApprove, req.CRN, audit.OutcomeSuccess, approveReason, map[string]any{"request_id": reqID, "signer": sig.SignerRole})
	}

	green := lipgloss.NewStyle().Foreground(lipgloss.Color("#A8E6CF")).Bold(true)
	fmt.Printf("%s Approved %s as %s\n", green.Render("✓"), reqID, sig.SignerRole)
	if approval.IsQuorumMet(req) {
		fmt.Println("  Quorum reached — remediation will proceed.")
	} else {
		pending := len(req.RequiredSigners) - len(req.Signatures)
		fmt.Printf("  Waiting for %d more approval(s).\n", pending)
	}
	return nil
}

func runReject(cmd *cobra.Command, args []string) error {
	reqID := args[0]
	store, err := openApprovalStore()
	if err != nil {
		return fmt.Errorf("cannot open approval store: %w", err)
	}
	defer store.Close()

	req, err := store.Get(reqID)
	if err != nil {
		return fmt.Errorf("request %s not found: %w", reqID, err)
	}

	auditLogger, auditErr := openAuditLogger()
	if auditErr != nil {
		return auditErr
	}
	if auditLogger != nil {
		defer auditLogger.Store().Close()
	}

	token, err := approval.GenerateToken()
	if err != nil {
		return err
	}
	sig := approval.Signature{
		SignerRole: currentUser(),
		Token:      token,
		Decision:   "rejected",
		Reason:     approveReason,
	}
	if err := approval.ApplySignature(req, sig); err != nil {
		return fmt.Errorf("veto failed: %w", err)
	}
	if err := store.Save(req); err != nil {
		return err
	}

	if auditLogger != nil {
		_, _ = auditLogger.Log(cmd.Context(), audit.ActionReject, req.CRN, audit.OutcomeRejected, approveReason, map[string]any{"request_id": reqID, "signer": sig.SignerRole})
	}

	red := lipgloss.NewStyle().Foreground(lipgloss.Color("#FF6B9D")).Bold(true)
	fmt.Printf("%s Rejected %s — remediation cancelled.\n", red.Render("✗"), reqID)
	return nil
}

func runPending(cmd *cobra.Command, args []string) error {
	store, err := openApprovalStore()
	if err != nil {
		return fmt.Errorf("cannot open approval store: %w", err)
	}
	defer store.Close()

	requests, err := store.List()
	if err != nil {
		return err
	}

	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#9D8FB0"))
	gold := lipgloss.NewStyle().Foreground(lipgloss.Color("#FFD166")).Bold(true)
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00FF99"))

	fmt.Println(title.Render("PENDING APPROVALS"))
	fmt.Println()

	pending := 0
	for _, req := range requests {
		if req.Status != approval.StatusPending {
			continue
		}
		pending++
		age := time.Since(req.CreatedAt).Round(time.Minute)
		fmt.Printf("  %s  %s\n", gold.Render(req.ID), dim.Render(fmt.Sprintf("(%s ago)", age)))
		fmt.Printf("    Resource: %s\n", req.CRN)
		fmt.Printf("    Action:   %s\n", req.Action)
		fmt.Printf("    Quorum:   %s  (%d/%d signed)\n",
			req.Quorum, len(req.Signatures), len(req.RequiredSigners))
		fmt.Printf("    Approve:  cloudslash approve %s\n", req.ID)
		fmt.Printf("    Reject:   cloudslash reject %s\n", req.ID)
		fmt.Println()
	}

	if pending == 0 {
		fmt.Println(dim.Render("  No pending approval requests."))
	}
	return nil
}

// openAuditLogger opens the local immutable audit store for CLI commands.
// Returns nil if the store cannot be opened, so commands remain usable offline.
func openAuditLogger() (*audit.Logger, error) {
	store, err := audit.OpenDefault()
	if err != nil {
		return nil, nil //nolint:nilerr
	}
	return audit.NewLogger(store, currentUser()), nil
}

// currentUser resolves the approver identity from env, falling back gracefully.
func currentUser() string {
	for _, env := range []string{"CLOUDSLASH_USER", "GIT_AUTHOR_EMAIL", "USER", "USERNAME"} {
		if v := os.Getenv(env); v != "" {
			return v
		}
	}
	return "unknown"
}

// writeJSON serialises v as indented JSON to path, creating the file if needed.
func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal failed: %w", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	fmt.Printf("✓ Report written to %s\n", path)
	return nil
}
