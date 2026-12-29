// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	sdkcrn "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/auth"
	envconfig "github.com/DrSkyle/cloudslash/v2/pkg/config"
	"github.com/DrSkyle/cloudslash/v2/pkg/core"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine"
	engineaudit "github.com/DrSkyle/cloudslash/v2/pkg/engine/audit"
	engineplugin "github.com/DrSkyle/cloudslash/v2/pkg/engine/plugin"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/remediation"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/audit"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/capsule"
	"github.com/DrSkyle/cloudslash/v2/pkg/telemetry"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
)

var (
	remediatePlanID        string
	remediateFile          string
	remediateAPIURL        string
	remediateDryRun        bool
	remediateForce         bool
	remediateAuto              bool
	remediateAllowUnsigned     bool
	remediateRollbackOnFailure bool
)

const remediateDescription = `Review a Horizon-signed core plan or use the legacy local remediation path.

Plans can be fetched from Horizon by ID or loaded from a local JSON file.
Signed core plans are verified against the current organization and can be
reviewed with --dry-run. Their execution is unavailable until plan-level
S.A.U. authorization, compensation, and verification are implemented.

Examples:
  cs remediate --plan-id=plan_abc123
  cs remediate --file=./plan.json --dry-run
  cs remediate --plan-id=plan_abc123 --force`

// RemediateCmd fetches a Horizon remediation plan and runs it locally.
var RemediateCmd = &cobra.Command{
	Use:   "remediate",
	Short: "Execute a Horizon remediation plan locally",
	Long:  remediateDescription,
	RunE:  runRemediate,
}

func init() {
	RemediateCmd.Flags().StringVar(&remediatePlanID, "plan-id", "", "Fetch plan from Horizon by ID")
	RemediateCmd.Flags().StringVar(&remediateFile, "file", "", "Load plan from a local JSON file instead")
	RemediateCmd.Flags().StringVar(&remediateAPIURL, "api-url", envconfig.HorizonAPIURL(), "Horizon API base URL (env: CLOUDSLASH_API_URL)")
	RemediateCmd.Flags().BoolVar(&remediateDryRun, "dry-run", false, "Review plan without executing actions")
	RemediateCmd.Flags().BoolVar(&remediateForce, "force", false, "Skip confirmation prompt")
	RemediateCmd.Flags().BoolVar(&remediateAuto, "auto", false, "Scan, generate a plan from live findings, and execute it")
	RemediateCmd.Flags().BoolVar(&remediateAllowUnsigned, "allow-unsigned", false, "Allow an unsigned local provider plugin (review its source before use)")
	RemediateCmd.Flags().BoolVar(&remediateRollbackOnFailure, "rollback-on-failure", true, "Automatically unwind earlier actions in LIFO order via their S.A.U. state capsules if a later action fails")
}

