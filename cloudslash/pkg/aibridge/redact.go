// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package aibridge implements the local-first, zero-API-call Any-AI Bridge:
// deterministic redacted context capsules, strict response block parsing,
// reversible pseudonym mappings, browser/clipboard helpers, and safe AI plugin
// block extraction.
package aibridge

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
)

const (
	// CapsuleMappingVersion identifies the persisted JSON format for capsule maps.
	CapsuleMappingVersion = 1
)

var (
	validCapsuleIDRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

	// Email addresses (RFC-ish practical matcher; excludes trailing punctuation).
	emailRe = regexp.MustCompile(`(?i)[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}`)

	// AWS/cloud ARNs: capture partition, service, region, 12-digit account ID, resource.
	arnRe = regexp.MustCompile(`\b(arn:[a-z0-9-]+:[a-z0-9-]*:[a-z0-9-]*:)(\d{12})(:[^\s"',;)]*)`)

	// Standalone 12-digit account IDs (AWS-style), bounded so longer numbers/hashes are untouched.
	acct12Re = regexp.MustCompile(`(^|[^0-9a-zA-Z])(\d{12})([^0-9a-zA-Z]|$)`)

	// IPv4 dotted-quad addresses.
	ipv4Re = regexp.MustCompile(`\b(?:(?:25[0-5]|2[0-4]\d|1?\d?\d)\.){3}(?:25[0-5]|2[0-4]\d|1?\d?\d)\b`)

	// IPv6 addresses (requires at least one hex group to avoid false positives on `AWS::S3::Bucket`).
	ipv6Re = regexp.MustCompile(`(?i)(?:^|[^0-9a-z:])((?:[0-9a-f]{1,4}:){7}[0-9a-f]{1,4}|(?:[0-9a-f]{1,4}:){1,7}:|(?:[0-9a-f]{1,4}:){1,6}:[0-9a-f]{1,4}|(?:[0-9a-f]{1,4}:){1,5}(?::[0-9a-f]{1,4}){1,2}|(?:[0-9a-f]{1,4}:){1,4}(?::[0-9a-f]{1,4}){1,3}|(?:[0-9a-f]{1,4}:){1,3}(?::[0-9a-f]{1,4}){1,4}|(?:[0-9a-f]{1,4}:){1,2}(?::[0-9a-f]{1,4}){1,5}|[0-9a-f]{1,4}:(?::[0-9a-f]{1,4}){1,6}|:(?::[0-9a-f]{1,4}){1,7})(?:$|[^0-9a-z:])`)

	// CloudSlash canonical CRN prefix: crn:devi:<provider>:<region>:<service>:<kind>:<account>:<id>
	crnRe = regexp.MustCompile(`\bcrn:devi:[a-z0-9_-]+:[a-z0-9_.-]*:[a-z0-9_.-]+:[a-z0-9_.-]+:[^\s"',;)]+`)

	// Sensitive tag/property key substrings whose values are always pseudonymized.
	sensitiveKeyFragments = []string{
		"email", "owner", "user", "assignee", "member", "contact", "creator",
		"author", "account", "tenant", "principal", "secret", "token", "key",
		"password", "passwd", "cred", "ip", "host", "domain", "arn",
	}
)

// Mapping stores the reversible pseudonym table for a single capsule.
// Persisted at ~/.cloudslash/ai/capsules/<capsuleID>.json with mode 0600.
type Mapping struct {
	Version    int               `json:"version"`
	CapsuleID  string            `json:"capsule_id"`
	CreatedAt  string            `json:"created_at"`
	Redacted   bool              `json:"redacted"`
	Question   string            `json:"question,omitempty"`
	Resources  map[string]string `json:"resources"`             // pseudonym (res-1) -> real CRN
	Accounts   map[string]string `json:"accounts,omitempty"`    // pseudonym (acct-1) -> real account ID
	Emails     map[string]string `json:"emails,omitempty"`      // pseudonym (email-1) -> real email
	IPs        map[string]string `json:"ips,omitempty"`         // pseudonym (ip-1) -> real IP
	Values     map[string]string `json:"values,omitempty"`      // pseudonym (val-1) -> real sensitive tag/prop value
	ResToAlias map[string]string `json:"res_to_alias,omitempty"` // real CRN -> pseudonym (res-1)
}

// NewCapsuleID returns a short URL-safe random capsule identifier (e.g. "cap_a1b2c3d4e5f6").
func NewCapsuleID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("cap_%d", time.Now().UnixNano())
	}
	return "cap_" + hex.EncodeToString(b[:])
}

// ValidateCapsuleID rejects empty or path-unsafe capsule IDs.
func ValidateCapsuleID(id string) error {
	if !validCapsuleIDRe.MatchString(id) {
		return fmt.Errorf("invalid capsule_id %q", id)
	}
	return nil
}

