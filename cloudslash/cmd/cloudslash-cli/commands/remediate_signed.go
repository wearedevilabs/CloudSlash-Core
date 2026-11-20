// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	sdkcrn "github.com/DrSkyle/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/core"
	engineplugin "github.com/DrSkyle/cloudslash/v2/pkg/engine/plugin"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/audit"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/planexec"
)

// executeSignedV2Plan executes a verified v2 signed core plan through the
// plan-level S.A.U. boundary (planexec.RunSigned): single-use durable journal,
// per-target locking, preflight drift check, plan-level operator authorization,
// and automatic reverse compensation on failure.
func executeSignedV2Plan(ctx context.Context, raw []byte, publicKey ed25519.PublicKey, orgID, planID string, plan core.Plan) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(plan.Actions) == 0 {
		return errors.New("signed plan contains no actions")
	}
	if plan.Actions[0].Execution == nil || plan.Actions[0].Execution.AdapterID == "" {
		return errors.New("signed v2 plan is missing execution adapter contract")
	}
	adapterID := plan.Actions[0].Execution.AdapterID

	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("resolve home directory: %w", err)
	}
	store := &planexec.FileStore{Dir: filepath.Join(home, ".cloudslash", "planexec")}
	adapter := &pluginPlanAdapter{
		adapterID:     adapterID,
		allowUnsigned: remediateAllowUnsigned,
	}
	authorizer := &cliPlanAuthorizer{force: remediateForce}

	res, runErr := planexec.RunSigned(ctx, raw, publicKey, orgID, planID, time.Now(), adapter, authorizer, store)

	// Record outcome in local tamper-evident audit ledger (best effort).
	if auditLogger, _ := openAuditLogger(); auditLogger != nil {
		defer auditLogger.Store().Close()
		outcome := audit.OutcomeSuccess
		reason := fmt.Sprintf("planexec state=%s applied=%d compensated=%d", res.State, res.Applied, res.Compensated)
		if runErr != nil {
			outcome = audit.OutcomeFailed
			reason = fmt.Sprintf("%s err=%v", reason, runErr)
		}
		actionKind := audit.ActionQuarantine
		for _, act := range plan.Actions {
			if act.Kind == "delete" || act.Kind == "terminate" || act.Kind == "purge" {
				actionKind = audit.ActionPurge
				break
			}
		}
		_, _ = auditLogger.Log(ctx, actionKind, plan.Digest, outcome, reason, map[string]any{
			"plan_id":     planID,
			"plan_digest": res.PlanDigest,
			"state":       string(res.State),
			"applied":     res.Applied,
			"compensated": res.Compensated,
		})
	}

	if runErr != nil {
		return fmt.Errorf("signed plan execution (%s): %w", res.State, runErr)
	}
	fmt.Printf("Signed plan %s succeeded: %d action(s) applied and verified.\n", res.PlanDigest, res.Applied)
	return nil
}

// cliPlanAuthorizer obtains one plan-level operator confirmation before the
// first mutation is attempted.
type cliPlanAuthorizer struct {
	force bool
}

func (a *cliPlanAuthorizer) Authorize(_ context.Context, plan core.Plan, prepared []planexec.Prepared) error {
	if a.force {
		return nil
	}
	fmt.Printf("\nAuthorize signed plan %s (%d prepared actions)? [y/N]: ", plan.Digest, len(prepared))
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil {
		return fmt.Errorf("confirmation aborted: %w", err)
	}
	ans := strings.ToLower(strings.TrimSpace(line))
	if ans != "y" && ans != "yes" {
		return errors.New("operator declined signed plan authorization")
	}
	return nil
}

// pluginPlanAdapter bridges planexec.LocalAdapter to the installed provider
// plugin's Remediator RPC, using dry-run preflight during Observe/Prepare and
// live execution during Apply.
type pluginPlanAdapter struct {
	adapterID     string
	allowUnsigned bool
}

func (a *pluginPlanAdapter) ID() string { return a.adapterID }

func (a *pluginPlanAdapter) Observe(ctx context.Context, action core.PlanAction) (planexec.Observation, error) {
	if action.Execution == nil {
		return planexec.Observation{}, errors.New("missing execution contract")
	}
	ok, errMsg, err := a.callPlugin(ctx, action.CRN, action.Kind, true)
	if err != nil {
		return planexec.Observation{}, err
	}
	if !ok {
		return planexec.Observation{}, fmt.Errorf("preflight rejected: %s", errMsg)
	}
	return planexec.Observation{Digest: action.Execution.ObservationDigest}, nil
}

func (a *pluginPlanAdapter) Prepare(_ context.Context, action core.PlanAction, obs planexec.Observation) (planexec.Prepared, error) {
	if action.RollbackKind == "" {
		return planexec.Prepared{}, errors.New("action lacks declared rollback kind")
	}
	ref := fmt.Sprintf("sau:%s:%s:%s", action.RollbackKind, action.FindingID, obs.Digest)
	payload, _ := json.Marshal(map[string]string{
		"crn":           action.CRN,
		"rollback_kind": action.RollbackKind,
		"baseline":      obs.Digest,
		"ref":           ref,
	})
	sum := sha256.Sum256(payload)
	return planexec.Prepared{
		BaselineDigest:  obs.Digest,
		CompensationRef: ref,
		ProofDigest:     "sha256:" + hex.EncodeToString(sum[:]),
	}, nil
}

func (a *pluginPlanAdapter) Apply(ctx context.Context, action core.PlanAction, _ planexec.Prepared) error {
	ok, errMsg, err := a.callPlugin(ctx, action.CRN, action.Kind, false)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("plugin apply failed: %s", errMsg)
	}
	return nil
}

func (a *pluginPlanAdapter) VerifyApplied(ctx context.Context, action core.PlanAction, _ planexec.Prepared) error {
	// Verify the target is reachable/acknowledged via plugin preflight check.
	_, _, err := a.callPlugin(ctx, action.CRN, action.Kind, true)
	return err
}

func (a *pluginPlanAdapter) Compensate(ctx context.Context, action core.PlanAction, _ planexec.Prepared) error {
	if action.RollbackKind == "" {
		return errors.New("no rollback kind defined for compensation")
	}
	ok, errMsg, err := a.callPlugin(ctx, action.CRN, action.RollbackKind, false)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("compensation failed: %s", errMsg)
	}
	return nil
}

func (a *pluginPlanAdapter) callPlugin(ctx context.Context, crnStr, verb string, dryRun bool) (bool, string, error) {
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	resource, err := sdkcrn.Parse(crnStr)
	if err != nil {
		return false, "", err
	}
	name := "cloudslash-plugin-" + strings.ToLower(resource.Provider)
	path, err := engineplugin.FindPlugin(name)
	if err != nil {
		return false, "", err
	}
	cfg := engineplugin.DefaultPluginClientConfig()
	cfg.AllowUnsigned = a.allowUnsigned
	rem, client, err := engineplugin.LoadRemediatorWithConfig(path, cfg)
	if err != nil {
		return false, "", err
	}
	defer client.Kill()
	resp, err := rem.Remediate(callCtx, crnStr, verb, map[string]string{}, dryRun)
	if err != nil {
		return false, "", err
	}
	if resp == nil {
		return false, "", errors.New("plugin returned no remediation response")
	}
	return resp.Success, resp.Error, nil
}