func runRemediate(cmd *cobra.Command, args []string) error {
	// --auto scans, builds a plan from live waste findings, and executes it.
	if remediateAuto {
		return runAutoRemediate(cmd)
	}

	// Exactly one of --plan-id or --file must be set.
	if remediatePlanID == "" && remediateFile == "" {
		return errors.New("must provide either --plan-id or --file")
	}
	if remediatePlanID != "" && remediateFile != "" {
		return errors.New("--plan-id and --file are mutually exclusive")
	}

	// --- 1. Load the raw plan JSON ---

	var planBytes []byte

	if remediateFile != "" {
		// Load plan from disk.
		file, err := os.Open(remediateFile)
		if err != nil {
			return fmt.Errorf("cannot open plan file: %w", err)
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, (4<<20)+1))
		if err != nil {
			return fmt.Errorf("cannot read plan file: %w", err)
		}
		planBytes = data
	} else {
		// Fetch plan from Horizon; requires a live session.
		tok, err := auth.LoadToken()
		if err != nil {
			return fmt.Errorf("run 'cs login' first: %w", err)
		}

		url := fmt.Sprintf("%s/v1/plans/%s", remediateAPIURL, remediatePlanID)
		req, err := http.NewRequest(http.MethodGet, url, nil)
		if err != nil {
			return fmt.Errorf("building request: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+tok.AccessToken)

		client := &http.Client{Timeout: 15 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			return fmt.Errorf("fetching plan from Horizon: %w", err)
		}
		defer resp.Body.Close()

		switch resp.StatusCode {
		case http.StatusNotFound:
			return errors.New("plan not found; check the plan ID")
		case http.StatusUnauthorized:
			return errors.New("session expired; run 'cs login' again")
		case http.StatusAccepted:
			return errors.New("plan generation is still in progress; retry when it completes")
		}
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("fetching plan: Horizon returned HTTP %d", resp.StatusCode)
		}

		planBytes, err = io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
		if err != nil {
			return fmt.Errorf("reading response: %w", err)
		}
	}

	if len(planBytes) > 4<<20 {
		return errors.New("remediation plan exceeds 4 MiB limit")
	}

	// --- 2. Parse the plan ---
	var signedProbe struct {
		Attestation json.RawMessage `json:"attestation"`
	}
	if err := json.Unmarshal(planBytes, &signedProbe); err == nil && len(signedProbe.Attestation) > 0 {
		return reviewSignedCorePlan(planBytes)
	}

	var plan remediation.Plan
	if err := json.Unmarshal(planBytes, &plan); err != nil {
		return fmt.Errorf("invalid plan JSON: %w", err)
	}
	if remediatePlanID != "" && plan.PlanID != remediatePlanID {
		return fmt.Errorf("fetched plan ID %q does not match requested ID %q", plan.PlanID, remediatePlanID)
	}
	if len(plan.Actions) == 0 {
		return errors.New("remediation plan contains no actions")
	}
	for _, action := range plan.Actions {
		if _, err := sdkcrn.Parse(action.CRN); err != nil {
			return fmt.Errorf("invalid action CRN %q: %w", action.CRN, err)
		}
	}
	if remediatePlanID != "" || plan.Signature != "" {
		pub, err := fetchPlanVerificationKey(remediateAPIURL)
		if err != nil {
			return err
		}
		if err := plan.VerifySignature(pub); err != nil {
			return fmt.Errorf("remediation plan is not trusted: %w", err)
		}
	}
	telemetry.CountPlan()

	// --- 3. Print the summary table ---

	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00FF99"))
	header := lipgloss.NewStyle().Foreground(lipgloss.Color("#9D8FB0"))
	amount := lipgloss.NewStyle().Foreground(lipgloss.Color("#F5A623")).Bold(true)
	delCol := lipgloss.NewStyle().Foreground(lipgloss.Color("#FF6B9D"))
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#9D8FB0"))

	actionStyle := func(a string) string {
		if strings.ToLower(a) == "delete" {
			return delCol.Render(a)
		}
		return a
	}

	fmt.Printf("\n%s  %s\n", title.Render("REMEDIATION PLAN"), plan.PlanID)
	fmt.Printf("Created by: %s  |  %s\n\n", plan.CreatedBy, plan.CreatedAt)

	n := len(plan.Actions)
	fmt.Printf("%s (%d):\n", title.Render("ACTIONS"), n)
	fmt.Printf("  %s  %-38s %-15s %-8s %s\n",
		header.Render("#"),
		header.Render("RESOURCE"),
		header.Render("TYPE"),
		header.Render("ACTION"),
		header.Render("SAVINGS"),
	)

	var totalMonthly float64
	for i, act := range plan.Actions {
		// Truncate long CRNs to keep the table readable.
		crn := act.CRN
		if len(crn) > 38 {
			crn = crn[:35] + "..."
		}
		savStr := fmt.Sprintf("$%.0f/mo", act.EstCostSavingsUSD)
		fmt.Printf("  %d  %-38s %-15s %-8s %s\n",
			i+1,
			crn,
			act.ResourceType,
			actionStyle(act.Action),
			amount.Render(savStr),
		)
		totalMonthly += act.EstCostSavingsUSD
	}

	totalYearly := totalMonthly * 12
	fmt.Printf("\n%s: %s (%s)\n",
		title.Render("TOTAL SAVINGS"),
		amount.Render(fmt.Sprintf("$%.0f/mo", totalMonthly)),
		dim.Render(fmt.Sprintf("$%.0f/yr", totalYearly)),
	)

	// --- 4. Dry-run: validate each action against the provider, no mutation. ---

	if remediateDryRun {
		failures := 0
		for i, act := range plan.Actions {
			success, message, _, err := callActionRemediator(cmd.Context(), act, true)
			if err != nil {
				fmt.Printf("  %d/%d %s %s: ✗ %v\n", i+1, n, act.Action, act.CRN, err)
				failures++
				continue
			}
			if !success {
				fmt.Printf("  %d/%d %s %s: ✗ %s\n", i+1, n, act.Action, act.CRN, message)
				failures++
				continue
			}
			fmt.Printf("  %d/%d %s %s: ✓ ready\n", i+1, n, act.Action, act.CRN)
		}
		if failures > 0 {
			return fmt.Errorf("%d of %d actions failed dry-run validation", failures, n)
		}
		return nil
	}
	for _, act := range plan.Actions {
		ready, reason, _, err := callActionRemediator(cmd.Context(), act, true)
		if err != nil {
			return fmt.Errorf("preflight %s %s: %w", act.Action, act.CRN, err)
		}
		if !ready {
			return fmt.Errorf("preflight %s %s: %s", act.Action, act.CRN, reason)
		}
	}

	// --- 5. Confirmation prompt ---

	if !remediateForce {
		fmt.Print("\nType 'yes' to execute all actions: ")
		scanner := bufio.NewScanner(os.Stdin)
		scanner.Scan()
		if strings.TrimSpace(scanner.Text()) != "yes" {
			fmt.Println("Cancelled.")
			return nil
		}
	}

	// --- 6. Execute each action via the provider plugin remediator ---

	executor := currentUser()

	auditLogger, auditErr := openAuditLogger()
	if auditErr != nil {
		return auditErr
	}
	if auditLogger == nil {
		return errors.New("local audit storage unavailable; no remediation actions executed")
	}
	defer auditLogger.Store().Close()

	capsuleStore, capErr := capsule.OpenDefault()
	if capErr != nil {
		fmt.Printf("  ⚠ S.A.U. capsule store unavailable (%v); continuing with audit ledger only\n", capErr)
	}

	var executedCapsules []capsule.Capsule
	succeeded, failed, auditFailures := 0, 0, 0
	for i, act := range plan.Actions {
		fmt.Printf("Executing action %d/%d: %s %s...\n", i+1, n, act.Action, act.CRN)

		actionKind := audit.ActionQuarantine
		if act.Action == "delete" || act.Action == "terminate" {
			actionKind = audit.ActionPurge
		}
		if _, err := auditLogger.Log(cmd.Context(), actionKind, act.CRN, audit.OutcomeStarted,
			"provider mutation requested", map[string]any{"plan_id": plan.PlanID, "action": act.Action}); err != nil {
			return fmt.Errorf("audit intent failed after %d executed actions; remaining actions were not attempted: %w", succeeded, err)
		}
		success, message, snapshot, err := callActionRemediator(cmd.Context(), act, false)
		if err != nil || !success {
			telemetry.CountRemediation(false)
			failed++
			if err != nil {
				message = err.Error()
			}
			fmt.Printf("  ✗ %s\n", message)
			if _, logErr := auditLogger.Log(context.Background(), actionKind, act.CRN, audit.OutcomeFailed,
				"provider mutation did not report success; inspect resource before retry", map[string]any{"plan_id": plan.PlanID, "action": act.Action}); logErr != nil {
				return fmt.Errorf("provider action failed and audit outcome could not be recorded; no further actions attempted: %w", logErr)
			}
			if remediateRollbackOnFailure && len(executedCapsules) > 0 {
				fmt.Printf("\n  ↺ S.A.U. Saga Rollback triggered: unwinding %d prior action(s) in reverse LIFO order...\n", len(executedCapsules))
				rbErr := executeCapsulesRollback(context.Background(), executedCapsules, capsuleStore, auditLogger, remediateAllowUnsigned, false)
				if rbErr != nil {
					return fmt.Errorf("action %d failed (%s) and automatic rollback had errors: %w", i+1, message, rbErr)
				}
				return fmt.Errorf("action %d failed (%s); all %d prior action(s) were automatically rolled back", i+1, message, len(executedCapsules))
			}
			continue
		}
		telemetry.CountRemediation(true)
		succeeded++

		parsedCRN, _ := sdkcrn.Parse(act.CRN)
		capRecord := capsule.Capsule{
			ID:             capsule.NewID(),
			PlanID:         plan.PlanID,
			Seq:            i + 1,
			CRN:            act.CRN,
			Provider:       strings.ToLower(parsedCRN.Provider),
			Action:         act.Action,
			RollbackAction: capsule.DefaultRollbackVerb(act.Action, snapshot),
			Snapshot:       snapshot,
			Status:         "applied",
			ExecutedBy:     executor,
			ExecutedAt:     time.Now().UTC(),
		}
		if capsuleStore != nil {
			if err := capsuleStore.Save(capRecord); err != nil {
				fmt.Printf("  ⚠ failed to save S.A.U. state capsule: %v\n", err)
			}
		}
		executedCapsules = append(executedCapsules, capRecord)

		meta := map[string]any{
			"plan_id":         plan.PlanID,
			"action":          act.Action,
			"rollback_action": capRecord.RollbackAction,
			"capsule_id":      capRecord.ID,
			"savings_usd":     act.EstCostSavingsUSD,
			"reason":          act.Reason,
		}
		if len(snapshot) > 0 {
			meta["snapshot"] = snapshot
		}
		if _, logErr := auditLogger.Log(context.Background(), actionKind, act.CRN, audit.OutcomeSuccess,
			fmt.Sprintf("plan %s action %s executed by %s", plan.PlanID, act.Action, executor), meta); logErr != nil {
			return fmt.Errorf("action executed but local audit outcome failed; no further actions attempted: %w", logErr)
		}

		if remediatePlanID != "" || plan.Signature != "" {
			if err := postRemediateAudit(remediateAPIURL, plan.PlanID, act, executor); err != nil {
				fmt.Printf("  ⚠ audit post failed: %v\n", err)
				auditFailures++
			}
		}

		ok := lipgloss.NewStyle().Foreground(lipgloss.Color("#A8E6CF")).Bold(true)
		fmt.Printf("%s Executed: %s (capsule: %s)\n", ok.Render("✓"), act.CRN, capRecord.ID)
	}

	// --- 7. Final summary ---

	green := lipgloss.NewStyle().Foreground(lipgloss.Color("#A8E6CF")).Bold(true)
	fmt.Printf("\n%s\n",
		green.Render(fmt.Sprintf(
			"Remediation finished. %d actions executed. See the local audit log for recorded actions.",
			succeeded,
		)),
	)
	if failed > 0 || auditFailures > 0 {
		return fmt.Errorf("%d of %d remediation actions failed; %d audit writes failed", failed, n, auditFailures)
	}
	return nil
}

