// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package ops

import (
	"encoding/json"
	"os"
	"runtime"
	"testing"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/remediation"
)

func TestExportRemediationDraft(t *testing.T) {
	directory := t.TempDir()
	resource := "crn:devi:aws:us-east-1:ec2:instance:123:i-1"
	path, err := ExportRemediationDraft(directory, resource, "stop")
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("plan permissions: %v", info.Mode())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var plan remediation.Plan
	if err := json.Unmarshal(data, &plan); err != nil {
		t.Fatal(err)
	}
	if len(plan.Actions) != 1 || plan.Actions[0].CRN != resource || plan.Actions[0].Action != "stop" || plan.Signature != "" {
		t.Fatalf("unexpected plan: %+v", plan)
	}
}

func TestExportRemediationDraftRejectsUnmappedActionsAndInvalidIdentity(t *testing.T) {
	for _, tc := range []struct{ resource, action string }{
		{"i-123", "delete"},
		{"crn:devi:aws:us-east-1:ec2:instance:123:i-1", "resize"},
		{"crn:devi:aws:us-east-1:ec2:instance:123:i-1", "delete --force"},
	} {
		directory := t.TempDir()
		if _, err := ExportRemediationDraft(directory, tc.resource, tc.action); err == nil {
			t.Fatalf("accepted %+v", tc)
		}
		entries, err := os.ReadDir(directory)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Fatal("rejected action left a draft")
		}
	}
}
