// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package quarantine

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/crdt"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/state"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/google/uuid"
)

// Manifest represents the "Soul" of the resource - its pre-quarantine state.
// We keep this struct for backward compatibility in the JSON, but now it's mostly a map.
type Manifest struct {
	OriginalSGs      []string          `json:"original_sgs"`
	OriginalIAMRoles []string          `json:"original_iam_roles"`
	WLHash           string            `json:"wl_hash"`
	QuarantineDate   time.Time         `json:"quarantine_date"`
	RiskScore        int               `json:"risk_score"`
	PluginData       map[string]string `json:"plugin_data"`
}

// PluginRegistry defines the interface for retrieving provider plugins.
type PluginRegistry interface {
	// Using a simpler interface to avoid external dependencies
	Get(provider string) (interface{}, error)
}

// QuarantineManager handles the forensic isolation.
type QuarantineManager struct {
	PluginRegistry PluginRegistry
	Graph          *graph.Graph
	Hasher         interface {
		ComputeSubgraphHash(g *graph.Graph, rootID crn.CRN) (string, error)
	}
	// StateBackend provides crash-safe durable storage for in-flight quarantine
	// actions. Every isolate action is written as PENDING before execution and
	// marked COMPLETED after success. On daemon restart, ListPendingIntents()
	// surfaces any actions that crashed mid-flight for recovery. Nil-safe —
	// when nil, quarantine proceeds without durable intent tracking.
	StateBackend state.StateBackend
}

// Isolate quarantines a node with durable intent tracking.
func (qm *QuarantineManager) Isolate(ctx context.Context, node *graph.Node) error {
	// 0. Write durable intent BEFORE any side effects. If we crash after the
	// plugin call but before the graph update, the pending intent surfaces on
	// restart so the daemon can reconcile.
	var intentID string
	if qm.StateBackend != nil {
		intentID = uuid.NewString()

		// Create a DeltaState to track the intent
		deltaState := crdt.NewDeltaState(node.CRN.String())
		deltaState.Apply(crdt.Delta{
			Field: "status",
			Value: "pending",
			TS:    time.Now().UnixNano(),
		})
		deltaState.Apply(crdt.Delta{
			Field: "action",
			Value: "Isolate",
			TS:    time.Now().UnixNano(),
		})
		deltaState.Apply(crdt.Delta{
			Field: "target_crn",
			Value: node.CRN.String(),
			TS:    time.Now().UnixNano(),
		})
		deltaState.Apply(crdt.Delta{
			Field: "risk_score",
			Value: node.RiskScore,
			TS:    time.Now().UnixNano(),
		})
		deltaState.Apply(crdt.Delta{
			Field: "provider",
			Value: node.CRN.Provider,
			TS:    time.Now().UnixNano(),
		})

		if err := qm.StateBackend.SaveIntent(ctx, state.IntentTypeAction, intentID, deltaState); err != nil {
			slog.Warn("quarantine: failed to write durable intent, proceeding without crash recovery",
				"crn", node.CRN, "error", err)
			// Non-fatal: quarantine still executes, just without crash-recovery guarantee.
			intentID = ""
		}
	}

	// 1. Calculate WL Hash for Integrity Check
	var wlHash string
	if qm.Hasher != nil {
		var err error
		wlHash, err = qm.Hasher.ComputeSubgraphHash(qm.Graph, node.CRN)
		if err != nil {
			return fmt.Errorf("failed to compute wl hash: %w", err)
		}
	}

	// 2. Resolve the Provider Plugin (e.g., "aws", "gcp")
	pluginRaw, err := qm.PluginRegistry.Get(node.CRN.Provider)
	if err != nil {
		return fmt.Errorf("no protocols loaded for provider: %s", node.CRN.Provider)
	}
	plugin, ok := pluginRaw.(interface {
		ApplyQuarantine(ctx context.Context, crn string, properties map[string]string) (bool, map[string]string, error)
	})
	if !ok {
		return fmt.Errorf("plugin %s does not support ApplyQuarantine", node.CRN.Provider)
	}

	// 3. Delegate to the Plugin (The "Integration Engine")
	// SAU is the judge; the Plugin is the executioner.
	props := sanitizeProperties(node.Properties)

	success, manifestData, err := plugin.ApplyQuarantine(ctx, node.CRN.String(), props)
	if err != nil {
		return fmt.Errorf("protocol failure: %w", err)
	}
	if !success {
		return fmt.Errorf("plugin refused quarantine")
	}

	// 4. Update the graph node to reflect quarantine status.
	manifest := Manifest{
		QuarantineDate: time.Now(),
		RiskScore:      node.RiskScore,
		WLHash:         wlHash,
		PluginData:     manifestData,
	}

	qm.Graph.Store.UpdateNode(node.GraphID, func(n *graph.Node) {
		n.Phase = graph.PhaseQuarantined
		n.Properties["sau_manifest"] = manifest
	})

	// 5. Mark intent as completed — crash between steps 3 and 5 is recoverable
	// because the intent stays PENDING and surfaces on restart.
	if qm.StateBackend != nil && intentID != "" {
		// Update the DeltaState to mark as completed
		deltaState := crdt.NewDeltaState(node.CRN.String())
		deltaState.Apply(crdt.Delta{
			Field: "status",
			Value: "completed",
			TS:    time.Now().UnixNano(),
		})

		if err := qm.StateBackend.SaveIntent(ctx, state.IntentTypeAction, intentID, deltaState); err != nil {
			slog.Warn("quarantine: failed to mark intent completed",
				"crn", node.CRN, "intent_id", intentID, "error", err)
		}
	}

	return nil
}

