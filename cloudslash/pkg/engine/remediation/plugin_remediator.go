// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package remediation

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/crdt"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/DrSkyle/cloudslash/v2/pkg/resource"
)

// PluginRemediator is a provider-agnostic SafeRemediator that delegates the
// actual cloud mutation to a provider plugin's Remediator service over gRPC.
// The core never touches a cloud SDK; the plugin (running as its own process)
// performs the mutation and returns a rollback snapshot.
type PluginRemediator struct {
	Remediator shared.Remediator
	Action     string // e.g. "stop", "delete", "throttle"
}

// NewPluginRemediator builds a plugin-backed remediator for a given action.
func NewPluginRemediator(r shared.Remediator, action string) *PluginRemediator {
	return &PluginRemediator{Remediator: r, Action: action}
}

// DefaultActionForType maps a resource type to a conservative generic verb.
// The provider plugin interprets the verb per cloud (e.g. "stop" on an EC2
// instance becomes tag + StopInstances; on an EBS volume it still snapshots
// and deletes). Core callers use this so they never encode cloud specifics.
// Canonical (provider-neutral) types resolve via the resource vocabulary;
// unknown types fall back to "delete".
func DefaultActionForType(provider, typ string) string {
	if c, ok := resource.CanonicalType(strings.ToLower(provider), typ); ok {
		typ = c
	}
	switch typ {
	case resource.ComputeInstance, resource.ManagedDatabase,
		resource.ContainerCluster, resource.ContainerService:
		return "stop"
	default:
		return "delete"
	}
}

// PreFlight validates the remediation without side effects by asking the plugin
// to dry-run the action (protection flags, in-use state, etc.).
func (r *PluginRemediator) PreFlight(ctx context.Context, node *graph.Node) error {
	resp, err := r.Remediator.Remediate(ctx, node.CRN.String(), r.Action, nodePropertyStrings(node), true)
	if err != nil {
		return err
	}
	if resp == nil {
		return fmt.Errorf("plugin returned no remediation response")
	}
	if !resp.Success {
		return fmt.Errorf("%s", resp.Error)
	}
	return nil
}

// RecordState serialises the pre-remediation identity into a CRDT DeltaState
// before the destructive call. The plugin's returned snapshot (held in the node
// after Purge) is the authoritative rollback payload.
func (r *PluginRemediator) RecordState(ctx context.Context, node *graph.Node) (*crdt.DeltaState, error) {
	state := crdt.NewDeltaState(node.CRN.String())
	state.Apply(crdt.Delta{Field: "id", Value: node.IDStr(), TS: time.Now().UnixNano()})
	state.Apply(crdt.Delta{Field: "type", Value: node.TypeStr(), TS: time.Now().UnixNano()})
	state.Apply(crdt.Delta{Field: "action", Value: r.Action, TS: time.Now().UnixNano()})
	state.Apply(crdt.Delta{Field: "status", Value: "pre-purge", TS: time.Now().UnixNano()})
	return state, nil
}

// Purge executes the real remediation via the plugin and stores the returned
// snapshot for the undo path.
func (r *PluginRemediator) Purge(ctx context.Context, node *graph.Node) error {
	resp, err := r.Remediator.Remediate(ctx, node.CRN.String(), r.Action, nodePropertyStrings(node), false)
	if err != nil {
		return err
	}
	if resp == nil {
		return fmt.Errorf("plugin returned no remediation response")
	}
	if !resp.Success {
		return fmt.Errorf("%s", resp.Error)
	}
	if len(resp.Snapshot) > 0 {
		node.Properties["CloudSlash:Snapshot"] = resp.Snapshot
	}
	if resp.Status != "" {
		node.Properties["CloudSlash:RemediationStatus"] = resp.Status
	}
	return nil
}

// nodePropertyStrings flattens node.Properties to map[string]string for gRPC
// transport, adding the CRN region and id the plugin needs.
func nodePropertyStrings(node *graph.Node) map[string]string {
	props := make(map[string]string, len(node.Properties)+2)
	for k, v := range node.Properties {
		if s, ok := v.(string); ok {
			props[k] = s
		} else {
			props[k] = fmt.Sprintf("%v", v)
		}
	}
	props["region"] = node.CRN.Region
	props["id"] = node.CRN.ID
	return props
}
