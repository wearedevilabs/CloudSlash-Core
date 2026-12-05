// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"log/slog"
)

func TestIsRetryableError(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		expected bool
	}{
		{
			name:     "nil error",
			err:      nil,
			expected: false,
		},
		{
			name:     "authentication error",
			err:      errors.New("authentication failed"),
			expected: false,
		},
		{
			name:     "access denied error",
			err:      errors.New("access denied to resource"),
			expected: false,
		},
		{
			name:     "permission denied error",
			err:      errors.New("permission denied"),
			expected: false,
		},
		{
			name:     "unauthorized error",
			err:      errors.New("unauthorized request"),
			expected: false,
		},
		{
			name:     "forbidden error",
			err:      errors.New("request is forbidden"),
			expected: false,
		},
		{
			name:     "invalid credentials",
			err:      errors.New("invalid credentials provided"),
			expected: false,
		},
		{
			name:     "unusable provider credentials",
			err:      errors.New("rpc error: code = Unknown desc = credentials are not usable — reauthenticate and retry"),
			expected: false,
		},
		{
			name:     "missing provider token",
			err:      errors.New("rpc error: code = Unknown desc = token is required"),
			expected: false,
		},
		{
			name:     "cached credentials refresh failure",
			err:      errors.New("failed to refresh cached credentials"),
			expected: false,
		},
		{
			name:     "malformed request",
			err:      errors.New("malformed request"),
			expected: false,
		},
		{
			name:     "invalid parameter",
			err:      errors.New("invalid parameter value"),
			expected: false,
		},
		{
			name:     "context canceled",
			err:      context.Canceled,
			expected: false,
		},
		{
			name:     "context deadline exceeded",
			err:      context.DeadlineExceeded,
			expected: false,
		},
		{
			name:     "throttling error",
			err:      errors.New("request throttled"),
			expected: true,
		},
		{
			name:     "rate exceeded error",
			err:      errors.New("rate limit exceeded"),
			expected: true,
		},
		{
			name:     "too many requests",
			err:      errors.New("too many requests"),
			expected: true,
		},
		{
			name:     "timeout error",
			err:      errors.New("connection timeout"),
			expected: true,
		},
		{
			name:     "connection error",
			err:      errors.New("connection refused"),
			expected: true,
		},
		{
			name:     "temporary error",
			err:      errors.New("temporary failure"),
			expected: true,
		},
		{
			name:     "service unavailable",
			err:      errors.New("service temporarily unavailable"),
			expected: true,
		},
		{
			name:     "internal error",
			err:      errors.New("internal server error"),
			expected: true,
		},
		{
			name:     "try again",
			err:      errors.New("please try again"),
			expected: true,
		},
		{
			name:     "retry suggested",
			err:      errors.New("retry after some time"),
			expected: true,
		},
		{
			name:     "backoff error",
			err:      errors.New("backoff required"),
			expected: true,
		},
		{
			name:     "generic error (assumed retryable)",
			err:      errors.New("something went wrong"),
			expected: true,
		},
		{
			name:     "network error (assumed retryable)",
			err:      errors.New("network unreachable"),
			expected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := IsRetryableError(tt.err)
			if result != tt.expected {
				t.Errorf("IsRetryableError(%v) = %v, expected %v", tt.err, result, tt.expected)
			}
		})
	}
}

func TestIsRetryableError_CaseInsensitive(t *testing.T) {
	// Test that error matching is case-insensitive
	tests := []struct {
		name     string
		err      error
		expected bool
	}{
		{
			name:     "uppercase authentication",
			err:      errors.New("AUTHENTICATION FAILED"),
			expected: false,
		},
		{
			name:     "mixed case throttling",
			err:      errors.New("Request Throttled"),
			expected: true,
		},
		{
			name:     "lowercase permission denied",
			err:      errors.New("permission denied"),
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := IsRetryableError(tt.err)
			if result != tt.expected {
				t.Errorf("IsRetryableError(%v) = %v, expected %v", tt.err, result, tt.expected)
			}
		})
	}
}

