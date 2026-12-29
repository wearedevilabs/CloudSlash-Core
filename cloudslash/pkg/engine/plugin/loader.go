// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package plugin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-plugin"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared"
	pb "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
	"github.com/DrSkyle/cloudslash/v2/pkg/version"
)

func quietPluginLogger(name string) hclog.Logger {
	return hclog.New(&hclog.LoggerOptions{
		Name:   name,
		Level:  hclog.Error,
		Output: io.Discard,
	})
}

// LoadProvider launches a plugin binary over gRPC and returns a provider client
// plus the underlying go-plugin client (caller should Kill it when done). Core
// callers use this to obtain a provider-agnostic handle without importing any
// cloud SDK.
// By default, this applies security interceptors with sensible limits:
// - Max response size: 100KB
// - RPC timeout: 2 seconds
// Use LoadProviderWithSecurityConfig to customize these limits.
func LoadProvider(path string) (shared.Provider, *plugin.Client, error) {
	return LoadProviderWithConfig(path, DefaultPluginClientConfig())
}

// LoadProviderWithConfig launches a plugin with custom configuration.
func LoadProviderWithConfig(path string, config PluginClientConfig) (shared.Provider, *plugin.Client, error) {
	logger := slog.Default().With("component", "plugin.loader")

	// Extract plugin name from path if not provided
	pluginName := config.PluginName
	if pluginName == "unknown" {
		pluginName = extractPluginNameFromPath(path)
	}

	// Verify plugin signature before loading (unless disabled)
	if !config.AllowUnsigned {
		if err := VerifyPluginBinary(path); err != nil {
			return nil, nil, fmt.Errorf("plugin verification failed: %w", err)
		}
	}

	// Create gRPC dial options with security interceptor
	dialOpts := NewGRPCDialOptions(GRPCClientConfig{
		SecurityConfig: config.SecurityConfig,
		PluginName:     pluginName,
	})

	logger.Debug("Launching plugin with security interceptor",
		"path", path,
		"maxResponseSize", config.MaxResponseSize,
		"timeout", config.RPCTimeout)

	client := plugin.NewClient(&plugin.ClientConfig{
		HandshakeConfig: shared.Handshake,
		Plugins: map[string]plugin.Plugin{
			"provider": &shared.ProviderPlugin{},
		},
		Cmd:              isolatedPluginCmd(path, pluginName),
		AllowedProtocols: []plugin.Protocol{plugin.ProtocolGRPC},
		GRPCDialOptions:  dialOpts,
		Logger:           quietPluginLogger(pluginName),
	})

	rpcClient, err := client.Client()
	if err != nil {
		client.Kill()
		return nil, nil, fmt.Errorf("plugin start failed: %w", err)
	}

	raw, err := rpcClient.Dispense("provider")
	if err != nil {
		client.Kill()
		return nil, nil, fmt.Errorf("plugin dispense failed: %w", err)
	}

	provider, ok := raw.(shared.Provider)
	if !ok {
		client.Kill()
		return nil, nil, fmt.Errorf("plugin does not implement the Provider interface")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	err = checkProviderHandshake(ctx, provider.Handshake, version.Current)
	cancel()
	if err != nil {
		client.Kill()
		return nil, nil, fmt.Errorf("plugin compatibility check failed: %w", err)
	}

	return provider, client, nil
}

func checkProviderHandshake(ctx context.Context, call func(context.Context, string) (*pb.HandshakeResponse, error), coreVersion string) error {
	response, err := call(ctx, coreVersion)
	if err != nil {
		return err
	}
	if response == nil {
		return fmt.Errorf("plugin returned an empty handshake")
	}
	if !response.GetCompatible() {
		message := response.GetMessage()
		if message == "" {
			message = "plugin reports incompatible core version"
		}
		return errors.New(message)
	}
	return nil
}

// LoadRemediator launches a plugin binary and dispenses its Remediator service.
// Returns an error if the plugin does not support active remediation (scan-only).
// By default, this applies security interceptors with sensible limits.
func LoadRemediator(path string) (shared.Remediator, *plugin.Client, error) {
	return LoadRemediatorWithConfig(path, DefaultPluginClientConfig())
}

// LoadRemediatorWithConfig launches a remediator with custom configuration.
func LoadRemediatorWithConfig(path string, config PluginClientConfig) (shared.Remediator, *plugin.Client, error) {
	logger := slog.Default().With("component", "plugin.loader")

	pluginName := config.PluginName
	if pluginName == "unknown" {
		pluginName = extractPluginNameFromPath(path)
	}

	if !config.AllowUnsigned {
		if err := VerifyPluginBinary(path); err != nil {
			return nil, nil, fmt.Errorf("plugin verification failed: %w", err)
		}
	}

	dialOpts := NewGRPCDialOptions(GRPCClientConfig{
		SecurityConfig: config.SecurityConfig,
		PluginName:     pluginName,
	})

	logger.Debug("Launching remediator plugin with security interceptor", "path", path)

	client := plugin.NewClient(&plugin.ClientConfig{
		HandshakeConfig: shared.Handshake,
		Plugins: map[string]plugin.Plugin{
			"remediator": &shared.RemediatorPlugin{},
		},
		Cmd:              isolatedPluginCmd(path, pluginName),
		AllowedProtocols: []plugin.Protocol{plugin.ProtocolGRPC},
		GRPCDialOptions:  dialOpts,
		Logger:           quietPluginLogger(pluginName),
	})

	rpcClient, err := client.Client()
	if err != nil {
		client.Kill()
		return nil, nil, fmt.Errorf("plugin start failed: %w", err)
	}

	raw, err := rpcClient.Dispense("remediator")
	if err != nil {
		client.Kill()
		return nil, nil, fmt.Errorf("remediator dispense failed (plugin may be scan-only): %w", err)
	}

	remediator, ok := raw.(shared.Remediator)
	if !ok {
		client.Kill()
		return nil, nil, fmt.Errorf("plugin does not implement the Remediator interface")
	}

	return remediator, client, nil
}

// LoadProviderWithNegotiation launches a plugin and performs capability negotiation.
// It returns the provider client, plugin client, and matched capabilities on success.
// If negotiation fails, it kills the plugin client and returns an error with details.
func LoadProviderWithNegotiation(
	path string,
	manifestCaps []Capability,
) (shared.Provider, *plugin.Client, *NegotiationResult, error) {
	logger := slog.Default().With("component", "plugin.loader", "negotiation", "true")

	// Load the provider (using default config with security checks)
	provider, client, err := LoadProvider(path)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("failed to load provider: %w", err)
	}

	// Get plugin name from manifest or use default
	pluginName := "unknown"
	if len(manifestCaps) > 0 {
		// Extract name from first capability if needed
		pluginName = "plugin"
	}

	// Create negotiator
	negotiator := NewCapabilityNegotiator(pluginName)

	// Get metadata from plugin and negotiate
	ctx, cancel := context.WithTimeout(context.Background(), 10*1000*1000*1000) // 10 second timeout
	defer cancel()

	result, err := negotiator.NegotiateWithProvider(manifestCaps, provider, ctx)
	if err != nil {
		client.Kill()
		return nil, nil, nil, fmt.Errorf("capability negotiation failed: %w", err)
	}

	// Check if negotiation was successful
	if !result.Successful {
		client.Kill()
		return nil, nil, result, fmt.Errorf("capability negotiation failed for plugin '%s':\n%s",
			pluginName, result.Error())
	}

	// Log any deprecated capabilities
	if len(result.DeprecatedCapabilities) > 0 {
		logger.Warn("plugin has deprecated capabilities",
			"plugin", pluginName,
			"deprecated", result.DeprecatedCapabilities)
	}

	logger.Debug("capability negotiation successful",
		"plugin", pluginName,
		"matched", len(result.MatchedCapabilities))

	return provider, client, result, nil
}

