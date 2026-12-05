// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package plugin

import (
	"path/filepath"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// GRPCClientConfig holds configuration for gRPC client connections.
type GRPCClientConfig struct {
	// SecurityConfig for the interceptor
	SecurityConfig
	// PluginName is the name of the plugin for logging
	PluginName string
}

// DefaultGRPCClientConfig returns a config with sensible defaults.
func DefaultGRPCClientConfig() GRPCClientConfig {
	return GRPCClientConfig{
		SecurityConfig: DefaultSecurityConfig(),
		PluginName:     "unknown",
	}
}

// NewGRPCDialOptions creates gRPC dial options for connecting to plugins.
// It includes:
// - Security interceptor for client-side timeout and size validation
// - Insecure credentials (plugin communication is local/encrypted by go-plugin)
func NewGRPCDialOptions(cfg GRPCClientConfig) []grpc.DialOption {
	var opts []grpc.DialOption

	// Create client security interceptor
	clientInterceptor := NewClientSecurityInterceptor(cfg.SecurityConfig, cfg.PluginName)

	// Add the unary interceptor
	opts = append(opts, grpc.WithUnaryInterceptor(clientInterceptor.UnaryClientInterceptor))

	// Allow large plugin scan streams (64 MiB per frame) so multi-region,
	// multi-service clouds never hit gRPC's 4 MiB default message ceiling.
	opts = append(opts, grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(64*1024*1024)))

	// Use insecure credentials (go-plugin handles encryption)
	opts = append(opts, grpc.WithTransportCredentials(insecure.NewCredentials()))

	// Add block and timeout for initial connection.
	//lint:ignore SA1019 go-plugin consumes []grpc.DialOption; blocking dial is supported through grpc 1.x
	opts = append(opts, grpc.WithBlock(), grpc.WithTimeout(5*time.Second))

	return opts
}

// NewProviderClientConn creates a new gRPC connection for a provider plugin.
// This is used internally by the loader when security interceptors are needed.
func NewProviderClientConn(pluginName string, securityCfg SecurityConfig) ([]grpc.DialOption, error) {
	cfg := GRPCClientConfig{
		SecurityConfig: securityCfg,
		PluginName:     pluginName,
	}
	return NewGRPCDialOptions(cfg), nil
}

// PluginClientConfig holds configuration for loading a plugin with security.
type PluginClientConfig struct {
	// SecurityConfig for the interceptor
	SecurityConfig
	// AllowUnsigned allows loading plugins without signature verification
	AllowUnsigned bool
	// PluginName is the name of the plugin for logging
	PluginName string
}

// DefaultPluginClientConfig returns a config with sensible defaults.
func DefaultPluginClientConfig() PluginClientConfig {
	return PluginClientConfig{
		SecurityConfig: DefaultSecurityConfig(),
		AllowUnsigned:  false,
		PluginName:     "unknown",
	}
}

// NewPluginClientConfig creates a PluginClientConfig from a SecurityConfig.
func NewPluginClientConfig(securityCfg SecurityConfig, pluginName string, allowUnsigned bool) PluginClientConfig {
	return PluginClientConfig{
		SecurityConfig: securityCfg,
		AllowUnsigned:  allowUnsigned,
		PluginName:     pluginName,
	}
}

// extractPluginNameFromPath extracts a plugin name from a path.
func extractPluginNameFromPath(path string) string {
	// Get base name and strip extension
	base := filepath.Base(path)
	if ext := filepath.Ext(base); ext != "" {
		base = base[:len(base)-len(ext)]
	}
	// Strip cloudslash-plugin- prefix if present
	base = strings.TrimPrefix(base, "cloudslash-plugin-")
	return strings.ToLower(base)
}
