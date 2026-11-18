// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package provenance

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/providers/terraform"
)

// StateBridge implements the Rosetta Protocol bridge.
type StateBridge struct {
	lookup map[string]string // PhysicalID -> Address
}

// NewStateBridge creates a new bridge.
func NewStateBridge() *StateBridge {
	return &StateBridge{
		lookup: make(map[string]string),
	}
}

// IndexState builds a reverse index (O(N)) once, enabling O(1) lookups.
func (sb *StateBridge) IndexState(state *terraform.TerraformState) {
	sb.lookup = make(map[string]string)

	for _, res := range state.Resources {
		if res.Mode != "managed" {
			continue
		}

		baseAddr := fmt.Sprintf("%s.%s", res.Type, res.Name)
		if res.Module != "" {
			baseAddr = fmt.Sprintf("%s.%s", res.Module, baseAddr)
		}

		for idx, instance := range res.Instances {
			var attrs struct {
				ID       string `json:"id"`
				SelfLink string `json:"self_link"`
			}
			if err := json.Unmarshal(instance.Attributes, &attrs); err != nil {
				continue
			}

			addr := formatAddress(baseAddr, idx, len(res.Instances))

			// Index ID
			if attrs.ID != "" {
				normID := NormalizeID(res.Type, attrs.ID)
				sb.lookup[normID] = addr
			}

			// Index SelfLink (Google)
			if attrs.SelfLink != "" {
				// SelfLinks are usually unique enough, but we can normalize too
				sb.lookup[attrs.SelfLink] = addr
			}
		}
	}
}

// NormalizeID handles provider-specific ID quirks (Azure Case-Insensitivity).
func NormalizeID(resourceType, id string) string {
	// Azure resources often have case-insensitive IDs
	if len(id) > 1 && id[0] == '/' {
		// Heuristic: Azure IDs start with /subscriptions/...
		return strings.ToLower(id)
	}
	// AWS ARNs are generally case-sensitive (except maybe partition/region parts, but usually exact matches).
	return id
}

// FindAddressByPhysicalID uses the reverse index for O(1) lookup.
func (sb *StateBridge) FindAddressByPhysicalID(state *terraform.TerraformState, physicalID string) (string, error) {
	// If index is empty, build it (Lazy Loading)
	if len(sb.lookup) == 0 {
		sb.IndexState(state)
	}

	// Try direct
	if addr, ok := sb.lookup[physicalID]; ok {
		return addr, nil
	}

	// Try normalized (e.g. if input physicalID is Azure and casing differs)
	// We don't know the resource type of 'physicalID' here without scanning,
	// so we optimistically try standard normalization heuristics.
	normID := NormalizeID("", physicalID)
	if addr, ok := sb.lookup[normID]; ok {
		return addr, nil
	}

	return "", nil
}

func formatAddress(base string, index int, total int) string {
	if total > 1 {
		return fmt.Sprintf("%s[%d]", base, index)
	}
	return base
}
