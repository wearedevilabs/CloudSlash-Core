// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package state

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/storage"
)

// TFState exactly mirrors Terraform State V4 Schema.
// We use pointers for optional fields to differentiate between empty and missing if needed,
// but for core fields value types are fine.
// TFState and TFResource are deprecated in favor of map[string]interface{}.
// We remove the definitions to prevent accidental usage.

// TransactionManager ensures bulletproof AST manipulation.
type TransactionManager struct {
	StateStore   storage.StateStore
	LockProvider storage.LockProvider
	Bucket       string
	StateKey     string
	Region       string
}

// NewTransactionManager creates a new manager.
func NewTransactionManager(store storage.StateStore, locks storage.LockProvider, bucket, key, region string) *TransactionManager {
	return &TransactionManager{
		StateStore:   store,
		LockProvider: locks,
		Bucket:       bucket,
		StateKey:     key,
		Region:       region,
	}
}

// ExciseSafely performs the surgical removal of a resource.
func (tm *TransactionManager) ExciseSafely(ctx context.Context, targetAddress string) error {
	lockResource := tm.Bucket + "/" + tm.StateKey

	// 1. Acquire distributed lock
	lockID, err := tm.LockProvider.AcquireLock(ctx, lockResource)
	if err != nil {
		return fmt.Errorf("sau: could not safely lock state: %w", err)
	}
	defer tm.LockProvider.ReleaseLock(ctx, lockResource, lockID) // Guaranteed unlock

	// 2. Pre-Flight: Check S3 Versioning
	// SAU will refuse to mutate if Versioning is not enabled.
	enabled, err := tm.StateStore.GetBucketVersioning(ctx, tm.Bucket)
	if err != nil {
		return fmt.Errorf("failed to check bucket versioning: %w", err)
	}
	if !enabled {
		return fmt.Errorf("sau: s3 versioning is not enabled on %s. aborting", tm.Bucket)
	}

	// 3. Pull state AND the ETag (Optimistic Concurrency)
	body, eTag, err := tm.StateStore.GetObject(ctx, tm.Bucket, tm.StateKey)
	if err != nil {
		return err
	}
	defer body.Close()

	// Use generic map to preserve all fields
	var state map[string]interface{}
	if err := json.NewDecoder(body).Decode(&state); err != nil {
		return fmt.Errorf("sau: state corruption detected prior to intervention: %w", err)
	}

	// Safety Check: Lineage
	lineage, ok := state["lineage"].(string)
	if !ok || lineage == "" {
		return fmt.Errorf("sau: state file has no lineage. aborting")
	}
	originalLineage := lineage

	// 4. The Surgery
	resources, ok := state["resources"].([]interface{})
	if !ok {
		resources = []interface{}{}
	}

	var healthyResources []interface{}
	resourceRemoved := false

	for _, rawRes := range resources {
		res, ok := rawRes.(map[string]interface{})
		if !ok {
			return fmt.Errorf("sau: malformed resource in state")
		}

		address := fmt.Sprintf("%s.%s", res["type"], res["name"])
		if mod, ok := res["module"].(string); ok && mod != "" {
			address = fmt.Sprintf("%s.%s", mod, address)
		}

		if address == targetAddress {
			resourceRemoved = true
			continue // Drop it from the new array
		}
		healthyResources = append(healthyResources, rawRes)
	}

	if !resourceRemoved {
		return fmt.Errorf("sau: resource %s not found in state", targetAddress)
	}

	// 5. The Critical Step: Strict Serial Incrementation
	state["resources"] = healthyResources

	if serial, ok := state["serial"].(float64); ok {
		state["serial"] = int64(serial) + 1
	} else {
		return fmt.Errorf("sau: serial number missing or invalid")
	}

	// Lineage Double-Check
	if state["lineage"] != originalLineage {
		return fmt.Errorf("sau: lineage mutated during surgery. expected %s, got %s", originalLineage, state["lineage"])
	}

	// 6. Push Back with Atomic Compare-and-Swap
	newStateBytes, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal new state: %w", err)
	}

	if err := tm.StateStore.PutObject(ctx, tm.Bucket, tm.StateKey, bytes.NewReader(newStateBytes), eTag); err != nil {
		return fmt.Errorf("sau: race condition detected. state mutation aborted safely: %w", err)
	}

	return nil
}
