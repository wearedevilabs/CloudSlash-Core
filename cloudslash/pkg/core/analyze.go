// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
)

// Rule is a deterministic predicate over a normalized resource property.
// More advanced analyzers can translate their observations to the same
// Finding contract, but unsupported algorithms must report unavailable.
type Rule struct {
	ID               string           `json:"id"`
	Version          string           `json:"version"`
	Property         string           `json:"property"`
	Source           string           `json:"source,omitempty"`
	Equals           json.RawMessage  `json:"equals"`
	Operator         string           `json:"operator,omitempty"`
	Category         string           `json:"category"`
	Severity         string           `json:"severity"`
	Title            string           `json:"title"`
	RequiresEvidence bool             `json:"requires_evidence"`
	Action           *CandidateAction `json:"action,omitempty"`
}

// CandidateAction is trusted policy data. The hosted worker rejects actions
// in organization-authored profiles; its future trusted-pack path must bind
// reviewed actions before analysis. Empty actions mean informational findings.
type CandidateAction struct {
	Kind         string             `json:"kind"`
	Precondition string             `json:"precondition"`
	RollbackKind string             `json:"rollback_kind"`
	Execution    *ExecutionContract `json:"execution,omitempty"`
}

// ExecutionContract is reviewed policy-pack data. The core binds it to the
// source resource when compiling an executable plan. Organization-authored
// profiles cannot carry CandidateAction through the hosted worker.
type ExecutionContract struct {
	AdapterID        string          `json:"adapter_id"`
	Operation        string          `json:"operation"`
	Version          string          `json:"version"`
	Parameters       json.RawMessage `json:"parameters"`
	CompensationKind string          `json:"compensation_kind"`
}

type Profile struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Rules   []Rule `json:"rules"`
}

type Finding struct {
	ID             string           `json:"id"`
	RuleID         string           `json:"rule_id"`
	RuleVersion    string           `json:"rule_version"`
	CRN            string           `json:"crn"`
	Category       string           `json:"category"`
	Severity       string           `json:"severity"`
	Title          string           `json:"title"`
	Evidence       []string         `json:"evidence"`
	SnapshotDigest string           `json:"snapshot_digest"`
	ProfileDigest  string           `json:"profile_digest"`
	CoreVersion    string           `json:"core_version"`
	Action         *CandidateAction `json:"action,omitempty"`
}

type Analysis struct {
	SchemaVersion      string            `json:"schema_version"`
	State              State             `json:"state"`
	InputDigest        string            `json:"input_digest"`
	CoreVersion        string            `json:"core_version"`
	ProfileDigest      string            `json:"profile_digest"`
	DependencyVersions map[string]string `json:"dependency_versions"`
	Findings           []Finding         `json:"findings"`
	Digest             string            `json:"digest"`
}