// CapsulesDir returns the capsule mapping directory under baseDir (e.g. ~/.cloudslash/ai/capsules).
func CapsulesDir(baseDir string) string {
	return filepath.Join(baseDir, "ai", "capsules")
}

// MappingPath returns the filesystem path for a capsule mapping file.
func MappingPath(baseDir, capsuleID string) (string, error) {
	if err := ValidateCapsuleID(capsuleID); err != nil {
		return "", err
	}
	return filepath.Join(CapsulesDir(baseDir), capsuleID+".json"), nil
}

// SaveMapping writes a capsule mapping with directory mode 0700 and file mode 0600.
func SaveMapping(baseDir string, m *Mapping) (string, error) {
	if m == nil {
		return "", errors.New("mapping is nil")
	}
	path, err := MappingPath(baseDir, m.CapsuleID)
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create capsule dir: %w", err)
	}
	_ = os.Chmod(dir, 0o700)
	if m.Version == 0 {
		m.Version = CapsuleMappingVersion
	}
	if m.CreatedAt == "" {
		m.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal capsule mapping: %w", err)
	}
	raw = append(raw, '\n')
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return "", fmt.Errorf("write capsule mapping: %w", err)
	}
	return path, nil
}

// LoadMapping reads a previously saved capsule mapping by capsule ID.
func LoadMapping(baseDir, capsuleID string) (*Mapping, error) {
	path, err := MappingPath(baseDir, capsuleID)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("capsule %q not found in %s", capsuleID, CapsulesDir(baseDir))
		}
		return nil, fmt.Errorf("read capsule mapping: %w", err)
	}
	var m Mapping
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse capsule mapping %q: %w", capsuleID, err)
	}
	if m.Resources == nil {
		m.Resources = map[string]string{}
	}
	return &m, nil
}

// Redactor assigns stable, deterministic pseudonyms within a capsule.
type Redactor struct {
	Enabled  bool
	mapping  *Mapping
	acctRev  map[string]string
	resRev   map[string]string
	emailRev map[string]string
	ipRev    map[string]string
	valRev   map[string]string
}

// NewRedactor creates a Redactor bound to a capsule ID. When enabled is false,
// resource aliases are still tracked for response mapping, while raw values are
// left unredacted in emitted text.
func NewRedactor(capsuleID string, enabled bool) *Redactor {
	return &Redactor{
		Enabled: enabled,
		mapping: &Mapping{
			Version:    CapsuleMappingVersion,
			CapsuleID:  capsuleID,
			CreatedAt:  time.Now().UTC().Format(time.RFC3339),
			Redacted:   enabled,
			Resources:  map[string]string{},
			Accounts:   map[string]string{},
			Emails:     map[string]string{},
			IPs:        map[string]string{},
			Values:     map[string]string{},
			ResToAlias: map[string]string{},
		},
		acctRev:  map[string]string{},
		resRev:   map[string]string{},
		emailRev: map[string]string{},
		ipRev:    map[string]string{},
		valRev:   map[string]string{},
	}
}

// NewRedactorFromMapping resumes pseudonym assignment from an existing capsule mapping
// (used by `cs ask --continue <capsuleID>`).
func NewRedactorFromMapping(m *Mapping, newCapsuleID string, enabled bool) *Redactor {
	r := NewRedactor(newCapsuleID, enabled)
	if m == nil {
		return r
	}
	for alias, realVal := range m.Accounts {
		r.mapping.Accounts[alias] = realVal
		r.acctRev[realVal] = alias
	}
	for alias, realVal := range m.Resources {
		r.mapping.Resources[alias] = realVal
		r.resRev[realVal] = alias
		r.mapping.ResToAlias[realVal] = alias
	}
	for alias, realVal := range m.Emails {
		r.mapping.Emails[alias] = realVal
		r.emailRev[realVal] = alias
	}
	for alias, realVal := range m.IPs {
		r.mapping.IPs[alias] = realVal
		r.ipRev[realVal] = alias
	}
	for alias, realVal := range m.Values {
		r.mapping.Values[alias] = realVal
		r.valRev[realVal] = alias
	}
	return r
}

// Mapping returns the underlying capsule mapping table.
func (r *Redactor) Mapping() *Mapping {
	return r.mapping
}

func nextAlias(prefix string, existing map[string]string) string {
	maxN := len(existing)
	for k := range existing {
		var n int
		if _, err := fmt.Sscanf(k, prefix+"-%d", &n); err == nil && n > maxN {
			maxN = n
		}
	}
	return fmt.Sprintf("%s-%d", prefix, maxN+1)
}

