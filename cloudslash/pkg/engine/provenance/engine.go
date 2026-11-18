// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package provenance

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/providers/terraform"
)

// Engine manages provenance lookup.
type Engine struct {
	RepoRoot string
}

func NewEngine(root string) *Engine {
	return &Engine{RepoRoot: root}
}

// Attribute resolves resource authorship.
func (e *Engine) Attribute(ctx context.Context, resourceID string, state *terraform.TerraformState) (*ProvenanceRecord, error) {
	// 1. Rosetta Bridge: Map Cloud ID -> Terraform Address
	bridge := NewStateBridge()
	rawAddr, err := bridge.FindAddressByPhysicalID(state, resourceID)
	if err != nil {
		return nil, fmt.Errorf("rosetta bridge failed: %w", err)
	}
	if rawAddr == "" {
		return nil, fmt.Errorf("resource ID %s not found in state", resourceID)
	}

	// 2. Address Normalizer: Normalize Address
	normalizer := NewAddressNormalizer()
	cleanAddr := normalizer.Normalize(rawAddr)

	// 3. Parse Address Components
	components, err := normalizer.ParseAddress(cleanAddr)
	if err != nil {
		return nil, fmt.Errorf("address parsing failed for %s: %w", cleanAddr, err)
	}

	// 4. HCL Parser: Locate Resource with Module Traversal
	// We use the new FindResourceRecursive
	loc, err := FindResourceRecursive(e.RepoRoot, components.ResourceType, components.ResourceName, components.ModulePath)
	if err != nil {
		return nil, fmt.Errorf("AST lookup failed: %w", err)
	}

	// 5. Blame Stamp: Unix Time and Author
	blame, err := GetBlame(ctx, loc.FilePath, loc.StartLine, loc.EndLine)
	if err != nil {
		return nil, fmt.Errorf("git blame failed: %w", err)
	}

	// Build record.
	rec := &ProvenanceRecord{
		ResourceID: resourceID,
		TFAddress:  rawAddr,                     // Keep original address for debug/UI
		FilePath:   filepath.Base(loc.FilePath), // relative path better?
		LineStart:  loc.StartLine,
		LineEnd:    loc.EndLine,
		Author:     blame.Author,
		CommitHash: blame.Hash,
		CommitDate: blame.Date,
		Message:    blame.Message,
	}

	// Check statute of limitations (1 year).
	if time.Since(blame.Date) > 365*24*time.Hour {
		rec.IsLegacy = true
	}

	return rec, nil
}

// AttributeByAddress resolves resource authorship using a known Terraform address.
// This bypasses the need for the full TerraformState object.
func (e *Engine) AttributeByAddress(ctx context.Context, resourceID, tfAddress string) (*ProvenanceRecord, error) {
	// 2. Address Normalizer: Normalize Address
	normalizer := NewAddressNormalizer()
	cleanAddr := normalizer.Normalize(tfAddress)

	// 3. Parse Address Components
	components, err := normalizer.ParseAddress(cleanAddr)
	if err != nil {
		return nil, fmt.Errorf("address parsing failed for %s: %w", cleanAddr, err)
	}

	// 4. HCL Parser: Locate Resource with Module Traversal
	loc, err := FindResourceRecursive(e.RepoRoot, components.ResourceType, components.ResourceName, components.ModulePath)
	if err != nil {
		return nil, fmt.Errorf("AST lookup failed: %w", err)
	}

	// 5. Blame Stamp: Unix Time and Author
	blame, err := GetBlame(ctx, loc.FilePath, loc.StartLine, loc.EndLine)
	if err != nil {
		return nil, fmt.Errorf("git blame failed: %w", err)
	}

	// Build record.
	rec := &ProvenanceRecord{
		ResourceID: resourceID,
		TFAddress:  tfAddress,
		FilePath:   filepath.Base(loc.FilePath),
		LineStart:  loc.StartLine,
		LineEnd:    loc.EndLine,
		Author:     blame.Author,
		CommitHash: blame.Hash,
		CommitDate: blame.Date,
		Message:    blame.Message,
	}

	// Check statute of limitations (1 year).
	if time.Since(blame.Date) > 365*24*time.Hour {
		rec.IsLegacy = true
	}

	return rec, nil
}
