// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package core

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"time"

	sdkcrn "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
)

// PlanAttestation is the signer binding between a deterministic core
// plan and its source snapshot. Its JSON field order is part of both signature
// v1 (review) and v2 (executable-contract) formats.
type PlanAttestation struct {
	Schema            string    `json:"schema"`
	OrganizationID    string    `json:"organization_id"`
	PlanID            string    `json:"plan_id"`
	SnapshotID        string    `json:"snapshot_id"`
	SnapshotDigest    string    `json:"snapshot_digest"`
	AnalysisDigest    string    `json:"analysis_digest"`
	PlanDigest        string    `json:"plan_digest"`
	PlanPayloadDigest string    `json:"plan_payload_digest"`
	CoreVersion       string    `json:"core_version"`
	ExpiresAt         time.Time `json:"expires_at"`
}

type SignedPlan struct {
	Plan        json.RawMessage `json:"plan"`
	Attestation PlanAttestation `json:"attestation"`
	Signature   string          `json:"signature"`
}

// SignCompiledPlan signs only a plan that recompiles exactly from the supplied
// immutable source. The signing key may be local or hosted; signature authority
// is decided by the verifier's trust configuration, not by this function.
func SignCompiledPlan(ctx context.Context, plan Plan, snapshot Snapshot, analysis Analysis,
	planID, snapshotID string, now, expiresAt time.Time, privateKey ed25519.PrivateKey) ([]byte, error) {
	if len(privateKey) != ed25519.PrivateKeySize || planID == "" || snapshotID == "" ||
		!expiresAt.After(now) || !validPlanDigest(plan.Digest) {
		return nil, errors.New("signed plan: invalid signing inputs")
	}
	selected := make([]string, len(plan.Actions))
	for i, action := range plan.Actions {
		selected[i] = action.FindingID
	}
	var rebuilt Plan
	var err error
	switch plan.SchemaVersion {
	case SchemaVersion:
		rebuilt, err = CompilePlan(ctx, plan.OrganizationID, snapshot, analysis, selected)
	case ExecutablePlanSchemaVersion:
		rebuilt, err = CompileExecutablePlan(ctx, plan.OrganizationID, snapshot, analysis, selected)
	default:
		return nil, errors.New("signed plan: unsupported plan schema")
	}
	if err != nil || !reflect.DeepEqual(rebuilt, plan) {
		return nil, fmt.Errorf("signed plan: source does not reproduce plan: %w", nonNilPlanError(err))
	}
	payload, err := json.Marshal(plan)
	if err != nil {
		return nil, err
	}
	canonicalPayload, err := canonicalJSON(payload)
	if err != nil {
		return nil, err
	}
	attestation := PlanAttestation{
		Schema: "cloudslash.plan/v" + plan.SchemaVersion, OrganizationID: plan.OrganizationID,
		PlanID: planID, SnapshotID: snapshotID, SnapshotDigest: plan.SnapshotDigest,
		AnalysisDigest: plan.AnalysisDigest, PlanDigest: plan.Digest,
		PlanPayloadDigest: sha256Digest(canonicalPayload), CoreVersion: plan.CoreVersion,
		ExpiresAt: expiresAt.UTC(),
	}
	attestationJSON, err := json.Marshal(attestation)
	if err != nil {
		return nil, err
	}
	envelope := SignedPlan{Plan: payload, Attestation: attestation,
		Signature: hex.EncodeToString(ed25519.Sign(privateKey, attestationJSON))}
	raw, err := json.Marshal(envelope)
	if err != nil {
		return nil, err
	}
	if _, err := VerifySignedPlan(raw, privateKey.Public().(ed25519.PublicKey),
		plan.OrganizationID, planID, now); err != nil {
		return nil, fmt.Errorf("signed plan: self-verification failed: %w", err)
	}
	return raw, nil
}

func nonNilPlanError(err error) error {
	if err != nil {
		return err
	}
	return errors.New("compiled content mismatch")
}