// AliasResource returns the stable pseudonym (res-1, res-2, ...) for a CRN.
// When redaction is enabled, it also registers the CRN's account segment so
// account IDs are consistently pseudonymized everywhere in the capsule.
func (r *Redactor) AliasResource(realCRN string) string {
	if existing, ok := r.resRev[realCRN]; ok {
		return existing
	}
	alias := nextAlias("res", r.mapping.Resources)
	r.mapping.Resources[alias] = realCRN
	r.resRev[realCRN] = alias
	r.mapping.ResToAlias[realCRN] = alias

	if r.Enabled {
		if parsed, err := crn.Parse(realCRN); err == nil {
			if acct := strings.TrimSpace(parsed.Account); acct != "" {
				r.AliasAccount(acct)
			}
		}
	}
	return alias
}

// AliasAccount returns the stable pseudonym (acct-1, acct-2, ...) for an account ID.
func (r *Redactor) AliasAccount(acct string) string {
	acct = strings.TrimSpace(acct)
	if acct == "" || !r.Enabled {
		return acct
	}
	if strings.HasPrefix(acct, "acct-") {
		return acct
	}
	if existing, ok := r.acctRev[acct]; ok {
		return existing
	}
	alias := nextAlias("acct", r.mapping.Accounts)
	r.mapping.Accounts[alias] = acct
	r.acctRev[acct] = alias
	return alias
}

// AliasEmail returns the stable pseudonym (email-1, email-2, ...) for an email address.
func (r *Redactor) AliasEmail(email string) string {
	email = strings.TrimSpace(email)
	if email == "" || !r.Enabled {
		return email
	}
	norm := strings.ToLower(email)
	if existing, ok := r.emailRev[norm]; ok {
		return existing
	}
	alias := nextAlias("email", r.mapping.Emails)
	r.mapping.Emails[alias] = norm
	r.emailRev[norm] = alias
	return alias
}

// AliasIP returns the stable pseudonym (ip-1, ip-2, ...) for an IP address.
func (r *Redactor) AliasIP(ip string) string {
	ip = strings.TrimSpace(ip)
	if ip == "" || !r.Enabled {
		return ip
	}
	if existing, ok := r.ipRev[ip]; ok {
		return existing
	}
	alias := nextAlias("ip", r.mapping.IPs)
	r.mapping.IPs[alias] = ip
	r.ipRev[ip] = alias
	return alias
}

// AliasValue returns the stable pseudonym (val-1, val-2, ...) for a sensitive tag/property value.
func (r *Redactor) AliasValue(val string) string {
	val = strings.TrimSpace(val)
	if val == "" || !r.Enabled {
		return val
	}
	if strings.HasPrefix(val, "acct-") || strings.HasPrefix(val, "email-") || strings.HasPrefix(val, "ip-") || strings.HasPrefix(val, "res-") || strings.HasPrefix(val, "val-") {
		return val
	}
	if existing, ok := r.valRev[val]; ok {
		return existing
	}
	alias := nextAlias("val", r.mapping.Values)
	r.mapping.Values[alias] = val
	r.valRev[val] = alias
	return alias
}

// RedactCRN rewrites a canonical CRN's account and resource ID segments with stable pseudonyms.
func (r *Redactor) RedactCRN(rawCRN string) string {
	if !r.Enabled {
		return rawCRN
	}
	parsed, err := crn.Parse(rawCRN)
	if err != nil {
		return r.RedactText(rawCRN)
	}
	resAlias := r.AliasResource(rawCRN)
	acctAlias := r.AliasAccount(parsed.Account)
	return fmt.Sprintf("crn:devi:%s:%s:%s:%s:%s:%s",
		parsed.Provider, parsed.Region, parsed.Service, parsed.Type, acctAlias, resAlias)
}

// IsSensitiveKey reports whether a tag/property key holds values that should be
// pseudonymized even when they do not match email/IP/ARN patterns.
func IsSensitiveKey(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	for _, frag := range sensitiveKeyFragments {
		if strings.Contains(k, frag) {
			return true
		}
	}
	return false
}

