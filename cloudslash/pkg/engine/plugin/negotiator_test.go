// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package plugin

import (
	"context"
	"testing"

	pb "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
)

// mockProvider implements ProviderGetter for testing
type mockProvider struct {
	capabilities []*pb.Capability
	err          error
}

func (m *mockProvider) GetMetadata(ctx context.Context) (*pb.GetMetadataResponse, error) {
	if m.err != nil {
		return nil, m.err
	}
	return &pb.GetMetadataResponse{
		Capabilities: m.capabilities,
	}, nil
}

func TestNegotiate_Success(t *testing.T) {
	negotiator := NewCapabilityNegotiator("test-plugin")

	manifestCaps := []Capability{
		{Name: "discovery", Version: "1.0.0"},
		{Name: "remediation", Version: "1.0.0"},
	}

	runtimeCaps := []*pb.Capability{
		{Name: "discovery", Version: "1.0.0", Available: true},
		{Name: "remediation", Version: "1.0.0", Available: true},
		{Name: "extra", Version: "1.0.0", Available: true}, // Extra capability is fine
	}

	result, err := negotiator.Negotiate(manifestCaps, runtimeCaps)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !result.Successful {
		t.Errorf("expected successful negotiation, got errors: %v", result.Errors)
	}

	if len(result.MatchedCapabilities) != 2 {
		t.Errorf("expected 2 matched capabilities, got %d", len(result.MatchedCapabilities))
	}
}

func TestNegotiate_MissingCapability(t *testing.T) {
	negotiator := NewCapabilityNegotiator("test-plugin")

	manifestCaps := []Capability{
		{Name: "discovery", Version: "1.0.0"},
		{Name: "remediation", Version: "1.0.0"},
	}

	runtimeCaps := []*pb.Capability{
		{Name: "discovery", Version: "1.0.0", Available: true},
		// Missing remediation
	}

	result, err := negotiator.Negotiate(manifestCaps, runtimeCaps)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.Successful {
		t.Error("expected negotiation to fail")
	}

	if len(result.Errors) != 1 {
		t.Errorf("expected 1 error, got %d", len(result.Errors))
	}

	// Check error message format
	if result.Errors[0] != "expected 'remediation', not reported by runtime" {
		t.Errorf("unexpected error message: %s", result.Errors[0])
	}
}

func TestNegotiate_VersionMismatch(t *testing.T) {
	negotiator := NewCapabilityNegotiator("test-plugin")

	manifestCaps := []Capability{
		{Name: "discovery", Version: "2.0.0"},
	}

	runtimeCaps := []*pb.Capability{
		{Name: "discovery", Version: "1.0.0", Available: true},
	}

	result, err := negotiator.Negotiate(manifestCaps, runtimeCaps)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.Successful {
		t.Error("expected negotiation to fail")
	}

	if len(result.Errors) != 1 {
		t.Errorf("expected 1 error, got %d", len(result.Errors))
	}

	// Check error message format
	expectedError := "expected 'discovery' v2.0.0, runtime reported v1.0.0"
	if result.Errors[0] != expectedError {
		t.Errorf("unexpected error message: %s, expected: %s", result.Errors[0], expectedError)
	}
}

func TestNegotiate_DeprecatedCapability(t *testing.T) {
	negotiator := NewCapabilityNegotiator("test-plugin")

	manifestCaps := []Capability{
		{Name: "discovery", Version: "1.0.0"},
		{Name: "pricing", Version: "2.0.0", Deprecated: true},
	}

	runtimeCaps := []*pb.Capability{
		{Name: "discovery", Version: "1.0.0", Available: true},
		{Name: "pricing", Version: "2.0.0", Available: true},
	}

	result, err := negotiator.Negotiate(manifestCaps, runtimeCaps)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !result.Successful {
		t.Errorf("expected successful negotiation despite deprecated capability, got errors: %v", result.Errors)
	}

	if len(result.DeprecatedCapabilities) != 1 {
		t.Errorf("expected 1 deprecated capability, got %d", len(result.DeprecatedCapabilities))
	}

	if result.DeprecatedCapabilities[0] != "pricing" {
		t.Errorf("expected deprecated capability 'pricing', got '%s'", result.DeprecatedCapabilities[0])
	}
}

func TestNegotiate_EmptyManifest(t *testing.T) {
	negotiator := NewCapabilityNegotiator("test-plugin")

	manifestCaps := []Capability{}
	runtimeCaps := []*pb.Capability{
		{Name: "discovery", Version: "1.0.0", Available: true},
	}

	result, err := negotiator.Negotiate(manifestCaps, runtimeCaps)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !result.Successful {
		t.Error("expected successful negotiation with empty manifest")
	}

	if len(result.MatchedCapabilities) != 0 {
		t.Errorf("expected 0 matched capabilities, got %d", len(result.MatchedCapabilities))
	}
}

