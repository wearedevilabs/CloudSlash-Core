// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package ops

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	sdkcrn "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/remediation"
)

// ExportRemediationDraft writes an unsigned, single-resource plan for the CLI's
// reviewed remediation path. It never loads a plugin or mutates a resource.
// UI action IDs requiring parameters cannot safely become executable verbs.
func ExportRemediationDraft(directory, resourceID, actionID string) (string, error) {
	resource, err := sdkcrn.Parse(resourceID)
	if err != nil {
		return "", fmt.Errorf("cannot prepare action without a valid resource CRN: %w", err)
	}
	switch actionID {
	case "stop", "start", "delete", "terminate":
	default:
		return "", fmt.Errorf("action %q has no supported plan mapping; use the provider's documented workflow", actionID)
	}
	file, err := os.CreateTemp(directory, "cloudslash-remediation-*.json")
	if err != nil {
		return "", fmt.Errorf("create remediation draft: %w", err)
	}
	path := file.Name()
	complete := false
	defer func() {
		_ = file.Close()
		if !complete {
			_ = os.Remove(path)
		}
	}()
	plan := remediation.Plan{
		PlanID:    "local-" + filepath.Base(path),
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
		CreatedBy: "local-tui",
		Actions:   []remediation.Action{{CRN: resource.String(), ResourceType: resource.Type, Action: actionID, Reason: "User-selected TUI action; review resource identity and impact before execution"}},
	}
	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(plan); err != nil {
		return "", fmt.Errorf("write remediation draft: %w", err)
	}
	if err := file.Close(); err != nil {
		return "", fmt.Errorf("close remediation draft: %w", err)
	}
	complete = true
	return path, nil
}