// RedactTags returns a sorted-safe copy of tags with sensitive values and embedded
// emails/IPs/ARNs/account IDs replaced by stable pseudonyms.
func (r *Redactor) RedactTags(tags map[string]string) map[string]string {
	if len(tags) == 0 {
		return nil
	}
	keys := make([]string, 0, len(tags))
	for k := range tags {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	out := make(map[string]string, len(tags))
	for _, k := range keys {
		v := tags[k]
		if !r.Enabled {
			out[k] = v
			continue
		}
		redacted := r.RedactText(v)
		if redacted == v && IsSensitiveKey(k) {
			redacted = r.AliasValue(v)
		}
		out[k] = redacted
	}
	return out
}

// RedactText replaces CRN account segments, ARNs' account IDs, emails, IPv4/IPv6
// addresses, known account IDs, and standalone 12-digit account IDs inside arbitrary text.
func (r *Redactor) RedactText(s string) string {
	if !r.Enabled || s == "" {
		return s
	}

	// 1. Canonical CloudSlash CRNs (redact account + resource ID segments).
	out := crnRe.ReplaceAllStringFunc(s, func(match string) string {
		if parsed, err := crn.Parse(match); err == nil {
			resAlias := r.AliasResource(match)
			acctAlias := r.AliasAccount(parsed.Account)
			return fmt.Sprintf("crn:devi:%s:%s:%s:%s:%s:%s",
				parsed.Provider, parsed.Region, parsed.Service, parsed.Type, acctAlias, resAlias)
		}
		return match
	})

	// 2. ARNs (replace 12-digit account ID segment inside arn:...:123456789012:... and known resource IDs).
	out = arnRe.ReplaceAllStringFunc(out, func(match string) string {
		parts := arnRe.FindStringSubmatch(match)
		if len(parts) != 4 {
			return match
		}
		return parts[1] + r.AliasAccount(parts[2]) + parts[3]
	})

	// 3. Email addresses.
	out = emailRe.ReplaceAllStringFunc(out, func(match string) string {
		return r.AliasEmail(match)
	})

	// 4. IPv4 addresses.
	out = ipv4Re.ReplaceAllStringFunc(out, func(match string) string {
		return r.AliasIP(match)
	})

	// 5. IPv6 addresses.
	out = ipv6Re.ReplaceAllStringFunc(out, func(match string) string {
		sub := ipv6Re.FindStringSubmatchIndex(match)
		if len(sub) < 4 {
			return match
		}
		addr := match[sub[2]:sub[3]]
		if strings.Count(addr, ":") < 2 {
			return match
		}
		return match[:sub[2]] + r.AliasIP(addr) + match[sub[3]:]
	})

	// 6. Previously seen real resource IDs (from registered CRNs) inside free text / ARNs.
	if len(r.resRev) > 0 {
		type idPair struct{ id, alias string }
		pairs := make([]idPair, 0, len(r.resRev))
		for realCRN, alias := range r.resRev {
			if parsed, err := crn.Parse(realCRN); err == nil {
				id := strings.TrimSpace(parsed.ID)
				if len(id) >= 4 {
					pairs = append(pairs, idPair{id: id, alias: alias})
				}
			}
		}
		sort.Slice(pairs, func(i, j int) bool { return len(pairs[i].id) > len(pairs[j].id) })
		for _, p := range pairs {
			out = strings.ReplaceAll(out, p.id, p.alias)
		}
	}

	// 7. Previously seen account IDs (covers non-12-digit account labels from CRNs/CSVs).
	// Sort longest-first so substrings do not corrupt longer IDs.
	if len(r.acctRev) > 0 {
		accts := make([]string, 0, len(r.acctRev))
		for realAcct := range r.acctRev {
			if len(realAcct) >= 3 {
				accts = append(accts, realAcct)
			}
		}
		sort.Slice(accts, func(i, j int) bool { return len(accts[i]) > len(accts[j]) })
		for _, realAcct := range accts {
			out = strings.ReplaceAll(out, realAcct, r.acctRev[realAcct])
		}
	}

	// 8. Remaining standalone 12-digit account IDs.
	out = acct12Re.ReplaceAllStringFunc(out, func(match string) string {
		parts := acct12Re.FindStringSubmatch(match)
		if len(parts) != 4 {
			return match
		}
		return parts[1] + r.AliasAccount(parts[2]) + parts[3]
	})

	return out
}

// ResolveResource maps a pseudonym (e.g. "res-1") or redacted CRN back to the real CRN.
// When redaction was disabled, it also accepts exact real CRNs known in m.Resources.
func (m *Mapping) ResolveResource(ref string) (string, bool) {
	if m == nil {
		return "", false
	}
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", false
	}
	if realCRN, ok := m.Resources[ref]; ok {
		return realCRN, true
	}
	// Accept redacted CRN form whose trailing segment is the alias (e.g. crn:devi:...:acct-1:res-1).
	if strings.HasPrefix(ref, "crn:devi:") {
		if idx := strings.LastIndex(ref, ":"); idx >= 0 {
			tail := ref[idx+1:]
			if realCRN, ok := m.Resources[tail]; ok {
				return realCRN, true
			}
		}
		// Exact real CRN present in mapping (e.g. --no-redact mode).
		if _, ok := m.ResToAlias[ref]; ok {
			return ref, true
		}
		for _, realCRN := range m.Resources {
			if realCRN == ref {
				return realCRN, true
			}
		}
	}
	return "", false
}