func TestNegotiate_EmptyRuntime(t *testing.T) {
	negotiator := NewCapabilityNegotiator("test-plugin")

	manifestCaps := []Capability{
		{Name: "discovery", Version: "1.0.0"},
	}
	runtimeCaps := []*pb.Capability{}

	result, err := negotiator.Negotiate(manifestCaps, runtimeCaps)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.Successful {
		t.Error("expected negotiation to fail with empty runtime")
	}

	if len(result.Errors) != 1 {
		t.Errorf("expected 1 error, got %d", len(result.Errors))
	}
}

func TestNegotiateWithProvider_Success(t *testing.T) {
	negotiator := NewCapabilityNegotiator("test-plugin")

	manifestCaps := []Capability{
		{Name: "discovery", Version: "1.0.0"},
	}

	provider := &mockProvider{
		capabilities: []*pb.Capability{
			{Name: "discovery", Version: "1.0.0", Available: true},
		},
	}

	result, err := negotiator.NegotiateWithProvider(manifestCaps, provider, context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !result.Successful {
		t.Errorf("expected successful negotiation, got errors: %v", result.Errors)
	}
}

func TestNegotiateWithProvider_GetMetadataError(t *testing.T) {
	negotiator := NewCapabilityNegotiator("test-plugin")

	manifestCaps := []Capability{
		{Name: "discovery", Version: "1.0.0"},
	}

	provider := &mockProvider{
		err: context.DeadlineExceeded,
	}

	result, err := negotiator.NegotiateWithProvider(manifestCaps, provider, context.Background())
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	// When GetMetadata fails, result should be nil too
	if result != nil {
		t.Error("expected nil result when GetMetadata fails")
	}
}

func TestNegotiationResult_Error(t *testing.T) {
	result := &NegotiationResult{
		Successful: true,
		Errors:     []string{},
	}

	if result.Error() != "" {
		t.Error("expected empty error string for successful result")
	}

	if result.Err() != nil {
		t.Error("expected nil error for successful result")
	}

	result.Successful = false
	result.Errors = []string{
		"expected 'discovery' v2.0, runtime reported v1.0",
		"expected 'remediation', not reported by runtime",
	}

	errMsg := result.Error()
	if errMsg == "" {
		t.Error("expected non-empty error string for failed result")
	}

	err := result.Err()
	if err == nil {
		t.Fatal("expected non-nil error for failed result")
	}

	// Check error message format matches ticket spec
	expectedSubstring := "expected 'discovery' v2.0"
	if !contains(errMsg, expectedSubstring) {
		t.Errorf("error message should contain '%s', got: %s", expectedSubstring, errMsg)
	}
}

func TestNegotiationResult_MultipleErrors(t *testing.T) {
	negotiator := NewCapabilityNegotiator("aws")

	manifestCaps := []Capability{
		{Name: "discovery", Version: "2.0"},
		{Name: "remediation", Version: "1.0"},
		{Name: "pricing", Version: "1.0"},
	}

	runtimeCaps := []*pb.Capability{
		{Name: "discovery", Version: "1.0", Available: true}, // Version mismatch
		// Missing remediation and pricing
	}

	result, err := negotiator.Negotiate(manifestCaps, runtimeCaps)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.Successful {
		t.Error("expected negotiation to fail")
	}

	if len(result.Errors) != 3 {
		t.Errorf("expected 3 errors, got %d", len(result.Errors))
	}

	// Verify we have all error types
	hasVersionMismatch := false
	hasMissingRemediation := false
	hasMissingPricing := false

	for _, e := range result.Errors {
		if contains(e, "discovery") && contains(e, "v2.0") && contains(e, "v1.0") {
			hasVersionMismatch = true
		}
		if contains(e, "remediation") && contains(e, "not reported by runtime") {
			hasMissingRemediation = true
		}
		if contains(e, "pricing") && contains(e, "not reported by runtime") {
			hasMissingPricing = true
		}
	}

	if !hasVersionMismatch {
		t.Error("expected version mismatch error for discovery")
	}
	if !hasMissingRemediation {
		t.Error("expected missing remediation error")
	}
	if !hasMissingPricing {
		t.Error("expected missing pricing error")
	}
}

// Helper function to check if a string contains a substring
func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > 0 && containsStr(s, substr))
}

func containsStr(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

func TestNegotiateRejectsUnavailableRuntimeCapability(t *testing.T) {
	result, err := NewCapabilityNegotiator("discovery-only").Negotiate([]Capability{{Name: "remediation", Version: "1.0.0"}}, []*pb.Capability{nil, {Name: "remediation", Version: "1.0.0", Available: false}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Successful || len(result.MatchedCapabilities) != 0 {
		t.Fatal("unavailable runtime operation accepted")
	}
}