func TestRetryWithBackoff_SuccessFirstTry(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(&discardWriter{}, nil))
	config := RetryConfig{
		Attempts: 3,
		Backoff:  []time.Duration{10 * time.Millisecond, 20 * time.Millisecond, 50 * time.Millisecond},
	}

	callCount := 0
	scanFunc := func() error {
		callCount++
		return nil // Success on first try
	}

	result := retryWithBackoff(context.Background(), "aws", "us-east-1", scanFunc, logger, config)

	if result.Error != nil {
		t.Errorf("Expected no error, got %v", result.Error)
	}
	if result.Retries != 0 {
		t.Errorf("Expected 0 retries, got %d", result.Retries)
	}
	if callCount != 1 {
		t.Errorf("Expected 1 call, got %d", callCount)
	}
}

func TestRetryWithBackoff_SuccessAfterRetry(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(&discardWriter{}, nil))
	config := RetryConfig{
		Attempts: 3,
		Backoff:  []time.Duration{10 * time.Millisecond, 20 * time.Millisecond, 50 * time.Millisecond},
	}

	callCount := 0
	scanFunc := func() error {
		callCount++
		if callCount < 3 {
			return errors.New("temporary error, please retry")
		}
		return nil // Success on third try
	}

	result := retryWithBackoff(context.Background(), "aws", "us-east-1", scanFunc, logger, config)

	if result.Error != nil {
		t.Errorf("Expected no error, got %v", result.Error)
	}
	if result.Retries != 2 {
		t.Errorf("Expected 2 retries, got %d", result.Retries)
	}
	if callCount != 3 {
		t.Errorf("Expected 3 calls, got %d", callCount)
	}
}

func TestRetryWithBackoff_FinalFailure(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(&discardWriter{}, nil))
	config := RetryConfig{
		Attempts: 2,
		Backoff:  []time.Duration{10 * time.Millisecond, 20 * time.Millisecond},
	}

	callCount := 0
	scanFunc := func() error {
		callCount++
		return errors.New("temporary error, please retry")
	}

	result := retryWithBackoff(context.Background(), "aws", "us-east-1", scanFunc, logger, config)

	if result.Error == nil {
		t.Error("Expected error, got nil")
	}
	if result.Retries != 2 {
		t.Errorf("Expected 2 retries, got %d", result.Retries)
	}
	// Should be called attempts + 1 times (initial + retries)
	if callCount != 3 {
		t.Errorf("Expected 3 calls, got %d", callCount)
	}
}

func TestRetryWithBackoff_NonRetryableError(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(&discardWriter{}, nil))
	config := RetryConfig{
		Attempts: 3,
		Backoff:  []time.Duration{10 * time.Millisecond, 20 * time.Millisecond, 50 * time.Millisecond},
	}

	callCount := 0
	scanFunc := func() error {
		callCount++
		return errors.New("authentication failed")
	}

	result := retryWithBackoff(context.Background(), "aws", "us-east-1", scanFunc, logger, config)

	if result.Error == nil {
		t.Error("Expected error, got nil")
	}
	// Should not retry on auth errors
	if callCount != 1 {
		t.Errorf("Expected 1 call (no retry), got %d", callCount)
	}
	if result.Retries != 0 {
		t.Errorf("Expected 0 retries (no retry), got %d", result.Retries)
	}
}

func TestRetryWithBackoff_ContextCancellation(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(&discardWriter{}, nil))
	config := RetryConfig{
		Attempts: 3,
		Backoff:  []time.Duration{100 * time.Millisecond, 200 * time.Millisecond, 500 * time.Millisecond},
	}

	ctx, cancel := context.WithCancel(context.Background())

	scanFunc := func() error {
		return errors.New("temporary error")
	}

	// Cancel context immediately
	cancel()

	result := retryWithBackoff(ctx, "aws", "us-east-1", scanFunc, logger, config)

	if result.Error != context.Canceled {
		t.Errorf("Expected context.Canceled error, got %v", result.Error)
	}
}

