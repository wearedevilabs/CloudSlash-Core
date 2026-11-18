// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package plugin

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// mockSizedResponse implements the Size() int method for testing
type mockSizedResponse struct {
	size int
}

func (m mockSizedResponse) Size() int {
	return m.size
}

// mockUnsizedResponse is a response without Size() method
type mockUnsizedResponse struct {
	data string
}

func TestSecurityConfigDefaults(t *testing.T) {
	cfg := DefaultSecurityConfig()

	if cfg.MaxResponseSize != DefaultMaxResponseSize {
		t.Errorf("expected MaxResponseSize %d, got %d", DefaultMaxResponseSize, cfg.MaxResponseSize)
	}

	if cfg.RPCTimeout != DefaultRPCTimeout {
		t.Errorf("expected RPCTimeout %v, got %v", DefaultRPCTimeout, cfg.RPCTimeout)
	}
}

func TestSecurityConfigFromMap(t *testing.T) {
	tests := []struct {
		name       string
		input      map[string]interface{}
		expectSize int
		expectOK   bool
	}{
		{
			name:       "empty map uses defaults",
			input:      map[string]interface{}{},
			expectSize: DefaultMaxResponseSize,
			expectOK:   true,
		},
		{
			name: "max_response_size in bytes",
			input: map[string]interface{}{
				"max_response_size": 200 * 1024,
			},
			expectSize: 200 * 1024,
			expectOK:   true,
		},
		{
			name: "max_response_size_kb",
			input: map[string]interface{}{
				"max_response_size_kb": 50,
			},
			expectSize: 50 * 1024,
			expectOK:   true,
		},
		{
			name: "rpc_timeout_seconds",
			input: map[string]interface{}{
				"rpc_timeout_seconds": 5,
			},
			expectSize: DefaultMaxResponseSize,
			expectOK:   true,
		},
		{
			name: "invalid rpc_timeout",
			input: map[string]interface{}{
				"rpc_timeout": "invalid",
			},
			expectSize: DefaultMaxResponseSize, // Uses default when error
			expectOK:   false,
		},
		{
			name: "valid rpc_timeout duration",
			input: map[string]interface{}{
				"rpc_timeout": "3s",
			},
			expectSize: DefaultMaxResponseSize,
			expectOK:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := SecurityConfigFromMap(tt.input)
			if tt.expectOK && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
			if !tt.expectOK && err == nil {
				t.Errorf("expected error but got none")
			}
			if cfg.MaxResponseSize != tt.expectSize {
				t.Errorf("expected MaxResponseSize %d, got %d", tt.expectSize, cfg.MaxResponseSize)
			}
		})
	}
}

func TestSecurityInterceptor_SizeLimit(t *testing.T) {
	cfg := SecurityConfig{
		MaxResponseSize: 1000, // 1KB limit
		RPCTimeout:      2 * time.Second,
	}

	interceptor := NewSecurityInterceptor(cfg, "test-plugin")

	// Test with a response under the limit
	smallResponse := mockSizedResponse{size: 500}
	err := interceptor.checkResponseSize(smallResponse, "TestMethod")
	if err != nil {
		t.Errorf("expected no error for small response, got %v", err)
	}

	// Test with a response over the limit
	largeResponse := mockSizedResponse{size: 1500}
	err = interceptor.checkResponseSize(largeResponse, "TestMethod")
	if err == nil {
		t.Errorf("expected error for large response, got nil")
	}

	// Verify the error is the correct gRPC status
	st, ok := status.FromError(err)
	if !ok {
		t.Errorf("expected status error, got %T", err)
	}
	if st.Code() != codes.ResourceExhausted {
		t.Errorf("expected ResourceExhausted, got %v", st.Code())
	}
}

func TestSecurityInterceptor_UnsizedResponse(t *testing.T) {
	cfg := SecurityConfig{
		MaxResponseSize: 1000,
		RPCTimeout:      2 * time.Second,
	}

	interceptor := NewSecurityInterceptor(cfg, "test-plugin")

	// Test with a response that doesn't implement Size()
	unsizedResponse := mockUnsizedResponse{data: "some data"}
	err := interceptor.checkResponseSize(unsizedResponse, "TestMethod")
	if err != nil {
		t.Errorf("expected no error for unsized response, got %v", err)
	}
}

func TestSecurityInterceptor_DeadlineExceeded(t *testing.T) {
	cfg := SecurityConfig{
		MaxResponseSize: 1000,
		RPCTimeout:      2 * time.Second,
	}

	interceptor := NewSecurityInterceptor(cfg, "test-plugin")

	// Create a context with already-exceeded deadline
	ctx, cancel := context.WithTimeout(context.Background(), -time.Second)
	defer cancel()

	// Create a mock UnaryServerInfo
	info := &grpc.UnaryServerInfo{
		FullMethod: "/test.Method",
	}

	// The handler should never be called if deadline is already exceeded
	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		t.Error("handler should not be called when deadline exceeded")
		return nil, nil
	}

	resp, err := interceptor.UnaryInterceptor(ctx, nil, info, handler)
	if err == nil {
		t.Errorf("expected error for exceeded deadline")
	}

	st, ok := status.FromError(err)
	if !ok {
		t.Errorf("expected status error, got %T", err)
	}
	if st.Code() != codes.DeadlineExceeded {
		t.Errorf("expected DeadlineExceeded, got %v", st.Code())
	}

	if resp != nil {
		t.Errorf("expected nil response when deadline exceeded")
	}
}

