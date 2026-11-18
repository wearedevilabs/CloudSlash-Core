// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package provenance

import (
	"fmt"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// AddressNormalizer canonicalizes Terraform addresses.
type AddressNormalizer struct{}

// NewAddressNormalizer creates a new normalizer.
func NewAddressNormalizer() *AddressNormalizer {
	return &AddressNormalizer{}
}

// Normalize strips execution indices (e.g., [0], ["key"]) from an address.
// Example: module.storage[0].google_compute_disk.main["prod"] -> module.storage.google_compute_disk.main
// Uses `hclsyntax.ParseTraversalAbs` to deterministicly parse the address grammar.
func (n *AddressNormalizer) Normalize(address string) string {
	// Parse as a standalone traversal (absolute address)
	traversal, diags := hclsyntax.ParseTraversalAbs([]byte(address), "", hcl.Pos{Line: 1, Column: 1})
	if diags.HasErrors() {
		// Fallback to original if parsing fails (should only happen on invalid addresses)
		return address
	}

	var sb strings.Builder
	first := true

	for _, traverser := range traversal {
		switch t := traverser.(type) {
		case hcl.TraverseRoot:
			if !first {
				sb.WriteString(".")
			}
			sb.WriteString(t.Name)
			first = false
		case hcl.TraverseAttr:
			sb.WriteString(".")
			sb.WriteString(t.Name)
		case hcl.TraverseIndex:
			// Strip indices for normalization
			continue
		}
	}

	return sb.String()
}

// AddressComponents holds parsed address parts.
type AddressComponents struct {
	ResourceType string
	ResourceName string
	ModulePath   []string
}

// ParseAddress splits a normalized address into components.
// Input: module.storage.module.db.google_compute_disk.main
// Output: Type=google_compute_disk, Name=main, ModulePath=[storage, db]
func (n *AddressNormalizer) ParseAddress(address string) (*AddressComponents, error) {
	// Parse traversal
	traversal, diags := hclsyntax.ParseTraversalAbs([]byte(address), "", hcl.Pos{Line: 1, Column: 1})
	if diags.HasErrors() {
		return nil, fmt.Errorf("invalid address format: %s", address)
	}

	// We need to extract:
	// 1. Module Path (any number of 'module' . 'name' segments)
	// 2. Resource Type
	// 3. Resource Name

	// Flatten the traversal into a list of names, ignoring indices (as Normalize does, but here we inspect structure)
	// Use strict Terraform address matching.
	// module.x.module.y.type.name

	var parts []string
	for _, traverser := range traversal {
		switch t := traverser.(type) {
		case hcl.TraverseRoot:
			parts = append(parts, t.Name)
		case hcl.TraverseAttr:
			parts = append(parts, t.Name)
			// Ignore indices for component extraction
		}
	}

	if len(parts) < 2 {
		return nil, fmt.Errorf("invalid address format (too short): %s", address)
	}

	// The last two parts are always Type and Name
	resName := parts[len(parts)-1]
	resType := parts[len(parts)-2]

	// The rest is the module path logic
	remainder := parts[:len(parts)-2]
	var modulePath []string

	i := 0
	for i < len(remainder) {
		if remainder[i] == "module" {
			if i+1 >= len(remainder) {
				return nil, fmt.Errorf("malformed module path in address: %s", address)
			}
			modulePath = append(modulePath, remainder[i+1])
			i += 2
		} else {
			return nil, fmt.Errorf("unexpected segment '%s' in address: %s", remainder[i], address)
		}
	}

	return &AddressComponents{
		ResourceType: resType,
		ResourceName: resName,
		ModulePath:   modulePath,
	}, nil
}