var sourceIdentifier = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.-]{0,127}$`)

func canonicalProfile(profile Profile) (Profile, string, error) {
	if profile.ID == "" || profile.Version == "" {
		return Profile{}, "", errors.New("analyze: missing profile identity")
	}
	out := Profile{ID: profile.ID, Version: profile.Version, Rules: append([]Rule(nil), profile.Rules...)}
	seen := make(map[string]struct{}, len(out.Rules))
	for i := range out.Rules {
		r := &out.Rules[i]
		if r.ID == "" || r.Version == "" || r.Property == "" || r.Category == "" || r.Severity == "" {
			return Profile{}, "", fmt.Errorf("analyze: incomplete rule %d", i)
		}
		if _, exists := seen[r.ID]; exists {
			return Profile{}, "", fmt.Errorf("analyze: duplicate rule %q", r.ID)
		}
		seen[r.ID] = struct{}{}
		if r.Source != "" && !sourceIdentifier.MatchString(r.Source) {
			return Profile{}, "", fmt.Errorf("analyze: invalid source for %q", r.ID)
		}
		value, err := canonicalJSON(r.Equals)
		if err != nil || len(value) == 0 {
			return Profile{}, "", fmt.Errorf("analyze: invalid match value for %q", r.ID)
		}
		r.Equals = value
		if r.Operator != "" && r.Operator != "gt" && r.Operator != "gte" && r.Operator != "lt" && r.Operator != "lte" {
			return Profile{}, "", fmt.Errorf("analyze: unsupported operator for %q", r.ID)
		}
		if r.Operator != "" {
			if _, err := decimalValue(r.Equals); err != nil {
				return Profile{}, "", fmt.Errorf("analyze: invalid numeric threshold for %q: %w", r.ID, err)
			}
		}
		if r.Action != nil && (r.Action.Kind == "" || r.Action.Precondition == "" || r.Action.RollbackKind == "") {
			return Profile{}, "", fmt.Errorf("analyze: incomplete action for %q", r.ID)
		}
		if r.Action != nil && r.Action.Execution != nil {
			canonical, err := canonicalExecutionContract(*r.Action.Execution)
			if err != nil {
				return Profile{}, "", fmt.Errorf("analyze: execution contract for %q: %w", r.ID, err)
			}
			r.Action = cloneAction(r.Action)
			r.Action.Execution = &canonical
		}
	}
	sort.Slice(out.Rules, func(i, j int) bool { return out.Rules[i].ID < out.Rules[j].ID })
	sum, err := digest(out)
	return out, sum, err
}

// Analyze is a pure snapshot-to-finding transform. Its output contains no
// timestamps, random IDs, network reads, callbacks, or mutable graph state.
func Analyze(ctx context.Context, snapshot Snapshot, profile Profile, dependencies map[string]string) (Analysis, error) {
	if err := ctx.Err(); err != nil {
		return Analysis{}, err
	}
	if err := ValidateSnapshot(ctx, snapshot); err != nil {
		return Analysis{}, fmt.Errorf("analyze: %w", err)
	}
	canonical, profileDigest, err := canonicalProfile(profile)
	if err != nil {
		return Analysis{}, err
	}
	out := Analysis{
		SchemaVersion: SchemaVersion, State: snapshot.State,
		InputDigest: snapshot.Digest, CoreVersion: snapshot.CoreVersion,
		ProfileDigest: profileDigest, DependencyVersions: make(map[string]string, len(dependencies)),
		Findings: make([]Finding, 0),
	}
	for name, revision := range dependencies {
		if name == "" || revision == "" {
			return Analysis{}, errors.New("analyze: incomplete dependency version")
		}
		out.DependencyVersions[name] = revision
	}
	for _, resource := range snapshot.Resources {
		if err := ctx.Err(); err != nil {
			return Analysis{}, err
		}
		resourceCRN, err := crn.Parse(resource.CRN)
		if err != nil {
			return Analysis{}, fmt.Errorf("analyze: resource identity: %w", err)
		}
		var properties map[string]json.RawMessage
		if len(resource.Properties) > 0 {
			if err := json.Unmarshal(resource.Properties, &properties); err != nil {
				return Analysis{}, fmt.Errorf("analyze: properties for %q: %w", resource.CRN, err)
			}
		}
		for _, rule := range canonical.Rules {
			if rule.Source != "" && rule.Source != resourceCRN.SourceName() {
				continue
			}
			value, exists := properties[rule.Property]
			if !exists || rule.RequiresEvidence && len(resource.Evidence) == 0 {
				continue
			}
			normalized, err := canonicalJSON(value)
			if err != nil {
				return Analysis{}, err
			}
			matched, err := ruleMatches(rule, normalized)
			if err != nil {
				return Analysis{}, fmt.Errorf("analyze: rule %q on %q: %w", rule.ID, resource.CRN, err)
			}
			if !matched {
				continue
			}
			id, err := digest(struct{ Rule, CRN string }{rule.ID + "@" + rule.Version, resource.CRN})
			if err != nil {
				return Analysis{}, err
			}
			out.Findings = append(out.Findings, Finding{
				ID: id, RuleID: rule.ID, RuleVersion: rule.Version, CRN: resource.CRN,
				Category: rule.Category, Severity: rule.Severity, Title: rule.Title,
				Evidence:       append([]string(nil), resource.Evidence...),
				SnapshotDigest: snapshot.Digest, ProfileDigest: profileDigest, CoreVersion: snapshot.CoreVersion,
				Action: cloneAction(rule.Action),
			})
		}
	}
	sort.Slice(out.Findings, func(i, j int) bool { return out.Findings[i].ID < out.Findings[j].ID })
	out.Digest, err = digest(struct {
		SchemaVersion                           string
		State                                   State
		InputDigest, CoreVersion, ProfileDigest string
		DependencyVersions                      map[string]string
		Findings                                []Finding
	}{out.SchemaVersion, out.State, out.InputDigest, out.CoreVersion, out.ProfileDigest, out.DependencyVersions, out.Findings})
	return out, err
}

func ruleMatches(rule Rule, observed json.RawMessage) (bool, error) {
	if rule.Operator == "" {
		if numericJSON(rule.Equals) && numericJSON(observed) {
			expected, err := decimalValue(rule.Equals)
			if err != nil {
				return false, err
			}
			value, err := decimalValue(observed)
			if err != nil {
				return false, err
			}
			return value.Cmp(expected) == 0, nil
		}
		return string(observed) == string(rule.Equals), nil
	}
	threshold, err := decimalValue(rule.Equals)
	if err != nil {
		return false, err
	}
	value, err := decimalValue(observed)
	if err != nil {
		return false, err
	}
	comparison := value.Cmp(threshold)
	switch rule.Operator {
	case "gt":
		return comparison > 0, nil
	case "gte":
		return comparison >= 0, nil
	case "lt":
		return comparison < 0, nil
	case "lte":
		return comparison <= 0, nil
	default:
		return false, errors.New("unsupported operator")
	}
}

func numericJSON(raw json.RawMessage) bool {
	return len(raw) > 0 && (raw[0] == '-' || raw[0] >= '0' && raw[0] <= '9')
}

// decimalValue compares JSON numbers exactly, including exponent notation.
// Bounds prevent an untrusted property from requesting enormous big integers.
func decimalValue(raw json.RawMessage) (*big.Rat, error) {
	var value any
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return nil, errors.New("invalid number")
	}
	number, ok := value.(json.Number)
	if !ok {
		return nil, errors.New("numeric comparison requires numbers")
	}
	s := string(number)
	if len(s) > 256 {
		return nil, errors.New("number exceeds 256 characters")
	}
	exponent := 0
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		parsed, err := strconv.Atoi(s[i+1:])
		if err != nil || parsed < -1000 || parsed > 1000 {
			return nil, errors.New("number exponent outside supported range")
		}
		exponent = parsed
		s = s[:i]
	}
	negative := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	decimals := 0
	if i := strings.IndexByte(s, '.'); i >= 0 {
		decimals = len(s) - i - 1
		s = s[:i] + s[i+1:]
	}
	numerator, ok := new(big.Int).SetString(s, 10)
	if !ok {
		return nil, errors.New("invalid number")
	}
	if negative {
		numerator.Neg(numerator)
	}
	scale := exponent - decimals
	denominator := big.NewInt(1)
	if scale > 0 {
		numerator.Mul(numerator, new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(scale)), nil))
	} else if scale < 0 {
		denominator.Exp(big.NewInt(10), big.NewInt(int64(-scale)), nil)
	}
	return new(big.Rat).SetFrac(numerator, denominator), nil
}

// ValidateAnalysis verifies a persisted result before it can be used to
// compile actions. The digest detects accidental mutation; authentication of
// stored results remains the responsibility of the storage/signing boundary.
func ValidateAnalysis(ctx context.Context, snapshot Snapshot, analysis Analysis) error {
	if err := ValidateSnapshot(ctx, snapshot); err != nil {
		return err
	}
	if analysis.SchemaVersion != SchemaVersion || analysis.CoreVersion != snapshot.CoreVersion ||
		analysis.InputDigest != snapshot.Digest || analysis.State != snapshot.State ||
		analysis.ProfileDigest == "" || analysis.Digest == "" {
		return errors.New("analysis: invalid source binding")
	}
	resources := make(map[string]struct{}, len(snapshot.Resources))
	for _, resource := range snapshot.Resources {
		resources[resource.CRN] = struct{}{}
	}
	for i, finding := range analysis.Findings {
		if err := ctx.Err(); err != nil {
			return err
		}
		if i > 0 && analysis.Findings[i-1].ID >= finding.ID {
			return errors.New("analysis: findings out of order or duplicated")
		}
		if _, exists := resources[finding.CRN]; !exists ||
			finding.SnapshotDigest != snapshot.Digest || finding.ProfileDigest != analysis.ProfileDigest ||
			finding.CoreVersion != snapshot.CoreVersion || finding.RuleID == "" || finding.RuleVersion == "" {
			return errors.New("analysis: invalid finding binding")
		}
		id, err := digest(struct{ Rule, CRN string }{finding.RuleID + "@" + finding.RuleVersion, finding.CRN})
		if err != nil || id != finding.ID {
			return errors.New("analysis: invalid finding identity")
		}
		if finding.Action != nil && (finding.Action.Kind == "" || finding.Action.Precondition == "" || finding.Action.RollbackKind == "") {
			return errors.New("analysis: incomplete candidate action")
		}
		if finding.Action != nil && finding.Action.Execution != nil {
			if _, err := canonicalExecutionContract(*finding.Action.Execution); err != nil {
				return errors.New("analysis: invalid execution contract")
			}
		}
	}
	for name, revision := range analysis.DependencyVersions {
		if strings.TrimSpace(name) == "" || strings.TrimSpace(revision) == "" {
			return errors.New("analysis: incomplete dependency version")
		}
	}
	calculated, err := digest(struct {
		SchemaVersion                           string
		State                                   State
		InputDigest, CoreVersion, ProfileDigest string
		DependencyVersions                      map[string]string
		Findings                                []Finding
	}{analysis.SchemaVersion, analysis.State, analysis.InputDigest, analysis.CoreVersion,
		analysis.ProfileDigest, analysis.DependencyVersions, analysis.Findings})
	if err != nil || calculated != analysis.Digest {
		return errors.New("analysis: modified content")
	}
	return nil
}

func cloneAction(action *CandidateAction) *CandidateAction {
	if action == nil {
		return nil
	}
	copied := *action
	if action.Execution != nil {
		execution := *action.Execution
		execution.Parameters = append(json.RawMessage(nil), action.Execution.Parameters...)
		copied.Execution = &execution
	}
	return &copied
}