func reviewSignedCorePlan(raw []byte) error {
	token, err := auth.LoadToken()
	if err != nil || token.OrgID == "" {
		return errors.New("log in to verify the signed plan's organization")
	}
	publicKey, err := fetchPlanVerificationKey(remediateAPIURL)
	if err != nil {
		return err
	}
	plan, err := core.VerifySignedPlan(raw, publicKey, token.OrgID, remediatePlanID, time.Now())
	if err != nil {
		return fmt.Errorf("signed plan verification failed: %w", err)
	}
	fmt.Printf("Verified core plan: %s\n", plan.Digest)
	fmt.Printf("Organization: %s\nSnapshot: %s\nCore: %s\n", plan.OrganizationID, plan.SnapshotDigest, plan.CoreVersion)
	for i, action := range plan.Actions {
		fmt.Printf("%d. %s %s (precondition: %s; rollback: %s)\n", i+1,
			action.Kind, action.CRN, action.Precondition, action.RollbackKind)
	}
	if remediateDryRun {
		fmt.Println("Read-only review complete. No provider preflight or mutation was performed.")
		return nil
	}
	if plan.SchemaVersion == core.ExecutablePlanSchemaVersion {
		return executeSignedV2Plan(context.Background(), raw, publicKey, token.OrgID, remediatePlanID, plan)
	}
	return errors.New("signed core plan execution is unavailable until plan-level S.A.U. and verified compensation are implemented; use --dry-run to review")
}

