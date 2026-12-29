// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package aibridge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

func buildSampleGraph(t *testing.T) *graph.Graph {
	t.Helper()
	g := graph.NewGraph()
	cVol, err := crn.Parse("crn:devi:aws:us-east-1:ec2:volume:123456789012:vol-0abc1234")
	if err != nil {
		t.Fatal(err)
	}
	cSeat, err := crn.Parse("crn:devi:saas:global:license:seat:acme-corp:figma-alice.smith@acme.example")
	if err != nil {
		t.Fatal(err)
	}
	_ = g.AddNode(cVol, map[string]any{
		"name":             "prod-orphan-vol",
		"suggested_action": "delete",
		"tags": map[string]any{
			"owner": "alice.smith@acme.example",
			"env":   "staging",
			"ip":    "10.20.30.40",
			"arn":   "arn:aws:ec2:us-east-1:123456789012:volume/vol-0abc1234",
		},
	})
	_ = g.AddNode(cSeat, map[string]any{
		"name": "figma-alice",
		"tags": map[string]any{
			"user":       "Alice Smith",
			"department": "product",
		},
	})
	g.CloseAndWait()

	nVol := g.GetNode(cVol)
	nVol.Cost = 64.0
	nVol.IsWaste = true
	nVol.WasteReason = "Unattached volume in 123456789012 (arn:aws:ec2:us-east-1:123456789012:volume/vol-0abc1234) owned by alice.smith@acme.example at 10.20.30.40 and 2001:db8::1"

	nSeat := g.GetNode(cSeat)
	nSeat.Cost = 45.0
	nSeat.IsWaste = true
	nSeat.WasteReason = "Inactive seat for alice.smith@acme.example in acme-corp (AWS::S3::Bucket unaffected)"
	return g
}

func TestRedactionRoundTripAndPermissions(t *testing.T) {
	g := buildSampleGraph(t)
	capID := "cap_test01"

	capsule, red, err := BuildCapsule(g, CapsuleOptions{
		Question:  "What is my biggest waste in 123456789012?",
		CapsuleID: capID,
		MaxChars:  6000,
	})
	if err != nil {
		t.Fatalf("BuildCapsule: %v", err)
	}
	prompt := FormatCapsulePrompt(capsule)

	for _, secret := range []string{
		"123456789012",
		"acme-corp",
		"alice.smith@acme.example",
		"10.20.30.40",
		"2001:db8::1",
		"vol-0abc1234",
		"Alice Smith",
	} {
		if strings.Contains(prompt, secret) {
			t.Fatalf("redacted capsule leaked %q:\n%s", secret, prompt)
		}
	}
	// Non-IPv6 CloudFormation-style type names must survive intact.
	if !strings.Contains(prompt, "AWS::S3::Bucket") {
		t.Fatalf("expected AWS::S3::Bucket to remain intact in prompt:\n%s", prompt)
	}
	// Non-sensitive tag values remain intact.
	if !strings.Contains(prompt, "staging") || !strings.Contains(prompt, "product") {
		t.Fatalf("expected non-sensitive tags to remain intact:\n%s", prompt)
	}
	// Pseudonyms must appear in prompt.
	for _, want := range []string{"res-1", "res-2", "acct-1", "email-1", "ip-1"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("expected pseudonym %q in prompt:\n%s", want, prompt)
		}
	}

	// Verify mapping persistence with strict file permissions.
	baseDir := t.TempDir()
	savedPath, err := SaveMapping(baseDir, red.Mapping())
	if err != nil {
		t.Fatalf("SaveMapping: %v", err)
	}
	dirInfo, err := os.Stat(filepath.Dir(savedPath))
	if err != nil {
		t.Fatal(err)
	}
	if dirInfo.Mode().Perm() != 0o700 {
		t.Fatalf("capsule dir mode = %o, want 0700", dirInfo.Mode().Perm())
	}
	fileInfo, err := os.Stat(savedPath)
	if err != nil {
		t.Fatal(err)
	}
	if fileInfo.Mode().Perm() != 0o600 {
		t.Fatalf("capsule file mode = %o, want 0600", fileInfo.Mode().Perm())
	}

	loaded, err := LoadMapping(baseDir, capID)
	if err != nil {
		t.Fatalf("LoadMapping: %v", err)
	}
	realCRN, ok := loaded.ResolveResource("res-1")
	if !ok || !strings.Contains(realCRN, "vol-0abc1234") {
		t.Fatalf("expected res-1 to resolve to vol-0abc1234 CRN, got %q ok=%v", realCRN, ok)
	}
	// Also verify redacted CRN form resolves cleanly.
	redCRN := red.RedactCRN(realCRN)
	if got, ok := loaded.ResolveResource(redCRN); !ok || got != realCRN {
		t.Fatalf("expected redacted CRN %q to resolve to %q, got %q ok=%v", redCRN, realCRN, got, ok)
	}
}

