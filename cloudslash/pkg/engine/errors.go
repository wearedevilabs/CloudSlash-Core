// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package engine

import (
	"context"
	"errors"
	"strings"
)

// ProviderError wraps provider-specific errors with CloudSlash classification
type ProviderError struct {
	Provider  string
	Code      string
	Message   string
	Retryable bool
	Err       error
}

// Sentinel errors for error classification
var (
	// Authentication errors - NOT retryable
	ErrAuthFailed   = errors.New("authentication failed")
	ErrForbidden    = errors.New("forbidden")
	ErrTokenExpired = errors.New("token expired")
	ErrUnauthorized = errors.New("unauthorized")

	// Validation errors - NOT retryable
	ErrInvalidParameter = errors.New("invalid parameter")
	ErrMalformedRequest = errors.New("malformed request")
	ErrNotFound         = errors.New("not found")

	// Rate limit errors - RETRYABLE
	ErrRateLimited = errors.New("rate limited")

	// Transient errors - RETRYABLE
	ErrTimeout       = errors.New("timeout")
	ErrUnavailable   = errors.New("service unavailable")
	ErrInternalError = errors.New("internal error")
)

// Check if error is retryable using the new type system (shim for now)
func IsRetryable(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if errors.Is(err, ErrAuthFailed) || errors.Is(err, ErrForbidden) ||
		errors.Is(err, ErrTokenExpired) || errors.Is(err, ErrUnauthorized) ||
		errors.Is(err, ErrInvalidParameter) || errors.Is(err, ErrNotFound) {
		return false
	}
	if errors.Is(err, ErrRateLimited) || errors.Is(err, ErrTimeout) ||
		errors.Is(err, ErrUnavailable) || errors.Is(err, ErrInternalError) {
		return true
	}
	// Fallback to string-based check
	return classifyErrorString(err.Error())
}

// Helper for backward compatibility with isTypedError in retry.go
func classifyErrorString(errStr string) bool {
	// Simplified fallback matching
	errStr = strings.ToLower(errStr)
	if strings.Contains(errStr, "authentication") || strings.Contains(errStr, "unauthorized") ||
		strings.Contains(errStr, "access denied") || strings.Contains(errStr, "forbidden") ||
		strings.Contains(errStr, "invalid credentials") {
		return false
	}
	return true // Conservative: retry unknown errors
}
