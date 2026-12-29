// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package engine

import (
	"golang.org/x/time/rate"
	"path/filepath"
	"strings"
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared"
	engineplugin "github.com/DrSkyle/cloudslash/v2/pkg/engine/plugin"
	"github.com/hashicorp/go-plugin"
)

// ParallelConfig holds configuration for parallel scanning
type ParallelConfig struct {
	MaxConcurrency int                   // default: 10
	ProviderLimits map[string]rate.Limit // per-provider overrides
	RetryAttempts  int                   // default: 3
	RetryBackoff   []time.Duration       // default: [1s, 2s, 5s]
	Enabled        bool                  // whether parallel scanning is enabled
}

// LoadProvider loads a plugin and returns the raw provider and plugin client.
// Rate limiting is handled at the Engine level via RateLimitManager.
func LoadProvider(path string, allowUnsigned bool) (shared.Provider, *plugin.Client, error) {
	cfg := engineplugin.DefaultPluginClientConfig()
	cfg.AllowUnsigned = allowUnsigned
	return engineplugin.LoadProviderWithConfig(path, cfg)
}

// extractProviderName extracts and normalizes provider name from plugin path
func extractProviderName(path string) string {
	// Get the directory name (plugins are in subdirectories)
	providerName := filepath.Base(filepath.Dir(path))

	if strings.Contains(providerName, "aws") {
		return "aws"
	}
	if strings.Contains(providerName, "azure") {
		return "azure"
	}
	if strings.Contains(providerName, "gcp") {
		return "gcp"
	}
	if strings.Contains(providerName, "k8s") || strings.Contains(providerName, "kubernetes") {
		return "k8s"
	}

	// Handle cloudslash-plugin-custom format
	if strings.HasPrefix(providerName, "cloudslash-plugin-") {
		suffix := strings.TrimPrefix(providerName, "cloudslash-plugin-")
		if suffix != "" {
			return strings.ToLower(suffix)
		}
	}

	return strings.ToLower(providerName)
}
