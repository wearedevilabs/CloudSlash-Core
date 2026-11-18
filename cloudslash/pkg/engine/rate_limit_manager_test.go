// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package engine

import (
	"context"
	"log/slog"
	"sync"
	"testing"

	"golang.org/x/time/rate"
)

// TestRateLimitManager_CoreCeiling tests that the core ceiling is enforced
func TestRateLimitManager_CoreCeiling(t *testing.T) {
	logger := NewTestLogger()
	mgr := NewRateLimitManager(50, logger) // 50 RPS ceiling

	// Register 2 plugins for the same provider
	mgr.RegisterPlugin("aws", "plugin1")
	mgr.RegisterPlugin("aws", "plugin2")

	// Each should get 25 RPS (50 / 2)
	numPlugins, currentRate, _ := mgr.GetStats("aws")
	if currentRate != 25 {
		t.Errorf("Expected per-plugin rate of 25, got %v", currentRate)
	}
	if numPlugins != 2 {
		t.Errorf("Expected 2 plugins, got %v", numPlugins)
	}

	// Test that the ceiling is enforced
	ceiling := mgr.GetCeiling()
	if ceiling != 50 {
		t.Errorf("Expected ceiling of 50, got %v", ceiling)
	}
}

// TestRateLimitManager_FairSharing tests fair sharing among multiple plugins
func TestRateLimitManager_FairSharing(t *testing.T) {
	logger := NewTestLogger()
	mgr := NewRateLimitManager(100, logger) // 100 RPS ceiling

	// Register 4 plugins for the same provider
	mgr.RegisterPlugin("aws", "plugin1")
	mgr.RegisterPlugin("aws", "plugin2")
	mgr.RegisterPlugin("aws", "plugin3")
	mgr.RegisterPlugin("aws", "plugin4")

	// Each should get 25 RPS (100 / 4)
	numPlugins, currentRate, _ := mgr.GetStats("aws")
	if currentRate != 25 {
		t.Errorf("Expected per-plugin rate of 25, got %v", currentRate)
	}
	if numPlugins != 4 {
		t.Errorf("Expected 4 plugins, got %v", numPlugins)
	}

	// Unregister one plugin
	mgr.UnregisterPlugin("aws", "plugin1")

	// Remaining 3 should get ~33.33 RPS each
	numPlugins, currentRate, _ = mgr.GetStats("aws")
	if currentRate < 33 || currentRate > 34 {
		t.Errorf("Expected per-plugin rate of ~33.33, got %v", currentRate)
	}
	if numPlugins != 3 {
		t.Errorf("Expected 3 plugins, got %v", numPlugins)
	}
}

// TestRateLimitManager_MultipleProviders tests multiple providers with separate ceilings
func TestRateLimitManager_MultipleProviders(t *testing.T) {
	logger := NewTestLogger()
	mgr := NewRateLimitManager(100, logger)

	// Set custom ceiling for AWS
	mgr.SetProviderCeiling("aws", 50)

	// Register plugins for different providers
	mgr.RegisterPlugin("aws", "aws-plugin1")
	mgr.RegisterPlugin("azure", "azure-plugin1")
	mgr.RegisterPlugin("gcp", "gcp-plugin1")

	// AWS should have its own ceiling of 50
	_, perPluginRate, _ := mgr.GetStats("aws")
	if perPluginRate != 50 {
		t.Errorf("Expected AWS per-plugin rate of 50, got %v", perPluginRate)
	}

	// Azure and GCP should share the default ceiling (100)
	_, perPluginRate, _ = mgr.GetStats("azure")
	if perPluginRate != 100 {
		t.Errorf("Expected Azure per-plugin rate of 100, got %v", perPluginRate)
	}

	_, perPluginRate, _ = mgr.GetStats("gcp")
	if perPluginRate != 100 {
		t.Errorf("Expected GCP per-plugin rate of 100, got %v", perPluginRate)
	}
}

// TestRateLimitManager_ContextCancellation tests that rate limiting respects context cancellation
func TestRateLimitManager_ContextCancellation(t *testing.T) {
	logger := NewTestLogger()
	// Very low rate limit for testing
	mgr := NewRateLimitManager(1, logger)
	mgr.RegisterPlugin("test", "test-plugin")

	ctx, cancel := context.WithCancel(context.Background())

	// Cancel immediately
	cancel()

	err := mgr.Wait(ctx, "test")
	if err == nil {
		t.Error("Expected error when context is cancelled")
	}
}

