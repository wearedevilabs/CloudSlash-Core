// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package snap provides lightweight graph snapshot persistence.
// After a scan completes, the engine saves the resulting graph to
// ~/.cloudslash/graph.snap (gob-encoded). cloudslash repl loads
// this snapshot on startup so queries run against real scan data.
package snap

import (
	"encoding/gob"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/DrSkyle/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// SnapFile is the filename written inside cacheDir.
const SnapFile = "graph.snap"

// Metadata is stored alongside each snapshot.
type Metadata struct {
	SavedAt      time.Time
	NodeCount    int
	WasteCount   int
	TotalSavings float64
}

// Snapshot is the persisted form of a graph scan.
type Snapshot struct {
	Meta  Metadata
	Nodes []SnapNode
	Edges []SnapEdge
}

// SnapNode is a serialisable representation of graph.Node.
type SnapNode struct {
	CRN         string
	Properties  map[string]interface{}
	Cost        float64
	IsWaste     bool
	Ignored     bool
	WasteReason string
	RiskScore   int
	Traits      []string
}

// SnapEdge is a serialisable representation of a directed graph edge.
type SnapEdge struct {
	SourceCRN string
	TargetCRN string
	Type      graph.EdgeType
	Weight    int
}

func init() {
	// Register interface types used in Properties maps so gob can encode them.
	gob.Register(map[string]interface{}{})
	gob.Register(map[string]string{})
	gob.Register([]interface{}{})
	gob.Register([]string{})
	gob.Register(time.Time{})
}

// Save encodes the graph as a snapshot to cacheDir/graph.snap.
func Save(g *graph.Graph, cacheDir string) error {
	if g == nil {
		return nil
	}
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		return fmt.Errorf("snap: mkdir: %w", err)
	}

	snap := Snapshot{
		Meta: Metadata{SavedAt: time.Now()},
	}

	g.Mu.RLock()
	for n := range g.GetNodes() {
		srcCRN := n.IDStr()
		snap.Nodes = append(snap.Nodes, SnapNode{
			CRN:         srcCRN,
			Properties:  safeProps(n.Properties),
			Cost:        n.Cost,
			IsWaste:     n.IsWaste,
			Ignored:     n.Ignored,
			WasteReason: n.WasteReason,
			RiskScore:   n.RiskScore,
			Traits:      append([]string(nil), n.Traits...),
		})
		snap.Meta.NodeCount++
		if n.IsWaste && !n.Ignored {
			snap.Meta.WasteCount++
			snap.Meta.TotalSavings += n.Cost
		}
		for _, e := range g.GetEdges(n.GraphID) {
			if target := g.GetNodeByID(e.TargetID); target != nil {
				snap.Edges = append(snap.Edges, SnapEdge{
					SourceCRN: srcCRN,
					TargetCRN: target.IDStr(),
					Type:      e.Type,
					Weight:    e.Weight,
				})
			}
		}
	}
	g.Mu.RUnlock()

	path := filepath.Join(cacheDir, SnapFile)
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("snap: create file: %w", err)
	}
	defer f.Close()

	if err := gob.NewEncoder(f).Encode(snap); err != nil {
		return fmt.Errorf("snap: encode: %w", err)
	}

	// Persist a timestamped copy into snapshots/ for historical diffing
	snapDir := filepath.Join(cacheDir, "snapshots")
	if err := os.MkdirAll(snapDir, 0755); err == nil {
		historyPath := filepath.Join(snapDir, fmt.Sprintf("snapshot-%s.snap", time.Now().UTC().Format("2006-01-02-150405")))
		if hf, err := os.Create(historyPath); err == nil {
			_ = gob.NewEncoder(hf).Encode(snap)
			hf.Close()
		}
	}

	return nil
}

// Load restores a graph from cacheDir/graph.snap.
// Returns (nil, nil) if no snapshot exists yet — callers fall back gracefully.
func Load(cacheDir string) (*graph.Graph, *Metadata, error) {
	path := filepath.Join(cacheDir, SnapFile)
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, nil // no snapshot yet — not an error
	}
	defer f.Close()

	var snap Snapshot
	if err := gob.NewDecoder(f).Decode(&snap); err != nil {
		return nil, nil, fmt.Errorf("snap: decode: %w", err)
	}

	return restoreSnapshot(&snap), &snap.Meta, nil
}

// LoadFromPath restores a graph from an explicit file path.
// Used by cloudslash diff to compare arbitrary snapshot files.
func LoadFromPath(path string) (*graph.Graph, *Metadata, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, fmt.Errorf("snap: open %s: %w", path, err)
	}
	defer f.Close()

	var snap Snapshot
	if err := gob.NewDecoder(f).Decode(&snap); err != nil {
		return nil, nil, fmt.Errorf("snap: decode %s: %w", path, err)
	}

	return restoreSnapshot(&snap), &snap.Meta, nil
}

func restoreSnapshot(s *Snapshot) *graph.Graph {
	g := graph.NewGraph()
	crnByStr := make(map[string]crn.CRN, len(s.Nodes))
	for _, sn := range s.Nodes {
		parsedCRN, err := crn.Parse(sn.CRN)
		if err != nil {
			parsedCRN = crn.New("unknown", "", "snap", "node", "current", sn.CRN)
		}
		crnByStr[sn.CRN] = parsedCRN
		props := sn.Properties
		if props == nil {
			props = make(map[string]interface{})
		}
		props["_snap_cost"] = sn.Cost
		props["_snap_is_waste"] = sn.IsWaste
		props["_snap_ignored"] = sn.Ignored
		_ = g.AddNode(parsedCRN, props)
	}
	for _, se := range s.Edges {
		src, okSrc := crnByStr[se.SourceCRN]
		dst, okDst := crnByStr[se.TargetCRN]
		if !okSrc || !okDst {
			continue
		}
		edgeType := se.Type
		if edgeType == "" {
			edgeType = graph.EdgeTypeUses
		}
		_ = g.AddTypedEdge(src, dst, edgeType, se.Weight)
	}
	// Drain async opChan so all nodes and edges are materialized before hydrating fields.
	g.CloseAndWait()
	g.Mu.Lock()
	for _, sn := range s.Nodes {
		if parsed, ok := crnByStr[sn.CRN]; ok {
			if node := g.GetNode(parsed); node != nil {
				node.Cost = sn.Cost
				node.IsWaste = sn.IsWaste
				node.Ignored = sn.Ignored
				node.WasteReason = sn.WasteReason
				node.RiskScore = sn.RiskScore
				node.Traits = append([]string(nil), sn.Traits...)
			}
		}
	}
	g.Mu.Unlock()
	return g
}

// ListSnapshots returns the names of snapshot files under dir, sorted newest
// first. A missing directory yields an empty slice.
func ListSnapshots(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	return names
}

// safeProps deep-copies properties, converting any non-gob-compatible values
// to their string representation so the encoder never panics.
func safeProps(in map[string]interface{}) map[string]interface{} {
	if in == nil {
		return nil
	}
	out := make(map[string]interface{}, len(in))
	for k, v := range in {
		switch val := v.(type) {
		case string, bool, int, int32, int64, float32, float64, uint, uint64:
			out[k] = val
		case map[string]string:
			out[k] = val
		case map[string]interface{}:
			out[k] = safeProps(val)
		case time.Time:
			out[k] = val
		default:
			out[k] = fmt.Sprintf("%v", val)
		}
	}
	return out
}