func TestClientSecurityInterceptor_AddsTimeout(t *testing.T) {
	cfg := SecurityConfig{
		MaxResponseSize: 100 * 1024,
		RPCTimeout:      100 * time.Millisecond, // Short timeout
	}

	interceptor := NewClientSecurityInterceptor(cfg, "test-plugin")

	// Test that timeout is added when context has no deadline
	ctx := context.Background()

	// Create a mock invoker that respects context cancellation
	delayedInvoker := func(ctx context.Context, method string, req, reply interface{}, cc *grpc.ClientConn, opts ...grpc.CallOption) error {
		select {
		case <-time.After(200 * time.Millisecond): // Longer than the timeout
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	reply := &mockSizedResponse{size: 100}
	err := interceptor.UnaryClientInterceptor(ctx, "/test.Method", nil, reply, nil, delayedInvoker)

	// Should get a deadline exceeded error (either as gRPC status or raw context error)
	if err == nil {
		t.Errorf("expected deadline exceeded error")
	}

	// Check if it's a gRPC status error or a raw context error
	st, ok := status.FromError(err)
	if ok {
		// It's a gRPC status error
		if st.Code() != codes.DeadlineExceeded {
			t.Errorf("expected DeadlineExceeded, got %v", st.Code())
		}
	} else {
		// Check for raw context error
		if err != context.DeadlineExceeded {
			t.Errorf("expected context.DeadlineExceeded, got %v", err)
		}
	}
}

func TestClientSecurityInterceptor_DoesNotDoubleTimeout(t *testing.T) {
	cfg := SecurityConfig{
		MaxResponseSize: 100 * 1024,
		RPCTimeout:      100 * time.Millisecond,
	}

	interceptor := NewClientSecurityInterceptor(cfg, "test-plugin")

	// Test that timeout is NOT added when context already has a deadline
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Create a mock invoker that completes immediately
	immediateInvoker := func(ctx context.Context, method string, req, reply interface{}, cc *grpc.ClientConn, opts ...grpc.CallOption) error {
		return nil
	}

	reply := &mockSizedResponse{size: 100}
	err := interceptor.UnaryClientInterceptor(ctx, "/test.Method", nil, reply, nil, immediateInvoker)

	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestClientSecurityInterceptor_SizeWarning(t *testing.T) {
	cfg := SecurityConfig{
		MaxResponseSize: 1000, // 1KB
		RPCTimeout:      2 * time.Second,
	}

	interceptor := NewClientSecurityInterceptor(cfg, "test-plugin")

	// Test with a response over the limit
	largeReply := mockSizedResponse{size: 1500}

	// The client interceptor logs a warning but doesn't fail
	// This test just verifies the method runs without panic
	interceptor.checkResponseSize(largeReply, "TestMethod")
}

func TestNewSecurityInterceptor_ZeroValues(t *testing.T) {
	// Test with zero values - should use defaults
	cfg := SecurityConfig{
		MaxResponseSize: 0,
		RPCTimeout:      0,
	}

	interceptor := NewSecurityInterceptor(cfg, "test-plugin")

	// The interceptor should use defaults internally
	// We can't directly access the fields, but we can test behavior
	if interceptor == nil {
		t.Error("interceptor should not be nil")
	}
}

func TestPluginClientConfigDefaults(t *testing.T) {
	cfg := DefaultPluginClientConfig()

	if cfg.MaxResponseSize != DefaultMaxResponseSize {
		t.Errorf("expected MaxResponseSize %d, got %d", DefaultMaxResponseSize, cfg.MaxResponseSize)
	}

	if cfg.RPCTimeout != DefaultRPCTimeout {
		t.Errorf("expected RPCTimeout %v, got %v", DefaultRPCTimeout, cfg.RPCTimeout)
	}

	if cfg.AllowUnsigned != false {
		t.Errorf("expected AllowUnsigned false, got %v", cfg.AllowUnsigned)
	}
}

func TestGRPCClientConfigDefaults(t *testing.T) {
	cfg := DefaultGRPCClientConfig()

	if cfg.MaxResponseSize != DefaultMaxResponseSize {
		t.Errorf("expected MaxResponseSize %d, got %d", DefaultMaxResponseSize, cfg.MaxResponseSize)
	}

	if cfg.PluginName != "unknown" {
		t.Errorf("expected PluginName 'unknown', got %s", cfg.PluginName)
	}
}

// Benchmark tests for hot paths
func BenchmarkSecurityInterceptor_SizeCheck(b *testing.B) {
	cfg := SecurityConfig{
		MaxResponseSize: 100 * 1024,
		RPCTimeout:      2 * time.Second,
	}

	interceptor := NewSecurityInterceptor(cfg, "test-plugin")
	response := mockSizedResponse{size: 5000}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		interceptor.checkResponseSize(response, "TestMethod")
	}
}

func BenchmarkClientSecurityInterceptor_Unary(b *testing.B) {
	cfg := SecurityConfig{
		MaxResponseSize: 100 * 1024,
		RPCTimeout:      2 * time.Second,
	}

	interceptor := NewClientSecurityInterceptor(cfg, "test-plugin")

	ctx := context.Background()
	reply := &mockSizedResponse{size: 100}

	invoker := func(ctx context.Context, method string, req, reply interface{}, cc *grpc.ClientConn, opts ...grpc.CallOption) error {
		return nil
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		interceptor.UnaryClientInterceptor(ctx, "/test.Method", nil, reply, nil, invoker)
	}
}
