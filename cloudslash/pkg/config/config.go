// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package config

// ReloadCh is signalled whenever the Daemon API writes a new config.
// The Slack notifier and Pricing calibrator listen to this channel and
// hot-swap their internal state without a process restart.
var (
	ReloadCh chan struct{}
)

func init() {
	ReloadCh = make(chan struct{}, 1)
}

// SignalReload sends a non-blocking reload signal.
func SignalReload() {
	select {
	case ReloadCh <- struct{}{}:
	default:
	}
}

// ParallelConfig controls parallel scanning behavior.
type ParallelConfig struct {
	Enabled        bool                  `mapstructure:"enabled"`
	MaxConcurrency int                   `mapstructure:"max_concurrency"`
	ProviderLimits map[string]RateConfig `mapstructure:"provider_limits"`
	RetryAttempts  int                   `mapstructure:"retry_attempts"`
	RetryBackoff   []string              `mapstructure:"retry_backoff"`
}

// RateConfig represents rate limiting configuration for a provider.
type RateConfig struct {
	Rate  float64 `mapstructure:"rate"`
	Burst int     `mapstructure:"burst"`
}

// Config aggregates all configuration sections.
type Config struct {
	Policy       PolicyConfig    `mapstructure:"policy"`
	Risk         RiskConfig      `mapstructure:"risk"`
	Heuristics   HeuristicConfig `mapstructure:"heuristics"`
	RequiredTags string          `mapstructure:"required_tags"`
	ApplyFix     bool            `mapstructure:"apply_fix"`
	Parallel     ParallelConfig  `mapstructure:"parallel"`
	// Operator-configurable at runtime via PUT /api/v1/config.
	SlackWebhook string  `mapstructure:"slack.webhook"  json:"slack_webhook"`
	SlackChannel string  `mapstructure:"slack.channel"  json:"slack_channel"`
	EDPDiscount  float64 `mapstructure:"pricing.edp_discount" json:"edp_discount"`

}

// DefaultConfig returns a complete default configuration.
func DefaultConfig() *Config {
	return &Config{
		Policy:     DefaultPolicyConfig(),
		Risk:       DefaultRiskConfig(),
		Heuristics: DefaultHeuristicConfig(),
	}
}