func TestRetryWithBackoff_ContextTimeoutDuringRetry(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(&discardWriter{}, nil))
	config := RetryConfig{
		Attempts: 3,
		Backoff:  []time.Duration{1 * time.Second, 2 * time.Second, 5 * time.Second},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	callCount := 0
	scanFunc := func() error {
		callCount++
		return errors.New("temporary error")
	}

	result := retryWithBackoff(ctx, "aws", "us-east-1", scanFunc, logger, config)

	// Should have been cancelled during first retry wait
	if result.Error != context.DeadlineExceeded && result.Error != context.Canceled {
		t.Errorf("Expected context error, got %v", result.Error)
	}
	// Should have tried at least once
	if callCount < 1 {
		t.Errorf("Expected at least 1 call, got %d", callCount)
	}
}

type discardWriter struct{}

func (d *discardWriter) Write(p []byte) (n int, err error) {
	return len(p), nil
}

func TestDefaultRetryConfig(t *testing.T) {
	config := DefaultRetryConfig()

	if config.Attempts != 3 {
		t.Errorf("Expected 3 attempts, got %d", config.Attempts)
	}
	if len(config.Backoff) != 3 {
		t.Errorf("Expected 3 backoff durations, got %d", len(config.Backoff))
	}
	if config.Backoff[0] != 1*time.Second {
		t.Errorf("Expected first backoff to be 1s, got %v", config.Backoff[0])
	}
	if config.Backoff[1] != 2*time.Second {
		t.Errorf("Expected second backoff to be 2s, got %v", config.Backoff[1])
	}
	if config.Backoff[2] != 5*time.Second {
		t.Errorf("Expected third backoff to be 5s, got %v", config.Backoff[2])
	}
}

func TestRetryFromParallelConfig(t *testing.T) {
	// Test with default config
	parallelConfig := ParallelConfig{}
	retryConfig := RetryFromParallelConfig(parallelConfig)

	if retryConfig.Attempts != 3 {
		t.Errorf("Expected 3 attempts, got %d", retryConfig.Attempts)
	}

	// Test with custom config
	parallelConfig = ParallelConfig{
		RetryAttempts: 5,
		RetryBackoff:  []time.Duration{100 * time.Millisecond, 200 * time.Millisecond},
	}
	retryConfig = RetryFromParallelConfig(parallelConfig)

	if retryConfig.Attempts != 5 {
		t.Errorf("Expected 5 attempts, got %d", retryConfig.Attempts)
	}
	if len(retryConfig.Backoff) != 2 {
		t.Errorf("Expected 2 backoff durations, got %d", len(retryConfig.Backoff))
	}
	if retryConfig.Backoff[0] != 100*time.Millisecond {
		t.Errorf("Expected first backoff to be 100ms, got %v", retryConfig.Backoff[0])
	}
}

func TestRetryWithBackoff_ExcessBackoffUsesLast(t *testing.T) {
	// Test that when attempts exceed configured backoff, we use the last backoff
	logger := slog.New(slog.NewTextHandler(&discardWriter{}, nil))
	config := RetryConfig{
		Attempts: 5,
		Backoff:  []time.Duration{10 * time.Millisecond, 20 * time.Millisecond},
	}

	callCount := 0
	scanFunc := func() error {
		callCount++
		return errors.New("temporary error")
	}

	result := retryWithBackoff(context.Background(), "aws", "us-east-1", scanFunc, logger, config)

	if result.Error == nil {
		t.Error("Expected error, got nil")
	}
	// Should have been called 6 times (initial + 5 retries)
	if callCount != 6 {
		t.Errorf("Expected 6 calls, got %d", callCount)
	}
	if result.Retries != 5 {
		t.Errorf("Expected 5 retries, got %d", result.Retries)
	}
}
