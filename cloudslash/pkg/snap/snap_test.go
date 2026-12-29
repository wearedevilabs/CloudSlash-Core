// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package snap

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// buildTestGraph returns a graph with 3 nodes: one active-waste, one
// ignored-waste, and one healthy resource.
func buildTestGraph(t *testing.T) *graph.Graph {
	t.Helper()
	g := graph.NewGraph()

	add := func(id string, cost float64, isWaste, ignored bool) {
		t.Helper()
		c, err := crn.Parse(id)
		if err != nil {
			t.Fatalf("bad test CRN %q: %v", id, err)
		}
		g.Mu.Lock()
		g.Store.AddNode(&graph.Node{
			CRN:        c,
			Cost:       cost,
			IsWaste:    isWaste,
			Ignored:    ignored,
			Properties: map[string]interface{}{"team": "infra"},
		})
		g.Mu.Unlock()
	}

	add("crn:devi:aws:us-east-1:compute:ec2:acct150:i-1", 50, true, false)
	add("crn:devi:aws:us-east-1:compute:ec2:acct150:i-2", 30, true, true)
	add("crn:devi:aws:us-east-1:storage:s3:acct150:b-1", 10, false, false)
	return g
}

func TestSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	g := buildTestGraph(t)

	if err := Save(g, dir); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// Snapshot file must exist.
	if _, err := os.Stat(filepath.Join(dir, SnapFile)); err != nil {
		t.Fatalf("snapshot file not written: %v", err)
	}

	ng, meta, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if meta == nil {
		t.Fatal("Load returned nil metadata")
	}
	if meta.NodeCount != 3 {
		t.Errorf("NodeCount = %d, want 3", meta.NodeCount)
	}
	// Waste count and savings count only the non-ignored waste node (i-1).
	if meta.WasteCount != 1 {
		t.Errorf("WasteCount = %d, want 1", meta.WasteCount)
	}
	if meta.TotalSavings != 50 {
		t.Errorf("TotalSavings = %v, want 50", meta.TotalSavings)
	}

	ng.CloseAndWait()
	count := 0
	for range ng.GetNodes() {
		count++
	}
	if count != 3 {
		t.Errorf("loaded graph has %d nodes, want 3", count)
	}
}

func TestSaveNilGraphIsNoOp(t *testing.T) {
	dir := t.TempDir()
	if err := Save(nil, dir); err != nil {
		t.Fatalf("Save(nil) = %v, want nil", err)
	}
	if _, err := os.Stat(filepath.Join(dir, SnapFile)); !os.IsNotExist(err) {
		t.Errorf("Save(nil) should not create the snapshot file (got stat err %v)", err)
	}
}

func TestLoadMissingSnapshotReturnsNil(t *testing.T) {
	g, meta, err := Load(t.TempDir())
	if err != nil {
		t.Fatalf("Load on missing snapshot: %v", err)
	}
	if g != nil || meta != nil {
		t.Errorf("missing snapshot: got (%v, %v), want (nil, nil)", g, meta)
	}
}

func TestLoadFromPathMissingFileErrors(t *testing.T) {
	if _, _, err := LoadFromPath(filepath.Join(t.TempDir(), "nope.snap")); err == nil {
		t.Error("LoadFromPath on missing file should return an error")
	}
}

func TestListSnapshotsSortedNewestFirst(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.snap", "b.snap", "c.snap"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	got := ListSnapshots(dir)
	if len(got) != 3 {
		t.Fatalf("ListSnapshots len = %d, want 3", len(got))
	}
	if got[0] != "c.snap" || got[2] != "a.snap" {
		t.Errorf("ListSnapshots = %v, want reverse-sorted [c b a]", got)
	}
}

func TestListSnapshotsMissingDirIsEmpty(t *testing.T) {
	if got := ListSnapshots(filepath.Join(t.TempDir(), "nope")); len(got) != 0 {
		t.Errorf("ListSnapshots on missing dir len = %d, want 0", len(got))
	}
}

func TestSafePropsNormalizesUnsupportedValues(t *testing.T) {
	in := map[string]interface{}{
		"ok":     "kept",
		"count":  3,
		"struct": struct{ X int }{X: 1},
		"nested": map[string]interface{}{"deep": "v"},
		"nilval": nil,
	}
	out := safeProps(in)
	if out["ok"] != "kept" {
		t.Errorf("string prop not preserved: %v", out["ok"])
	}
	if out["count"] != 3 {
		t.Errorf("int prop not preserved: %v", out["count"])
	}
	// Unsupported struct values are stringified so gob never panics.
	if _, ok := out["struct"].(string); !ok {
		t.Errorf("struct prop should be stringified, got %T", out["struct"])
	}
	if nested, ok := out["nested"].(map[string]interface{}); !ok || nested["deep"] != "v" {
		t.Errorf("nested map not recursed: %v", out["nested"])
	}
}

func TestSafePropsNilInput(t *testing.T) {
	if got := safeProps(nil); got != nil {
		t.Errorf("safeProps(nil) = %v, want nil", got)
	}
}
