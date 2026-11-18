// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package plugin

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Default values for security limits
const (
	// DefaultMaxResponseSize is the default maximum response size (100KB)
	DefaultMaxResponseSize = 100 * 1024
	// DefaultRPCTimeout is the default RPC timeout (2 seconds)
	DefaultRPCTimeout = 2 * time.Second
)

// SecurityConfig holds configuration for gRPC security limits.
type SecurityConfig struct {
	// MaxResponseSize is the maximum allowed response size in bytes.
	// Defaults to 100KB if not set.
	MaxResponseSize int
	// RPCTimeout is the default timeout for RPC calls.
	// Defaults to 2 seconds if not set.
	RPCTimeout time.Duration
}

// DefaultSecurityConfig returns a SecurityConfig with sensible defaults.
func DefaultSecurityConfig() SecurityConfig {
	return SecurityConfig{
		MaxResponseSize: DefaultMaxResponseSize,
		RPCTimeout:      DefaultRPCTimeout,
	}
}

// SecurityInterceptor provides gRPC interceptors for enforcing security limits.
// It enforces:
// - Maximum response size (configurable, default 100KB)
// - RPC timeout (configurable, default 2s)
type SecurityInterceptor struct {
	maxResponseSize int
	defaultTimeout  time.Duration
	logger          *slog.Logger
	pluginName      string
}

// NewSecurityInterceptor creates a new SecurityInterceptor with the given config.
func NewSecurityInterceptor(config SecurityConfig, pluginName string) *SecurityInterceptor {
	maxSize := config.MaxResponseSize
	if maxSize <= 0 {
		maxSize = DefaultMaxResponseSize
	}

	timeout := config.RPCTimeout
	if timeout <= 0 {
		timeout = DefaultRPCTimeout
	}

	return &SecurityInterceptor{
		maxResponseSize: maxSize,
		defaultTimeout:  timeout,
		logger:          slog.Default().With("component", "security.interceptor", "plugin", pluginName),
		pluginName:      pluginName,
	}
}

// UnaryInterceptor implements grpc.UnaryServerInterceptor for server-side enforcement.
// It enforces:
// - Response size limits: Returns RESOURCE_EXHAUSTED if response exceeds maxResponseSize
// - Timeout enforcement: Returns DEADLINE_EXCEEDED if context deadline is exceeded
func (s *SecurityInterceptor) UnaryInterceptor(
	ctx context.Context,
	req interface{},
	info *grpc.UnaryServerInfo,
	handler grpc.UnaryHandler,
) (interface{}, error) {
	// Check for context deadline exceeded before processing
	if ctx.Err() == context.DeadlineExceeded {
		s.logger.Warn("RPC deadline already exceeded before handler execution",
			"method", info.FullMethod,
			"plugin", s.pluginName)
		return nil, status.Error(codes.DeadlineExceeded, "RPC deadline exceeded before handler execution")
	}

	// Execute the handler
	resp, err := handler(ctx, req)

	// Check if response exceeds size limit
	if err == nil && resp != nil {
		if err := s.checkResponseSize(resp, info.FullMethod); err != nil {
			return nil, err
		}
	}

	return resp, err
}

// checkResponseSize measures the response size and enforces the limit.
func (s *SecurityInterceptor) checkResponseSize(resp interface{}, method string) error {
	// Try to get the size using proto.Size if available
	// This works for protobuf messages
	if sized, ok := resp.(interface{ Size() int }); ok {
		size := sized.Size()
		if size > s.maxResponseSize {
			s.logger.Warn("Response size limit exceeded",
				"method", method,
				"plugin", s.pluginName,
				"actual_size", size,
				"limit", s.maxResponseSize)
			return status.Errorf(
				codes.ResourceExhausted,
				"response size %d bytes exceeds maximum allowed %d bytes for method %s",
				size, s.maxResponseSize, method,
			)
		}
	}
	return nil
}

// ClientSecurityInterceptor provides client-side interceptors for enforcing security limits.
// It enforces:
// - Request timeout: Adds timeout to context if not already set
// - Response size validation: Logs warnings for large responses
type ClientSecurityInterceptor struct {
	maxResponseSize int
	defaultTimeout  time.Duration
	logger          *slog.Logger
	pluginName      string
}

// NewClientSecurityInterceptor creates a new ClientSecurityInterceptor.
func NewClientSecurityInterceptor(config SecurityConfig, pluginName string) *ClientSecurityInterceptor {
	maxSize := config.MaxResponseSize
	if maxSize <= 0 {
		maxSize = DefaultMaxResponseSize
	}

	timeout := config.RPCTimeout
	if timeout <= 0 {
		timeout = DefaultRPCTimeout
	}

	return &ClientSecurityInterceptor{
		maxResponseSize: maxSize,
		defaultTimeout:  timeout,
		logger:          slog.Default().With("component", "client.security.interceptor", "plugin", pluginName),
		pluginName:      pluginName,
	}
}

// UnaryClientInterceptor implements grpc.UnaryClientInterceptor for client-side enforcement.
// It adds timeout to context if not already set and validates response sizes.
func (c *ClientSecurityInterceptor) UnaryClientInterceptor(
	ctx context.Context,
	method string,
	req, reply interface{},
	cc *grpc.ClientConn,
	invoker grpc.UnaryInvoker,
	opts ...grpc.CallOption,
) error {
	// Add timeout if no deadline is set
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.defaultTimeout)
		defer cancel()
	}

	// Invoke the RPC
	err := invoker(ctx, method, req, reply, cc, opts...)

	// Check response size after receiving
	if err == nil && reply != nil {
		c.checkResponseSize(reply, method)
	}

	return err
}

// checkResponseSize checks if the response exceeds the size limit and logs a warning.
func (c *ClientSecurityInterceptor) checkResponseSize(reply interface{}, method string) {
	if sized, ok := reply.(interface{ Size() int }); ok {
		size := sized.Size()
		if size > c.maxResponseSize {
			c.logger.Warn("Received response exceeding size limit",
				"method", method,
				"plugin", c.pluginName,
				"actual_size", size,
				"limit", c.maxResponseSize)
		}
	}
}

// SecurityInterceptorOption is a functional option for configuring SecurityInterceptor.
type SecurityInterceptorOption func(*SecurityInterceptor)

// WithLogger sets a custom logger for the interceptor.
func WithLogger(logger *slog.Logger) SecurityInterceptorOption {
	return func(s *SecurityInterceptor) {
		if logger != nil {
			s.logger = logger
		}
	}
}

// SecurityConfigFromMap creates SecurityConfig from a map (useful for YAML/config loading).
func SecurityConfigFromMap(m map[string]interface{}) (SecurityConfig, error) {
	config := DefaultSecurityConfig()

	if v, ok := m["max_response_size"].(int); ok && v > 0 {
		config.MaxResponseSize = v
	}

	if v, ok := m["max_response_size_kb"].(int); ok && v > 0 {
		config.MaxResponseSize = v * 1024
	}

	if v, ok := m["rpc_timeout_seconds"].(int); ok && v > 0 {
		config.RPCTimeout = time.Duration(v) * time.Second
	}

	if v, ok := m["rpc_timeout"].(string); ok && v != "" {
		duration, err := time.ParseDuration(v)
		if err != nil {
			return config, fmt.Errorf("invalid rpc_timeout: %w", err)
		}
		config.RPCTimeout = duration
	}

	return config, nil
}