// sanitizeProperties converts a resource property map to map[string]string for gRPC transport.
//
// Two-pass strategy:
//   - Scalar fast-path: string, bool, and all numeric types convert directly.
//   - Complex-type path: maps, slices, and structs are JSON-marshaled so the
//     receiving plugin can unmarshal them back to structured data.
//
// Plugin authors: values that are maps or slices are JSON strings in the serialized
// form. JSON-unmarshal them to recover the original structure.
func sanitizeProperties(props map[string]interface{}) map[string]string {
	out := make(map[string]string, len(props))
	for k, v := range props {
		out[k] = serializePropertyValue(v)
	}
	return out
}

// serializePropertyValue converts a single property value to its string representation.
// Exported for use by the plugin SDK documentation generator.
func serializePropertyValue(v interface{}) string {
	switch x := v.(type) {
	case string:
		return x
	case bool:
		if x {
			return "true"
		}
		return "false"
	case int:
		return strconv.Itoa(x)
	case int8:
		return strconv.FormatInt(int64(x), 10)
	case int16:
		return strconv.FormatInt(int64(x), 10)
	case int32:
		return strconv.FormatInt(int64(x), 10)
	case int64:
		return strconv.FormatInt(x, 10)
	case uint:
		return strconv.FormatUint(uint64(x), 10)
	case uint8:
		return strconv.FormatUint(uint64(x), 10)
	case uint16:
		return strconv.FormatUint(uint64(x), 10)
	case uint32:
		return strconv.FormatUint(uint64(x), 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	case float32:
		return strconv.FormatFloat(float64(x), 'f', -1, 32)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case nil:
		return ""
	default:
		// Maps, slices, structs: JSON-marshal for structured transport.
		// The receiving plugin should json.Unmarshal this value to recover structure.
		b, err := json.Marshal(x)
		if err != nil {
			// Last resort — visible in logs as non-parseable, never silently dropped.
			slog.Warn("quarantine: property could not be JSON-marshaled, using fmt fallback",
				"key", "unknown", "type", fmt.Sprintf("%T", x))
			return fmt.Sprintf("%v", x)
		}
		return string(b)
	}
}
