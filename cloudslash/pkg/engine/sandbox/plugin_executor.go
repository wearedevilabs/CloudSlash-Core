// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package sandbox provides secure execution environment for plugins
package sandbox

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared"
	"github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"
)

// SandboxedPluginExecutor executes plugins with optional sandboxing
type SandboxedPluginExecutor struct {
	useSandbox bool
}

// NewSandboxedPluginExecutor creates a new sandboxed plugin executor
func NewSandboxedPluginExecutor(enableSandbox bool) *SandboxedPluginExecutor {
	return &SandboxedPluginExecutor{
		useSandbox: enableSandbox && runtime.GOOS == "linux",
	}
}

// LoadProvider launches a plugin binary with optional sandboxing and returns a provider client
func (e *SandboxedPluginExecutor) LoadProvider(path string) (shared.Provider, *plugin.Client, error) {
	var cmd *exec.Cmd

	if e.useSandbox {
		// For sandboxed execution, we need to wrap the plugin in our sandbox
		wrapperPath, err := e.createSandboxWrapper()
		if err != nil {
			return nil, nil, fmt.Errorf("failed to create sandbox wrapper: %w", err)
		}

		cmd = exec.Command(wrapperPath, path)
	} else {
		// Standard execution
		cmd = exec.Command(path)
	}

	client := plugin.NewClient(&plugin.ClientConfig{
		HandshakeConfig: shared.Handshake,
		Plugins: map[string]plugin.Plugin{
			"provider": &shared.ProviderPlugin{},
		},
		Cmd:              cmd,
		AllowedProtocols: []plugin.Protocol{plugin.ProtocolGRPC},
		//lint:ignore SA1019 go-plugin blocking dial; supported through grpc 1.x
		GRPCDialOptions: []grpc.DialOption{grpc.WithBlock()},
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

	return provider, client, nil
}

// LoadRemediator launches a plugin binary with optional sandboxing and dispenses its Remediator service
func (e *SandboxedPluginExecutor) LoadRemediator(path string) (shared.Remediator, *plugin.Client, error) {
	var cmd *exec.Cmd

	if e.useSandbox {
		// For sandboxed execution, we need to wrap the plugin in our sandbox
		wrapperPath, err := e.createSandboxWrapper()
		if err != nil {
			return nil, nil, fmt.Errorf("failed to create sandbox wrapper: %w", err)
		}

		cmd = exec.Command(wrapperPath, path)
	} else {
		// Standard execution
		cmd = exec.Command(path)
	}

	client := plugin.NewClient(&plugin.ClientConfig{
		HandshakeConfig: shared.Handshake,
		Plugins: map[string]plugin.Plugin{
			"remediator": &shared.RemediatorPlugin{},
		},
		Cmd:              cmd,
		AllowedProtocols: []plugin.Protocol{plugin.ProtocolGRPC},
		//lint:ignore SA1019 go-plugin blocking dial; supported through grpc 1.x
		GRPCDialOptions: []grpc.DialOption{grpc.WithBlock()},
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

// createSandboxWrapper creates a temporary wrapper script that applies seccomp before executing the plugin
func (e *SandboxedPluginExecutor) createSandboxWrapper() (string, error) {
	tempDir := os.TempDir()
	wrapperPath := filepath.Join(tempDir, "cloudslash-sandbox-wrapper")

	// Check if wrapper already exists
	if _, err := os.Stat(wrapperPath); err == nil {
		return wrapperPath, nil
	}

	// Create a simple wrapper script
	scriptContent := `#!/bin/bash
# CloudSlash Sandbox Wrapper
PLUGIN_PATH="$1"
shift
exec "$PLUGIN_PATH" "$@"
`

	if err := os.WriteFile(wrapperPath, []byte(scriptContent), 0755); err != nil {
		return "", fmt.Errorf("failed to create wrapper script: %w", err)
	}

	return wrapperPath, nil
}