// VerifySignedPlan validates the complete handoff envelope before the CLI
// displays or stores it. Verification is read-only; execution has additional
// S.A.U. gates and is not authorized by this signature alone.
func VerifySignedPlan(raw []byte, publicKey ed25519.PublicKey, organizationID, planID string, now time.Time) (Plan, error) {
	if len(publicKey) != ed25519.PublicKeySize || organizationID == "" || len(raw) == 0 || len(raw) > 4<<20 {
		return Plan{}, errors.New("signed plan: invalid verification inputs")
	}
	var envelope SignedPlan
	if err := json.Unmarshal(raw, &envelope); err != nil || len(envelope.Plan) == 0 {
		return Plan{}, errors.New("signed plan: malformed envelope")
	}
	a := envelope.Attestation
	if (a.Schema != "cloudslash.plan/v1" && a.Schema != "cloudslash.plan/v2") || a.OrganizationID != organizationID || a.PlanID == "" ||
		(planID != "" && a.PlanID != planID) || a.SnapshotID == "" ||
		!validPlanDigest(a.SnapshotDigest) || !validPlanDigest(a.AnalysisDigest) ||
		!validPlanDigest(a.PlanDigest) || !validPlanDigest(a.PlanPayloadDigest) ||
		a.CoreVersion == "" || !now.Before(a.ExpiresAt) {
		return Plan{}, errors.New("signed plan: source or expiry binding mismatch")
	}
	canonicalAttestation, err := json.Marshal(a)
	if err != nil {
		return Plan{}, err
	}
	signature, err := hex.DecodeString(envelope.Signature)
	if err != nil || !ed25519.Verify(publicKey, canonicalAttestation, signature) {
		return Plan{}, errors.New("signed plan: invalid signature")
	}
	canonicalPayload, err := canonicalJSON(envelope.Plan)
	if err != nil || sha256Digest(canonicalPayload) != a.PlanPayloadDigest {
		return Plan{}, errors.New("signed plan: payload digest mismatch")
	}
	var plan Plan
	if err := json.Unmarshal(envelope.Plan, &plan); err != nil ||
		(plan.SchemaVersion != SchemaVersion && plan.SchemaVersion != ExecutablePlanSchemaVersion) ||
		a.Schema != "cloudslash.plan/v"+plan.SchemaVersion ||
		plan.OrganizationID != organizationID || plan.SnapshotDigest != a.SnapshotDigest ||
		plan.AnalysisDigest != a.AnalysisDigest || plan.CoreVersion != a.CoreVersion ||
		plan.Digest != a.PlanDigest || !validPlanDigest(plan.ProfileDigest) || len(plan.Actions) == 0 {
		return Plan{}, errors.New("signed plan: core plan binding mismatch")
	}
	computed, err := digest(struct {
		SchemaVersion, OrganizationID, SnapshotDigest, AnalysisDigest, CoreVersion, ProfileDigest string
		Actions                                                                                   []PlanAction
	}{plan.SchemaVersion, plan.OrganizationID, plan.SnapshotDigest, plan.AnalysisDigest,
		plan.CoreVersion, plan.ProfileDigest, plan.Actions})
	if err != nil || computed != plan.Digest {
		return Plan{}, errors.New("signed plan: core digest mismatch")
	}
	previous := ""
	if plan.SchemaVersion == ExecutablePlanSchemaVersion && len(plan.Actions) > 100 {
		return Plan{}, errors.New("signed plan: executable plan exceeds action limit")
	}
	targets := make(map[string]struct{}, len(plan.Actions))
	for _, action := range plan.Actions {
		if action.FindingID == "" || action.FindingID <= previous || action.Kind == "" ||
			action.Precondition == "" || action.RollbackKind == "" {
			return Plan{}, errors.New("signed plan: invalid action")
		}
		if _, err := sdkcrn.Parse(action.CRN); err != nil {
			return Plan{}, fmt.Errorf("signed plan: invalid action CRN: %w", err)
		}
		if plan.SchemaVersion == ExecutablePlanSchemaVersion {
			if _, exists := targets[action.CRN]; exists {
				return Plan{}, errors.New("signed plan: duplicate executable target")
			}
			targets[action.CRN] = struct{}{}
			if action.Execution == nil || !validPlanDigest(action.Execution.ObservationDigest) {
				return Plan{}, errors.New("signed plan: missing executable action binding")
			}
			contract := ExecutionContract{AdapterID: action.Execution.AdapterID, Operation: action.Execution.Operation,
				Version: action.Execution.Version, Parameters: action.Execution.Parameters,
				CompensationKind: action.Execution.CompensationKind}
			canonical, err := canonicalExecutionContract(contract)
			if err != nil || !bytes.Equal(canonical.Parameters, contract.Parameters) {
				return Plan{}, errors.New("signed plan: invalid execution contract")
			}
			if contract.Operation != action.Kind || contract.CompensationKind != action.RollbackKind {
				return Plan{}, errors.New("signed plan: conflicting operation names")
			}
		} else if action.Execution != nil {
			return Plan{}, errors.New("signed plan: v1 action cannot carry execution contract")
		}
		previous = action.FindingID
	}
	return plan, nil
}

func sha256Digest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func validPlanDigest(value string) bool {
	if len(value) != 71 || value[:7] != "sha256:" {
		return false
	}
	for _, ch := range value[7:] {
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
			return false
		}
	}
	return true
}
