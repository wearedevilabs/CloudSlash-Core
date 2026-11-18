package engine

import (
	"context"
	"testing"
	"time"
)

type SafeProviderWrapper struct {
	provider      string
	pluginID      string
	rateLimitMgr  *RateLimitManager
	legacyLimiter interface{ Wait(context.Context) error }
}

func TestSafeProviderWrapper_RateLimiting(t *testing.T) {
	// Create a shared RateLimitManager
	logger := NewTestLogger()
	mgr := NewRateLimitManager(100, logger)

	// Create a wrapper with the shared manager
	wrapper := &SafeProviderWrapper{
		provider:     "test-provider",
		pluginID:     "test-plugin-1",
		rateLimitMgr: mgr,
	}

	// Register the plugin with the manager
	mgr.RegisterPlugin("test-provider", "test-plugin-1")

	// Test rate limiting behavior via the wrapper's rate limiting method
	ctx := context.Background()

	// Try to make requests - should work through the shared manager
	for i := 0; i < 5; i++ {
		if err := wrapper.checkRateLimit(ctx); err != nil {
			t.Fatalf("Unexpected error waiting for rate limiter: %v", err)
		}
	}

	t.Log("Rate limiting works through shared RateLimitManager")
}

func TestSafeProviderWrapper_DefaultRateLimits(t *testing.T) {
	// Create a shared RateLimitManager with default ceiling
	logger := NewTestLogger()
	mgr := NewRateLimitManager(100, logger) // 100 RPS ceiling

	tests := []struct {
		providerName string
	}{
		{"aws"},
		{"azure"},
		{"gcp"},
		{"other"},
	}

	for _, tt := range tests {
		t.Run(tt.providerName, func(t *testing.T) {
			wrapper := &SafeProviderWrapper{
				provider:     tt.providerName,
				pluginID:     "test-plugin",
				rateLimitMgr: mgr,
			}

			// Register with the manager
			mgr.RegisterPlugin(tt.providerName, "test-plugin")

			// Test that we can check rate limit
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()

			if err := wrapper.checkRateLimit(ctx); err != nil {
				t.Errorf("Unexpected error: %v", err)
			}
		})
	}
}

func TestSafeProviderWrapper_HighRateLimit(t *testing.T) {
	// Create a shared RateLimitManager with high ceiling
	logger := NewTestLogger()
	mgr := NewRateLimitManager(1000, logger) // 1000 RPS ceiling

	wrapper := &SafeProviderWrapper{
		provider:     "custom-provider",
		pluginID:     "test-plugin",
		rateLimitMgr: mgr,
	}

	mgr.RegisterPlugin("custom-provider", "test-plugin")

	// Test that we can make many requests quickly with the high limit
	ctx := context.Background()
	start := time.Now()

	// Make 10 requests - should be very fast with high limit
	for i := 0; i < 10; i++ {
		if err := wrapper.checkRateLimit(ctx); err != nil {
			t.Fatalf("Unexpected error on request %d: %v", i, err)
		}
	}

	duration := time.Since(start)

	// Should complete very quickly (well under a second)
	if duration > 100*time.Millisecond {
		t.Errorf("10 requests took too long: %v", duration)
	}
}

// checkRateLimit is a helper method to test rate limiting
func (w *SafeProviderWrapper) checkRateLimit(ctx context.Context) error {
	if w.rateLimitMgr != nil {
		return w.rateLimitMgr.WaitPlugin(ctx, w.provider, w.pluginID)
	} else if w.legacyLimiter != nil {
		return w.legacyLimiter.Wait(ctx)
	}
	return nil
}