func TestParseResponseNoisyProseAndStrictValidation(t *testing.T) {
	noisy := "Sure! Here is my analysis of your cloud spend.\n\n" +
		"```cloudslash\n" +
		`{"capsule_id":"cap_abc123","type":"propose_plan","plan":{"items":[{"resource":"res-1","action":"quarantine","reason":"Unattached","est_monthly_savings":64}]}}` + "\n" +
		"```\n\nLet me know if you'd like to refine this."

	resp, err := ParseResponse(noisy)
	if err != nil {
		t.Fatalf("ParseResponse valid noisy prose: %v", err)
	}
	if resp.CapsuleID != "cap_abc123" || resp.Type != TypeProposePlan || len(resp.Plan.Items) != 1 {
		t.Fatalf("unexpected parsed response: %+v", resp)
	}

	cases := []struct {
		name string
		raw  string
	}{
		{"no block", "Here is plain prose without a block."},
		{"two blocks", "```cloudslash\n{\"capsule_id\":\"c1\",\"type\":\"explain\",\"explanation\":\"a\"}\n```\n```cloudslash\n{\"capsule_id\":\"c1\",\"type\":\"explain\",\"explanation\":\"b\"}\n```"},
		{"invalid json", "```cloudslash\n{not json}\n```"},
		{"unknown field", "```cloudslash\n{\"capsule_id\":\"c1\",\"type\":\"explain\",\"explanation\":\"ok\",\"evil\":true}\n```"},
		{"missing capsule_id", "```cloudslash\n{\"type\":\"explain\",\"explanation\":\"ok\"}\n```"},
		{"unknown action", "```cloudslash\n{\"capsule_id\":\"c1\",\"type\":\"propose_plan\",\"plan\":{\"items\":[{\"resource\":\"res-1\",\"action\":\"nuke\",\"reason\":\"bad\"}]}}\n```"},
		{"negative savings", "```cloudslash\n{\"capsule_id\":\"c1\",\"type\":\"propose_plan\",\"plan\":{\"items\":[{\"resource\":\"res-1\",\"action\":\"delete\",\"reason\":\"x\",\"est_monthly_savings\":-5}]}}\n```"},
		{"empty explanation", "```cloudslash\n{\"capsule_id\":\"c1\",\"type\":\"explain\",\"explanation\":\"   \"}\n```"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseResponse(tc.raw); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestUnknownCapsuleAndUnknownResourceWarning(t *testing.T) {
	baseDir := t.TempDir()
	if _, err := LoadMapping(baseDir, "cap_doesnotexist"); err == nil {
		t.Fatal("expected error for unknown capsule_id")
	}
	if _, err := LoadMapping(baseDir, "../etc/passwd"); err == nil {
		t.Fatal("expected path traversal rejection for capsule_id")
	}

	m := &Mapping{
		CapsuleID: "cap_1",
		Resources: map[string]string{
			"res-1": "crn:devi:aws:us-east-1:ec2:volume:123456789012:vol-1",
		},
	}
	resp := &Response{
		CapsuleID: "cap_1",
		Type:      TypeProposePlan,
		Plan: &ProposedPlan{
			Items: []ProposedAction{
				{Resource: "res-1", Action: "delete", Reason: "idle", EstMonthlySavings: 10},
				{Resource: "res-999", Action: "delete", Reason: "hallucinated", EstMonthlySavings: 999},
			},
		},
	}
	resolved, warnings, err := ResolvePlanItems(resp, m)
	if err != nil {
		t.Fatalf("ResolvePlanItems: %v", err)
	}
	if len(resolved) != 1 || resolved[0].CRN != m.Resources["res-1"] {
		t.Fatalf("unexpected resolved items: %+v", resolved)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "res-999") {
		t.Fatalf("expected warning for res-999, got %v", warnings)
	}
}

func TestSizeBudgetTruncation(t *testing.T) {
	g := graph.NewGraph()
	for i := 0; i < 40; i++ {
		c, _ := crn.Parse("crn:devi:aws:us-east-1:ec2:volume:123456789012:vol-" + strings.Repeat("a", 10) + string(rune('a'+i%26)) + string(rune('0'+i/26)))
		_ = g.AddNode(c, map[string]any{"tags": map[string]any{"team": "platform-engineering"}})
	}
	g.CloseAndWait()
	for n := range g.GetNodes() {
		n.Cost = 50
		n.IsWaste = true
		n.WasteReason = strings.Repeat("idle resource reason ", 4)
	}

	capMax := 1800
	capsule, _, err := BuildCapsule(g, CapsuleOptions{
		Question:  "Summarize top waste",
		CapsuleID: "cap_trunc",
		MaxChars:  capMax,
	})
	if err != nil {
		t.Fatal(err)
	}
	prompt := FormatCapsulePrompt(capsule)
	if !capsule.Truncated {
		t.Fatal("expected capsule.Truncated = true under tight budget")
	}
	if len(prompt) > capMax {
		t.Fatalf("prompt length %d exceeded budget %d", len(prompt), capMax)
	}
	if capsule.TotalFindings != 40 || len(capsule.Findings) >= 40 {
		t.Fatalf("expected partial findings with total=40, got len=%d total=%d", len(capsule.Findings), capsule.TotalFindings)
	}
}

func TestBuildChatURLAndFallback(t *testing.T) {
	u, fb, err := BuildChatURL("chatgpt", "hello world")
	if err != nil || fb || !strings.HasPrefix(u, "https://chatgpt.com/?q=hello") {
		t.Fatalf("chatgpt short: url=%q fb=%v err=%v", u, fb, err)
	}
	u, fb, err = BuildChatURL("claude", "hi")
	if err != nil || fb || !strings.HasPrefix(u, "https://claude.ai/new?q=") {
		t.Fatalf("claude short: url=%q fb=%v err=%v", u, fb, err)
	}
	u, fb, err = BuildChatURL("perplexity", "hi")
	if err != nil || fb || !strings.HasPrefix(u, "https://www.perplexity.ai/search?q=") {
		t.Fatalf("perplexity short: url=%q fb=%v err=%v", u, fb, err)
	}
	u, fb, err = BuildChatURL("gemini", "hi")
	if err != nil || !fb || u != "https://gemini.google.com/" {
		t.Fatalf("gemini fallback: url=%q fb=%v err=%v", u, fb, err)
	}
	// Oversized prompt triggers bare URL + clipboardFallback=true.
	longPrompt := strings.Repeat("a", MaxChatURLChars+100)
	u, fb, err = BuildChatURL("chatgpt", longPrompt)
	if err != nil || !fb || u != "https://chatgpt.com/" {
		t.Fatalf("chatgpt long fallback: url=%q fb=%v err=%v", u, fb, err)
	}
	if _, _, err := BuildChatURL("unknown-ai", "hi"); err == nil {
		t.Fatal("expected error for unsupported target")
	}
}

func TestExtractPluginBlocksAndSecurityRejections(t *testing.T) {
	valid := "Here is your plugin:\n\n" +
		"```cloudslash-plugin manifest.yaml\nname: \"cloudslash-plugin-demo\"\nversion: \"0.1.0\"\n```\n\n" +
		"```cloudslash-plugin filename=scan.py\n#!/usr/bin/env python3\nprint(\"{}\")\n```\n"

	files, err := ExtractPluginBlocks(valid)
	if err != nil {
		t.Fatalf("ExtractPluginBlocks valid: %v", err)
	}
	if len(files) != 2 || !strings.Contains(files["manifest.yaml"], "cloudslash-plugin-demo") || !strings.Contains(files["scan.py"], "python3") {
		t.Fatalf("unexpected extracted files: %+v", files)
	}

	// Reject path traversal, subdirectories, disallowed files, duplicates, missing header.
	bad := []struct {
		name string
		raw  string
	}{
		{"traversal", "```cloudslash-plugin ../evil.py\nprint(1)\n```"},
		{"subdir", "```cloudslash-plugin sub/scan.py\nprint(1)\n```"},
		{"backslash", "```cloudslash-plugin sub\\scan.py\nprint(1)\n```"},
		{"disallowed file", "```cloudslash-plugin exploit.sh\nrm -rf /\n```"},
		{"missing header", "```cloudslash-plugin\nprint(1)\n```"},
		{"duplicate", "```cloudslash-plugin scan.py\nprint(1)\n```\n```cloudslash-plugin scan.py\nprint(2)\n```"},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ExtractPluginBlocks(tc.raw); err == nil {
				t.Fatalf("expected rejection for %s, got nil", tc.name)
			}
		})
	}
}
