// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package engine

import (
	"context"
	"log/slog"
	"math"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// ProviderRateLimiter manages rate limiting for a single provider.
// It tracks plugins sharing this quota and enforces fair sharing.
type ProviderRateLimiter struct {
	Provider string
	limiter  *rate.Limiter
	plugins  []string // plugins sharing this quota
	mu       sync.Mutex
	logger   *slog.Logger

	// For fair sharing calculations
	totalRequests int64
	lastReset     time.Time
}

// RateLimitManager manages rate limiting across all providers with a core ceiling.
// It implements fair sharing among plugins based on the ceiling and demand.
type RateLimitManager struct {
	limiters map[string]*ProviderRateLimiter // key: provider name
	ceiling  float64                         // default: 100 RPS
	mu       sync.RWMutex
	logger   *slog.Logger

	// Per-provider override ceilings (allows user to override ceiling per provider)
	providerCeilings map[string]float64
}

// DefaultCoreCeiling is the default maximum requests per second across all providers
const DefaultCoreCeiling = 100.0

// NewRateLimitManager creates a new RateLimitManager with the specified ceiling.
func NewRateLimitManager(ceiling float64, logger *slog.Logger) *RateLimitManager {
	if ceiling <= 0 {
		ceiling = DefaultCoreCeiling
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &RateLimitManager{
		limiters:         make(map[string]*ProviderRateLimiter),
		ceiling:          ceiling,
		logger:           logger,
		providerCeilings: make(map[string]float64),
	}
}

// SetCeiling sets the core rate limit ceiling (total RPS across all providers).
func (m *RateLimitManager) SetCeiling(ceiling float64) {
	if ceiling <= 0 {
		ceiling = DefaultCoreCeiling
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ceiling = ceiling
	m.logger.Info("Rate limit ceiling updated", "ceiling", ceiling)
}

// GetCeiling returns the current core rate limit ceiling.
func (m *RateLimitManager) GetCeiling() float64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.ceiling
}

// SetProviderCeiling sets a custom ceiling for a specific provider.
// This allows users to override the global ceiling for specific providers.
func (m *RateLimitManager) SetProviderCeiling(provider string, ceiling float64) {
	if ceiling <= 0 {
		ceiling = m.ceiling // fall back to global ceiling
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.providerCeilings[provider] = ceiling
	m.logger.Info("Provider rate limit ceiling set", "provider", provider, "ceiling", ceiling)
}

// GetProviderCeiling returns the ceiling for a specific provider.
func (m *RateLimitManager) GetProviderCeiling(provider string) float64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if ceiling, exists := m.providerCeilings[provider]; exists {
		return ceiling
	}
	return m.ceiling
}

// RegisterPlugin registers a plugin to share the provider's rate limit quota.
// This is used for fair sharing calculations.
func (m *RateLimitManager) RegisterPlugin(provider, pluginID string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	limiter, exists := m.limiters[provider]
	if !exists {
		// Create new provider limiter
		effectiveCeiling := m.ceiling
		if c, ok := m.providerCeilings[provider]; ok {
			effectiveCeiling = c
		}
		limiter = &ProviderRateLimiter{
			Provider:  provider,
			logger:    m.logger,
			limiter:   rate.NewLimiter(rate.Limit(effectiveCeiling), int(effectiveCeiling)*2),
			plugins:   []string{pluginID},
			lastReset: time.Now(),
		}
		m.limiters[provider] = limiter
		m.logger.Info("Created new provider rate limiter", "provider", provider, "ceiling", effectiveCeiling)
		return
	}

	// Check if plugin already registered
	limiter.mu.Lock()
	defer limiter.mu.Unlock()
	for _, p := range limiter.plugins {
		if p == pluginID {
			return // already registered
		}
	}
	limiter.plugins = append(limiter.plugins, pluginID)

	// Recalculate fair share
	effectiveCeiling := m.ceiling
	if c, ok := m.providerCeilings[provider]; ok {
		effectiveCeiling = c
	}
	perPluginRate := effectiveCeiling / float64(len(limiter.plugins))
	limiter.limiter.SetLimit(rate.Limit(perPluginRate))
	limiter.limiter.SetBurst(int(perPluginRate) * 2)

	m.logger.Info("Registered plugin for provider",
		"provider", provider,
		"plugin", pluginID,
		"total_plugins", len(limiter.plugins),
		"per_plugin_rate", perPluginRate)
}

// UnregisterPlugin removes a plugin from the provider's quota sharing.
// This triggers recalculation of fair share for remaining plugins.
func (m *RateLimitManager) UnregisterPlugin(provider, pluginID string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	limiter, exists := m.limiters[provider]
	if !exists {
		return
	}

	limiter.mu.Lock()
	defer limiter.mu.Unlock()

	// Remove plugin from list
	newPlugins := make([]string, 0, len(limiter.plugins)-1)
	for _, p := range limiter.plugins {
		if p != pluginID {
			newPlugins = append(newPlugins, p)
		}
	}
	limiter.plugins = newPlugins

	// Recalculate fair share
	if len(limiter.plugins) > 0 {
		effectiveCeiling := m.ceiling
		if c, ok := m.providerCeilings[provider]; ok {
			effectiveCeiling = c
		}
		perPluginRate := effectiveCeiling / float64(len(limiter.plugins))
		limiter.limiter.SetLimit(rate.Limit(perPluginRate))
		limiter.limiter.SetBurst(int(perPluginRate) * 2)
		m.logger.Info("Unregistered plugin, recalculated fair share",
			"provider", provider,
			"plugin", pluginID,
			"remaining_plugins", len(limiter.plugins),
			"per_plugin_rate", perPluginRate)
	} else {
		// No more plugins, remove the limiter
		delete(m.limiters, provider)
		m.logger.Info("Removed provider rate limiter (no plugins)", "provider", provider)
	}
}

// Wait blocks until the rate limiter allows the request for the given provider.
// It respects context cancellation.
func (m *RateLimitManager) Wait(ctx context.Context, provider string) error {
	m.mu.RLock()
	limiter, exists := m.limiters[provider]
	m.mu.RUnlock()

	if !exists || limiter == nil {
		return nil // No rate limiting for this provider
	}

	return limiter.Wait(ctx)
}

// WaitPlugin blocks until the rate limiter allows the request for the specific plugin.
// This is used when we need to track per-plugin rate limiting.
func (m *RateLimitManager) WaitPlugin(ctx context.Context, provider, pluginID string) error {
	// First register the plugin to ensure it's part of the fair sharing
	m.RegisterPlugin(provider, pluginID)
	return m.Wait(ctx, provider)
}

// Allow checks if a rate limit token is available without blocking.
// Returns true if a token is available, false otherwise.
func (m *RateLimitManager) Allow(provider string) bool {
	m.mu.RLock()
	limiter, exists := m.limiters[provider]
	m.mu.RUnlock()

	if !exists || limiter == nil {
		return true // No rate limiting
	}

	return limiter.Allow()
}

// RecordRequest records a request for accounting purposes.
// Used for proportional distribution when total requests exceed ceiling.
func (m *RateLimitManager) RecordRequest(provider string) {
	m.mu.RLock()
	limiter, exists := m.limiters[provider]
	m.mu.RUnlock()

	if exists && limiter != nil {
		limiter.RecordRequest()
	}
}

// GetStats returns current rate limiting statistics for a provider.
func (m *RateLimitManager) GetStats(provider string) (numPlugins int, currentRate float64, totalRequests int64) {
	m.mu.RLock()
	limiter, exists := m.limiters[provider]
	m.mu.RUnlock()

	if !exists || limiter == nil {
		return 0, 0, 0
	}

	limiter.mu.Lock()
	defer limiter.mu.Unlock()

	effectiveCeiling := m.ceiling
	if c, ok := m.providerCeilings[provider]; ok {
		effectiveCeiling = c
	}

	perPluginRate := effectiveCeiling
	if len(limiter.plugins) > 0 {
		perPluginRate = effectiveCeiling / float64(len(limiter.plugins))
	}

	return len(limiter.plugins), perPluginRate, limiter.totalRequests
}

// GetAllStats returns statistics for all providers.
func (m *RateLimitManager) GetAllStats() map[string]struct {
	NumPlugins     int
	CurrentRate    float64
	TotalRequests  int64
	EffectiveLimit float64
} {
	m.mu.RLock()
	defer m.mu.RUnlock()

	stats := make(map[string]struct {
		NumPlugins     int
		CurrentRate    float64
		TotalRequests  int64
		EffectiveLimit float64
	})

	for provider, limiter := range m.limiters {
		limiter.mu.Lock()
		effectiveCeiling := m.ceiling
		if c, ok := m.providerCeilings[provider]; ok {
			effectiveCeiling = c
		}
		perPluginRate := effectiveCeiling
		if len(limiter.plugins) > 0 {
			perPluginRate = effectiveCeiling / float64(len(limiter.plugins))
		}
		stats[provider] = struct {
			NumPlugins     int
			CurrentRate    float64
			TotalRequests  int64
			EffectiveLimit float64
		}{
			NumPlugins:     len(limiter.plugins),
			CurrentRate:    perPluginRate,
			TotalRequests:  limiter.totalRequests,
			EffectiveLimit: effectiveCeiling,
		}
		limiter.mu.Unlock()
	}

	return stats
}

// Wait acquires a rate limit token, blocking until available.
func (p *ProviderRateLimiter) Wait(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.limiter.Wait(ctx)
}

// Allow checks if a rate limit token is available without blocking.
func (p *ProviderRateLimiter) Allow() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.limiter.Allow()
}

// RecordRequest records a request for statistics.
func (p *ProviderRateLimiter) RecordRequest() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.totalRequests++

	// Reset counters periodically (every minute)
	if time.Since(p.lastReset) > time.Minute {
		p.totalRequests = 0
		p.lastReset = time.Now()
	}
}

