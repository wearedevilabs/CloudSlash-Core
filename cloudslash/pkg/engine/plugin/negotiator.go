// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package plugin

import (
	"context"
	"errors"
	"fmt"
	"strings"

	pb "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
)

// NegotiationResult contains the outcome of capability negotiation.
type NegotiationResult struct {
	MatchedCapabilities    []MatchedCapability
	DeprecatedCapabilities []string
	Errors                 []string
	Successful             bool
}

// MatchedCapability represents a capability that was successfully matched.
type MatchedCapability struct {
	Name    string
	Version string
}

// CapabilityNegotiator validates that plugin runtime capabilities match
// the manifest-declared capabilities.
type CapabilityNegotiator struct {
	pluginName string
}

// NewCapabilityNegotiator creates a new capability negotiator for the given plugin.
func NewCapabilityNegotiator(pluginName string) *CapabilityNegotiator {
	return &CapabilityNegotiator{
		pluginName: pluginName,
	}
}

// Negotiate compares manifest capabilities with runtime capabilities and returns
// the negotiation result. It enforces:
// - Manifest capabilities must be a subset of runtime capabilities (manifest ⊆ runtime)
// - Exact version matching is required
// - Deprecated capabilities trigger warnings in the result
func (n *CapabilityNegotiator) Negotiate(
	manifestCaps []Capability,
	runtimeCaps []*pb.Capability,
) (*NegotiationResult, error) {
	if manifestCaps == nil {
		manifestCaps = []Capability{}
	}
	if runtimeCaps == nil {
		runtimeCaps = []*pb.Capability{}
	}

	result := &NegotiationResult{
		MatchedCapabilities:    []MatchedCapability{},
		DeprecatedCapabilities: []string{},
		Errors:                 []string{},
		Successful:             true,
	}

	// Build a map of runtime capabilities for quick lookup
	runtimeCapMap := make(map[string]string) // name -> version
	for _, rc := range runtimeCaps {
		if rc == nil || !rc.Available {
			continue
		}
		runtimeCapMap[rc.GetName()] = rc.GetVersion()
	}

	// Check each manifest capability against runtime
	for _, manifestCap := range manifestCaps {
		// Check if the capability exists in runtime
		runtimeVersion, exists := runtimeCapMap[manifestCap.Name]
		if !exists {
			result.Successful = false
			result.Errors = append(result.Errors,
				fmt.Sprintf("expected '%s', not reported by runtime", manifestCap.Name))
			continue
		}

		// Check version match when manifest pins an explicit version.
		// Wildcard ("*" or "") accepts any version reported by the runtime.
		if manifestCap.Version != "" && manifestCap.Version != "*" && manifestCap.Version != runtimeVersion {
			result.Successful = false
			result.Errors = append(result.Errors,
				fmt.Sprintf("expected '%s' v%s, runtime reported v%s",
					manifestCap.Name, manifestCap.Version, runtimeVersion))
			continue
		}

		// Version matches - record the matched capability
		matchedVer := runtimeVersion
		if matchedVer == "" {
			matchedVer = manifestCap.Version
		}
		result.MatchedCapabilities = append(result.MatchedCapabilities, MatchedCapability{
			Name:    manifestCap.Name,
			Version: matchedVer,
		})

		// Check for deprecated capabilities
		if manifestCap.Deprecated {
			result.DeprecatedCapabilities = append(result.DeprecatedCapabilities, manifestCap.Name)
		}
	}

	// Check for runtime capabilities that aren't in the manifest (extra capabilities)
	// This is informational only - it's fine for runtime to have more than manifest
	for _, rc := range runtimeCaps {
		found := false
		for _, mc := range manifestCaps {
			if rc.GetName() == mc.Name {
				found = true
				break
			}
		}
		// Extra runtime capabilities are fine - we just note them
		_ = found // Could be used for debugging if needed
	}

	return result, nil
}

// Error returns a formatted error string if negotiation failed.
func (r *NegotiationResult) Error() string {
	if r.Successful {
		return ""
	}
	return strings.Join(r.Errors, "\n")
}

// Err returns an error if negotiation failed, nil otherwise.
func (r *NegotiationResult) Err() error {
	if r.Successful {
		return nil
	}
	return errors.New(r.Error())
}

// ProviderGetter is an interface for plugins that can provide metadata.
type ProviderGetter interface {
	GetMetadata(ctx context.Context) (*pb.GetMetadataResponse, error)
}

// NegotiateWithProvider performs capability negotiation using a live provider client.
// It retrieves metadata from the plugin and compares with the manifest.
func (n *CapabilityNegotiator) NegotiateWithProvider(
	manifestCaps []Capability,
	provider ProviderGetter,
	ctx context.Context,
) (*NegotiationResult, error) {
	// Get metadata from the plugin runtime
	metadata, err := provider.GetMetadata(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get metadata from plugin: %w", err)
	}

	// GetCapabilities returns []*Capability from the generated code
	runtimeCaps := metadata.GetCapabilities()

	return n.Negotiate(manifestCaps, runtimeCaps)
}