// LoadProviderWithSecurityChecks is a convenience wrapper that loads a provider
// and performs capability negotiation against the manifest. If manifestCaps is nil
// or empty, it loads the manifest from the plugin directory.
// This is the recommended entry point for loading plugins in production.
func LoadProviderWithSecurityChecks(
	path string,
	allowUnsigned bool,
	manifestCaps ...[]Capability,
) (shared.Provider, *plugin.Client, *NegotiationResult, error) {
	// Determine capabilities to use
	var caps []Capability
	if len(manifestCaps) > 0 && manifestCaps[0] != nil {
		caps = manifestCaps[0]
	} else {
		// Try to load from manifest
		pluginDir := filepath.Dir(path)
		manifest, err := LoadManifest(pluginDir)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("load manifest for capability negotiation: %w", err)
		}
		caps = manifest.GetCapabilities()
	}

	// Use default config
	config := DefaultPluginClientConfig()
	config.AllowUnsigned = allowUnsigned

	// Load with config (without negotiation first - we do it manually)
	provider, client, err := LoadProviderWithConfig(path, config)
	if err != nil {
		return nil, nil, nil, err
	}

	// Now negotiate
	pluginName := extractPluginNameFromPath(path)
	negotiator := NewCapabilityNegotiator(pluginName)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	result, err := negotiator.NegotiateWithProvider(caps, provider, ctx)
	if err != nil {
		client.Kill()
		return nil, nil, nil, fmt.Errorf("capability negotiation failed: %w", err)
	}

	if !result.Successful {
		client.Kill()
		return nil, nil, result, fmt.Errorf("capability negotiation failed for plugin '%s':\n%s",
			pluginName, result.Error())
	}

	// Log deprecated capabilities
	if len(result.DeprecatedCapabilities) > 0 {
		slog.Default().Warn("plugin has deprecated capabilities",
			"plugin", pluginName,
			"deprecated", result.DeprecatedCapabilities)
	}

	return provider, client, result, nil
}