// Reset counters for the provider limiter.
func (p *ProviderRateLimiter) Reset() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.totalRequests = 0
	p.lastReset = time.Now()
}

// ConfigureFromConfig configures the RateLimitManager from ParallelConfig.
// This reads rate limits from config.yaml under provider_limits.
func (m *RateLimitManager) ConfigureFromConfig(config ParallelConfig) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Set core ceiling if specified
	if config.MaxConcurrency > 0 {
		// MaxConcurrency can serve as an upper bound for rate limits
		m.ceiling = float64(config.MaxConcurrency)
		m.logger.Info("Set core ceiling from max concurrency", "ceiling", m.ceiling)
	}

	// Apply per-provider overrides from config
	for provider, rateLimit := range config.ProviderLimits {
		m.providerCeilings[provider] = float64(rateLimit)
		m.logger.Info("Set provider ceiling from config", "provider", provider, "ceiling", rateLimit)
	}
}

// DistributeProportionally recalculates rate limits when total demand exceeds ceiling.
// It distributes available bandwidth proportionally based on each provider's recent demand.
func (m *RateLimitManager) DistributeProportionally() {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Calculate total demand across all providers
	var totalDemand int64
	demands := make(map[string]int64)
	for provider, limiter := range m.limiters {
		limiter.mu.Lock()
		demands[provider] = limiter.totalRequests
		totalDemand += limiter.totalRequests
		limiter.mu.Unlock()
	}

	// If total demand is below ceiling, use equal sharing
	if float64(totalDemand) <= m.ceiling {
		for _, limiter := range m.limiters {
			effectiveCeiling := m.ceiling
			if c, ok := m.providerCeilings[limiter.Provider]; ok {
				effectiveCeiling = c
			}
			numPlugins := len(limiter.plugins)
			if numPlugins == 0 {
				numPlugins = 1
			}
			perPluginRate := effectiveCeiling / float64(numPlugins)
			limiter.limiter.SetLimit(rate.Limit(perPluginRate))
			limiter.limiter.SetBurst(int(perPluginRate) * 2)
		}
		m.logger.Debug("Distributed rate limits equally (demand below ceiling)",
			"total_demand", totalDemand, "ceiling", m.ceiling)
		return
	}

	// Distribute proportionally based on demand
	for provider, limiter := range m.limiters {
		effectiveCeiling := m.ceiling
		if c, ok := m.providerCeilings[provider]; ok {
			effectiveCeiling = c
		}
		demand := demands[provider]
		if demand == 0 {
			demand = 1 // minimum allocation
		}
		proportion := float64(demand) / float64(totalDemand)
		allocatedRate := m.ceiling * proportion

		// Cap at provider's effective ceiling
		if allocatedRate > effectiveCeiling {
			allocatedRate = effectiveCeiling
		}

		numPlugins := len(limiter.plugins)
		if numPlugins == 0 {
			numPlugins = 1
		}
		perPluginRate := allocatedRate / float64(numPlugins)
		limiter.limiter.SetLimit(rate.Limit(perPluginRate))
		limiter.limiter.SetBurst(int(math.Max(perPluginRate, 1)) * 2)
	}

	m.logger.Info("Distributed rate limits proportionally",
		"total_demand", totalDemand, "ceiling", m.ceiling)
}

// StartProportionalDistributor starts a background goroutine that periodically
// redistributes rate limits based on demand patterns.
func (m *RateLimitManager) StartProportionalDistributor(interval time.Duration) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for range ticker.C {
			m.DistributeProportionally()
		}
	}()
}