// TestRateLimitManager_WaitPlugin tests the WaitPlugin method
func TestRateLimitManager_WaitPlugin(t *testing.T) {
	logger := NewTestLogger()
	mgr := NewRateLimitManager(100, logger)

	// WaitPlugin should register and wait
	ctx := context.Background()
	err := mgr.WaitPlugin(ctx, "aws", "new-plugin")
	if err != nil {
		t.Errorf("Unexpected error: %v", err)
	}

	// Verify plugin was registered
	numPlugins, _, _ := mgr.GetStats("aws")
	if numPlugins < 1 {
		t.Error("Expected plugin to be registered")
	}
}

// TestRateLimitManager_ConcurrentAccess tests concurrent access to rate limit manager
func TestRateLimitManager_ConcurrentAccess(t *testing.T) {
	logger := NewTestLogger()
	mgr := NewRateLimitManager(100, logger)
	mgr.RegisterPlugin("aws", "plugin1")

	var wg sync.WaitGroup
	ctx := context.Background()

	// Simulate concurrent requests
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = mgr.Wait(ctx, "aws")
		}()
	}

	wg.Wait()
}

// TestRateLimitManager_ConfigureFromConfig tests configuration from ParallelConfig
func TestRateLimitManager_ConfigureFromConfig(t *testing.T) {
	logger := NewTestLogger()
	mgr := NewRateLimitManager(100, logger)

	config := ParallelConfig{
		MaxConcurrency: 50,
		ProviderLimits: map[string]rate.Limit{
			"aws":   30,
			"azure": 20,
		},
	}

	mgr.ConfigureFromConfig(config)

	// Check core ceiling was set
	if mgr.GetCeiling() != 50 {
		t.Errorf("Expected ceiling 50, got %v", mgr.GetCeiling())
	}

	// Check provider overrides
	if mgr.GetProviderCeiling("aws") != 30 {
		t.Errorf("Expected AWS ceiling 30, got %v", mgr.GetProviderCeiling("aws"))
	}
	if mgr.GetProviderCeiling("azure") != 20 {
		t.Errorf("Expected Azure ceiling 20, got %v", mgr.GetProviderCeiling("azure"))
	}
}

// TestRateLimitManager_GetAllStats tests getting stats for all providers
func TestRateLimitManager_GetAllStats(t *testing.T) {
	logger := NewTestLogger()
	mgr := NewRateLimitManager(100, logger)

	mgr.RegisterPlugin("aws", "plugin1")
	mgr.RegisterPlugin("aws", "plugin2")
	mgr.RegisterPlugin("azure", "plugin3")

	allStats := mgr.GetAllStats()

	if len(allStats) != 2 {
		t.Errorf("Expected 2 providers, got %d", len(allStats))
	}

	awsStats := allStats["aws"]
	if awsStats.NumPlugins != 2 {
		t.Errorf("Expected 2 AWS plugins, got %d", awsStats.NumPlugins)
	}

	azureStats := allStats["azure"]
	if azureStats.NumPlugins != 1 {
		t.Errorf("Expected 1 Azure plugin, got %d", azureStats.NumPlugins)
	}
}

// TestRateLimitManager_DefaultCeiling tests the default ceiling
func TestRateLimitManager_DefaultCeiling(t *testing.T) {
	logger := NewTestLogger()
	// Test with 0 ceiling (should default to DefaultCoreCeiling)
	mgr := NewRateLimitManager(0, logger)

	if mgr.GetCeiling() != DefaultCoreCeiling {
		t.Errorf("Expected default ceiling %v, got %v", DefaultCoreCeiling, mgr.GetCeiling())
	}

	// Test with negative ceiling (should default to DefaultCoreCeiling)
	mgr2 := NewRateLimitManager(-10, logger)
	if mgr2.GetCeiling() != DefaultCoreCeiling {
		t.Errorf("Expected default ceiling %v, got %v", DefaultCoreCeiling, mgr2.GetCeiling())
	}
}

