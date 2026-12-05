// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"log/slog"
)

// ScanResult holds the result of a scan attempt, including retry information
type ScanResult struct {
	Provider string
	Region   string
	Error    error
	Retries  int
}

// IsRetryableError determines if an error is worth retrying
// Non-retryable errors include authentication failures, permission denied,
// and malformed requests that won't succeed on retry.
func IsRetryableError(err error) bool {
	if err == nil {
		return false
	}

	errStr := err.Error()

	// Authentication / credential errors — these will never succeed on retry.
	authErrors := []string{
		"authentication",
		"unauthenticated",
		"not authenticated",
		"unauthorized",
		"access denied",
		"permission denied",
		"forbidden",
		"invalid credentials",
		"credentials are not usable",
		"no credentials",
		"missing credentials",
		"unable to locate credentials",
		"failed to refresh cached credentials",
		"reauthenticate",
		"token is required",
		"missing token",
		"expired token",
		"expired",
		"not logged in",
		"login required",
		"invalid_grant",
		"signature mismatch",
		"security token",
	}

	for _, pattern := range authErrors {
		if strings.Contains(strings.ToLower(errStr), pattern) {
			return false
		}
	}

	// Configuration errors - these won't succeed on retry
	configErrors := []string{
		"invalid configuration",
		"malformed request",
		"invalid parameter",
		"unknown operation",
		"not found",
	}

	for _, pattern := range configErrors {
		if strings.Contains(strings.ToLower(errStr), pattern) {
			return false
		}
	}

	// Context cancellation and timeouts are not retryable
	if errors.Is(err, context.Canceled) {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return false
	}

	// Transient errors that might succeed on retry
	transientPatterns := []string{
		"throttling",
		"rate exceeded",
		"too many requests",
		"timeout",
		"connection",
		"temporary",
		"unavailable",
		"service unavailable",
		"internal error",
		"try again",
		"retry",
		"backoff",
	}

	for _, pattern := range transientPatterns {
		if strings.Contains(strings.ToLower(errStr), pattern) {
			return true
		}
	}

	// By default, assume retryable (transient network issues, etc.)
	return true
}

// RetryConfig holds retry configuration
type RetryConfig struct {
	Attempts int
	Backoff  []time.Duration
}

// DefaultRetryConfig returns the default retry configuration
func DefaultRetryConfig() RetryConfig {
	return RetryConfig{
		Attempts: 3,
		Backoff:  []time.Duration{1 * time.Second, 2 * time.Second, 5 * time.Second},
	}
}

// ScanFunc is the function signature for operations that can be retried
type ScanFunc func() error

// retryWithBackoff attempts a scan operation with exponential backoff retry logic.
// It returns a ScanResult containing the final error (if any) and retry count.
func retryWithBackoff(
	ctx context.Context,
	providerName string,
	region string,
	scanFunc ScanFunc,
	logger *slog.Logger,
	config RetryConfig,
) *ScanResult {
	result := &ScanResult{
		Provider: providerName,
		Region:   region,
	}

	var lastErr error
	for attempt := 0; attempt <= config.Attempts; attempt++ {
		// Check context cancellation before attempting
		select {
		case <-ctx.Done():
			result.Error = ctx.Err()
			return result
		default:
		}

		// Execute the scan
		err := scanFunc()
		lastErr = err

		if err == nil {
			// Success!
			result.Retries = attempt
			if attempt > 0 && logger != nil {
				logger.Info("Scan succeeded after retry",
					"provider", providerName,
					"region", region,
					"retries", attempt,
				)
			}
			return result
		}

		// Check if this is the last attempt
		if attempt == config.Attempts {
			break
		}

		// Check if error is retryable
		if !IsRetryableError(err) {
			if logger != nil {
				logger.Warn("Non-retryable error, skipping retries",
					"provider", providerName,
					"region", region,
					"error", err,
				)
			}
			result.Error = err
			result.Retries = attempt
			return result
		}

		// Calculate backoff delay
		var delay time.Duration
		if attempt < len(config.Backoff) {
			delay = config.Backoff[attempt]
		} else {
			// Use last backoff if we exceed configured delays
			delay = config.Backoff[len(config.Backoff)-1]
		}

		if logger != nil {
			logger.Warn("Scan failed, retrying",
				"provider", providerName,
				"region", region,
				"attempt", attempt+1,
				"maxAttempts", config.Attempts,
				"delay", delay,
				"error", err,
			)
		}

		// Wait before retry
		select {
		case <-time.After(delay):
			// Continue to next attempt
		case <-ctx.Done():
			result.Error = ctx.Err()
			return result
		}
	}

	// All retries exhausted
	result.Error = fmt.Errorf("max retries (%d) exceeded: %w", config.Attempts, lastErr)
	result.Retries = config.Attempts

	if logger != nil {
		logger.Error("Scan failed after all retries",
			"provider", providerName,
			"region", region,
			"attempts", config.Attempts,
			"error", lastErr,
		)
	}

	return result
}

// RetryFromParallelConfig creates a RetryConfig from ParallelConfig
func RetryFromParallelConfig(config ParallelConfig) RetryConfig {
	retryConfig := DefaultRetryConfig()

	if config.RetryAttempts > 0 {
		retryConfig.Attempts = config.RetryAttempts
	}

	if len(config.RetryBackoff) > 0 {
		retryConfig.Backoff = config.RetryBackoff
	}

	return retryConfig
}
