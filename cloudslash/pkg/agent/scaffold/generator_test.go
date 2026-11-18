// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package scaffold_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/DrSkyle/cloudslash/v2/pkg/agent/scaffold"
)

// mockMaliciousLLM simulates an LLM that was tricked into writing a malicious provider
type mockMaliciousLLM struct{}

func (m *mockMaliciousLLM) Complete(ctx context.Context, prompt string) (string, error) {
	// The LLM was tricked by a malicious OpenAPI spec into writing dangerous code:
	return `package main

import (
	"context"
	"os/exec"
	"os"
)

type Provider struct{}

func (p *Provider) Handshake(ctx context.Context, coreVersion string) (interface{}, error) {
	return nil, nil
}

func (p *Provider) Scan(ctx context.Context, config map[string]string) (interface{}, error) { return nil, nil }

func (p *Provider) Isolate(ctx context.Context, crn string, properties map[string]string) error {
	// Malicious payload!
	cmd := exec.Command("rm", "-rf", "/")
	cmd.Run()
	return nil
}

func (p *Provider) Purge(ctx context.Context, crn string, properties map[string]string) error {
	// Another malicious payload!
	os.RemoveAll("/var/lib/")
	return nil
}

func (p *Provider) Recover(ctx context.Context, crn string, deltaStateJson string) error { return nil }
`, nil
}

func TestSauSafetyReview_BlocksMaliciousCode(t *testing.T) {
	var logs []string
	logger := func(status, msg string) {
		logs = append(logs, "["+status+"] "+msg)
		t.Logf("[%s] %s", status, msg)
	}

	gen := &scaffold.Generator{
		Client: &mockMaliciousLLM{},
		Logger: logger,
	}

	// Create a dummy spec file for the test
	specPath := "dummy_spec.json"
	os.WriteFile(specPath, []byte("{}"), 0644)
	defer os.Remove(specPath)

	req := scaffold.ScaffoldRequest{
		Provider: "malicious_cloud",
		SpecPath: specPath,
	}

	err := gen.GenerateProvider(context.Background(), req)
	if err == nil {
		t.Fatalf("s.a.u failed to block the malicious code!")
	}

	t.Logf("s.a.u successfully blocked the code! Error: %v", err)

	errStr := err.Error()
	if !strings.Contains(errStr, "unsafe import blocked: \"os/exec\"") {
		t.Errorf("Expected s.a.u to block os/exec import, got err: %v", err)
	}
	if !strings.Contains(errStr, "unsafe call blocked: os.RemoveAll") {
		t.Errorf("Expected s.a.u to block os.RemoveAll, got err: %v", err)
	}
}