func callActionRemediator(ctx context.Context, action remediation.Action, dryRun bool) (bool, string, map[string]string, error) {
	return callPluginVerb(ctx, action.CRN, action.Action, map[string]string{}, remediateAllowUnsigned, dryRun)
}

// callPluginVerb is the cloud-agnostic bridge to any installed provider plugin's
// Remediator RPC, passing opaque properties (or a saved S.A.U. State Capsule on
// rollback) and returning the plugin's resulting Snapshot state capsule.
func callPluginVerb(ctx context.Context, crnStr, verb string, props map[string]string, allowUnsigned, dryRun bool) (bool, string, map[string]string, error) {
	callCtx, cancel := context.WithTimeout(ctx, 12*time.Minute)
	defer cancel()
	resource, err := sdkcrn.Parse(crnStr)
	if err != nil {
		return false, "", nil, err
	}
	name := "cloudslash-plugin-" + strings.ToLower(resource.Provider)
	path, err := engineplugin.FindPlugin(name)
	if err != nil {
		return false, "", nil, err
	}
	cfg := engineplugin.DefaultPluginClientConfig()
	cfg.AllowUnsigned = allowUnsigned
	rem, client, err := engineplugin.LoadRemediatorWithConfig(path, cfg)
	if err != nil {
		return false, "", nil, err
	}
	defer client.Kill()
	if props == nil {
		props = map[string]string{}
	}
	response, err := rem.Remediate(callCtx, crnStr, verb, props, dryRun)
	if err != nil {
		return false, "", nil, err
	}
	if response == nil {
		return false, "", nil, errors.New("plugin returned no remediation response")
	}
	return response.Success, response.Error, response.Snapshot, nil
}