// TestRateLimitManager_ProportionalDistribution tests proportional distribution
func TestRateLimitManager_ProportionalDistribution(t *testing.T) {
	logger := NewTestLogger()
	mgr := NewRateLimitManager(100, logger)

	// Register plugins
	mgr.RegisterPlugin("aws", "plugin1")
	mgr.RegisterPlugin("aws", "plugin2")

	// Record different amounts of requests
	mgr.RecordRequest("aws") // plugin1 makes request
	mgr.RecordRequest("aws")
	mgr.RecordRequest("aws") // plugin2 makes more requests

	// Run proportional distribution
	mgr.DistributeProportionally()

	// Get stats to verify distribution happened
	numPlugins, _, totalRequests := mgr.GetStats("aws")
	if numPlugins != 2 {
		t.Errorf("Expected 2 plugins, got %d", numPlugins)
	}
	_ = totalRequests // May have been reset after distribution
}

// TestRateLimitManager_SetCeiling tests dynamic ceiling updates
func TestRateLimitManager_SetCeiling(t *testing.T) {
	logger := NewTestLogger()
	mgr := NewRateLimitManager(100, logger)

	mgr.RegisterPlugin("aws", "plugin1")

	// Initial rate
	_, initialRate, _ := mgr.GetStats("aws")

	// Increase ceiling
	mgr.SetCeiling(200)

	// Rate should increase
	_, currentRate, _ := mgr.GetStats("aws")
	if currentRate <= initialRate {
		t.Errorf("Expected rate to increase after ceiling change, was %v, now %v", initialRate, currentRate)
	}

	// Decrease ceiling
	mgr.SetCeiling(50)

	// Rate should decrease
	_, newRate, _ := mgr.GetStats("aws")
	if newRate >= currentRate {
		t.Errorf("Expected rate to decrease after ceiling reduction")
	}
}

// TestRateLimitManager_UnregisterNonExistent tests unregistering a non-existent plugin
func TestRateLimitManager_UnregisterNonExistent(t *testing.T) {
	logger := NewTestLogger()
	mgr := NewRateLimitManager(100, logger)

	// Should not panic
	mgr.UnregisterPlugin("aws", "non-existent-plugin")

	// Should still work normally
	mgr.RegisterPlugin("aws", "plugin1")
	numPlugins, _, _ := mgr.GetStats("aws")
	if numPlugins != 1 {
		t.Errorf("Expected 1 plugin, got %d", numPlugins)
	}
}

// TestRateLimitManager_ProviderCeilingOverride tests provider-specific ceiling override
func TestRateLimitManager_ProviderCeilingOverride(t *testing.T) {
	logger := NewTestLogger()
	mgr := NewRateLimitManager(100, logger)

	// Set AWS to use only 10 RPS
	mgr.SetProviderCeiling("aws", 10)
	mgr.RegisterPlugin("aws", "plugin1")

	// With 1 plugin and 10 RPS ceiling, per-plugin rate should be 10
	_, perPluginRate, _ := mgr.GetStats("aws")
	if perPluginRate != 10 {
		t.Errorf("Expected per-plugin rate 10, got %v", perPluginRate)
	}

	// Add another plugin - both should share the 10 RPS
	mgr.RegisterPlugin("aws", "plugin2")
	_, currentRate, _ := mgr.GetStats("aws")
	if currentRate != 5 {
		t.Errorf("Expected per-plugin rate 5, got %v", currentRate)
	}
}

// BenchmarkRateLimitManager_Wait benchmarks the Wait method
func BenchmarkRateLimitManager_Wait(b *testing.B) {
	logger := NewTestLogger()
	mgr := NewRateLimitManager(1000, logger)
	mgr.RegisterPlugin("aws", "plugin1")

	ctx := context.Background()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = mgr.Wait(ctx, "aws")
	}
}

// BenchmarkRateLimitManager_ConcurrentWait benchmarks concurrent waits
func BenchmarkRateLimitManager_ConcurrentWait(b *testing.B) {
	logger := NewTestLogger()
	mgr := NewRateLimitManager(1000, logger)

	// Register multiple plugins
	for i := 0; i < 10; i++ {
		mgr.RegisterPlugin("aws", "plugin")
	}

	ctx := context.Background()

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_ = mgr.Wait(ctx, "aws")
		}
	})
}

// NewTestLogger creates a test logger
func NewTestLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(&testWriter{}, nil))
}

// testWriter is a minimal io.Writer for tests
type testWriter struct{}

func (tw *testWriter) Write(p []byte) (n int, err error) {
	return len(p), nil
}