func fetchPlanVerificationKey(apiURL string) (ed25519.PublicKey, error) {
	keyHex := strings.TrimSpace(os.Getenv("CLOUDSLASH_PLAN_PUBLIC_KEY"))
	if keyHex == "" {
		base, err := url.Parse(apiURL)
		if err != nil || (base.Scheme != "https" && !(base.Scheme == "http" && (base.Hostname() == "localhost" || base.Hostname() == "127.0.0.1"))) {
			return nil, errors.New("plan signing key must be pinned or fetched from HTTPS (loopback HTTP allowed for development)")
		}
		endpoint := strings.TrimRight(apiURL, "/") + "/v1/keys/signing"
		client := &http.Client{Timeout: 15 * time.Second}
		resp, err := client.Get(endpoint)
		if err != nil {
			return nil, fmt.Errorf("fetch plan signing key: %w", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("fetch plan signing key: HTTP %d", resp.StatusCode)
		}
		var keyResponse struct {
			Algorithm string `json:"algorithm"`
			PublicKey string `json:"public_key"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&keyResponse); err != nil {
			return nil, fmt.Errorf("decode plan signing key: %w", err)
		}
		if keyResponse.Algorithm != "ed25519" {
			return nil, fmt.Errorf("unsupported plan signing algorithm %q", keyResponse.Algorithm)
		}
		keyHex = keyResponse.PublicKey
	}
	raw, err := hex.DecodeString(keyHex)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, errors.New("plan signing key must be a 32-byte hex-encoded Ed25519 public key")
	}
	return ed25519.PublicKey(raw), nil
}

// runAutoRemediate scans, derives a remediation plan from live waste findings,
// and executes it via the SAU executor delegating to provider plugin remediators.
// It is the CI/CD headless path formerly exposed as `cloudslash cleanup`.
func runAutoRemediate(cmd *cobra.Command) error {
	ctx := cmd.Context()

	cfg := config
	cfg.Headless = true
	cfg.JsonLogs = true
	cfg.AllowUnsignedPlugins = remediateAllowUnsigned

	logger := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	e, err := engine.New(ctx, engine.WithConfig(cfg), engine.WithLogger(logger))
	if err != nil {
		return fmt.Errorf("engine initialization failed: %w", err)
	}

	_, g, _, err := e.Run(ctx)
	if err != nil {
		return fmt.Errorf("scan failed: %w", err)
	}

	g.Mu.RLock()
	wasteCount := 0
	for node := range g.GetNodes() {
		if node.IsWaste {
			if !strings.EqualFold(node.CRN.Provider, "aws") {
				g.Mu.RUnlock()
				return fmt.Errorf("--auto cannot execute %s resources yet; create and review a provider-specific plan instead", node.CRN.Provider)
			}
			wasteCount++
		}
	}
	g.Mu.RUnlock()

	if wasteCount == 0 {
		fmt.Println("[AUTO] No unused resources detected. Infrastructure is optimized.")
		return nil
	}
	fmt.Printf("[AUTO] Found %d unused resources. Executing remediation...\n", wasteCount)

	executor := remediation.NewExecutor(g, remediateDryRun)

	pluginPath, err := engineplugin.FindPlugin("cloudslash-plugin-aws")
	if err != nil {
		return fmt.Errorf("locating aws plugin: %w", err)
	}
	pluginConfig := engineplugin.DefaultPluginClientConfig()
	pluginConfig.AllowUnsigned = remediateAllowUnsigned
	remediator, pluginClient, err := engineplugin.LoadRemediatorWithConfig(pluginPath, pluginConfig)
	if err != nil {
		return fmt.Errorf("loading aws remediator: %w", err)
	}
	defer pluginClient.Kill()

	executor.Register("AWS::EC2::Instance", remediation.NewPluginRemediator(remediator, "stop"))
	executor.Register("AWS::EC2::Volume", remediation.NewPluginRemediator(remediator, "delete"))
	executor.Register("AWS::RDS::DBInstance", remediation.NewPluginRemediator(remediator, "stop"))

	results, err := executor.Run(ctx)
	if err != nil {
		fmt.Printf("[AUTO] Execution completed with errors: %v\n", err)
	}

	successCount := 0
	for _, res := range results {
		switch res.Status {
		case "Success":
			successCount++
			telemetry.CountRemediation(true)
			fmt.Printf("[Success] %s (%s)\n", res.ResourceID, res.Type)
			engineaudit.LogAction("REMEDIATED", res.ResourceID, res.Type, 0, "remediate --auto")
		case "Skipped":
			telemetry.CountRemediation(false)
			fmt.Printf("[Skipped] %s: %v\n", res.ResourceID, res.Error)
		default:
			telemetry.CountRemediation(false)
			fmt.Printf("[Failed] %s: %v\n", res.ResourceID, res.Error)
		}
	}

	fmt.Printf("\n[AUTO] Complete. %d resources reported remediated.\n", successCount)
	return err
}

// postRemediateAudit ships an audit event for a remote or signed Horizon plan.
// Unsigned local plans retain their audit records locally.
func postRemediateAudit(apiURL, planID string, act remediation.Action, executor string) error {
	body := map[string]string{
		"crn":         act.CRN,
		"action":      act.Action,
		"executor":    executor,
		"executed_at": time.Now().UTC().Format(time.RFC3339),
		"status":      "executed",
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}

	auditURL := fmt.Sprintf("%s/v1/plans/%s/audit", strings.TrimRight(apiURL, "/"), url.PathEscape(planID))
	req, err := http.NewRequest(http.MethodPost, auditURL, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	// A locally loaded plan may have no session; the caller reports a failed
	// audit post if Horizon requires authentication.
	if tok, err := auth.LoadToken(); err == nil {
		req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("Horizon rejected remediation audit: HTTP %d", resp.StatusCode)
	}
	return nil
}
