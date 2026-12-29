// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/DrSkyle/cloudslash/v2/pkg/snap"
)

func TestMCPServerInitializeListAndTools(t *testing.T) {
	g := graph.NewGraph()
	cApp, _ := crn.Parse("crn:devi:aws:us-east-1:ec2:instance:123:app-01")
	cVol, _ := crn.Parse("crn:devi:aws:us-east-1:ec2:volume:123:vol-01")
	_ = g.AddNode(cApp, map[string]any{"name": "app-01", "tags": map[string]any{"env": "prod"}})
	_ = g.AddNode(cVol, map[string]any{"name": "vol-01", "State": "available", "is_waste": true})
	_ = g.AddTypedEdge(cApp, cVol, graph.EdgeTypeAttachedTo, 1)
	g.CloseAndWait()
	g.GetNode(cApp).Cost = 200
	g.GetNode(cVol).Cost = 64
	g.GetNode(cVol).IsWaste = true
	g.GetNode(cVol).WasteReason = "Unattached volume"

	srv := &mcpServer{
		loadGraph: func(ctx context.Context) (*graph.Graph, *snap.Metadata, error) {
			return g, &snap.Metadata{}, nil
		},
	}

	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"cloudslash_graph_summary","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"cloudslash_blast_radius","arguments":{"crn":"crn:devi:aws:us-east-1:ec2:volume:123:vol-01"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"cloudslash_evaluate_cel","arguments":{"expression":"cost > 50.0 && is_waste"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"cloudslash_compile_plan","arguments":{}}}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := srv.serve(context.Background(), strings.NewReader(input), &out); err != nil {
		t.Fatalf("serve error: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 6 {
		t.Fatalf("expected 6 JSON-RPC responses (notification ignored), got %d:\n%s", len(lines), out.String())
	}

	// Verify initialize
	if !strings.Contains(lines[0], `"protocolVersion":"2024-11-05"`) || !strings.Contains(lines[0], `"cloudslash-horizon"`) {
		t.Fatalf("unexpected initialize response: %s", lines[0])
	}
	// Verify tools/list exposes all 7 tools
	for _, tool := range []string{"cloudslash_graph_summary", "cloudslash_findings", "cloudslash_query_resources", "cloudslash_blast_radius", "cloudslash_evaluate_cel", "cloudslash_compile_plan", "cloudslash_list_plugins"} {
		if !strings.Contains(lines[1], tool) {
			t.Fatalf("tools/list missing %s", tool)
		}
	}
	// Verify summary counts
	if !strings.Contains(lines[2], `\"node_count\": 2`) || !strings.Contains(lines[2], `\"waste_count\": 1`) {
		t.Fatalf("unexpected summary response: %s", lines[2])
	}
	// Verify blast radius finds app-01 as inbound dependent of vol-01
	if !strings.Contains(lines[3], `\"blast_radius_count\": 1`) || !strings.Contains(lines[3], "app-01") || !strings.Contains(lines[3], `\"safe_to_mutate\": false`) {
		t.Fatalf("unexpected blast radius response: %s", lines[3])
	}
	// Verify live CEL evaluation matched exactly 1 node (vol-01)
	if !strings.Contains(lines[4], `\"matched_count\": 1`) || !strings.Contains(lines[4], "vol-01") {
		t.Fatalf("unexpected CEL evaluation response: %s", lines[4])
	}
	// Verify read-only plan compilation
	var planResp mcpRPCResponse
	if err := json.Unmarshal([]byte(lines[5]), &planResp); err != nil || planResp.Error != nil {
		t.Fatalf("unexpected plan response: %s", lines[5])
	}
	if !strings.Contains(lines[5], `\"read_only\": true`) {
		t.Fatalf("compile_plan response missing read_only marker: %s", lines[5])
	}
}

func TestMCPFindingsAndHTTPTransport(t *testing.T) {
	g := graph.NewGraph()
	cKeep, _ := crn.Parse("crn:devi:aws:us-east-1:ec2:instance:123:app-01")
	cWaste, _ := crn.Parse("crn:devi:aws:us-east-1:ec2:volume:123:vol-waste")
	_ = g.AddNode(cKeep, map[string]any{"name": "app-01"})
	_ = g.AddNode(cWaste, map[string]any{"name": "vol-waste"})
	g.CloseAndWait()
	g.GetNode(cKeep).Cost = 300
	g.GetNode(cWaste).Cost = 88
	g.GetNode(cWaste).IsWaste = true
	g.GetNode(cWaste).WasteReason = "Idle EBS volume"

	srv := &mcpServer{
		loadGraph: func(ctx context.Context) (*graph.Graph, *snap.Metadata, error) {
			return g, &snap.Metadata{}, nil
		},
	}

	ts := httptest.NewServer(srv.httpHandler())
	defer ts.Close()

	// Health check
	hResp, err := http.Get(ts.URL + "/health")
	if err != nil {
		t.Fatalf("GET /health: %v", err)
	}
	hBody, _ := io.ReadAll(hResp.Body)
	hResp.Body.Close()
	if hResp.StatusCode != http.StatusOK || !strings.Contains(string(hBody), `"read_only":true`) {
		t.Fatalf("unexpected /health response: status=%d body=%s", hResp.StatusCode, string(hBody))
	}

	// GET /mcp rejected
	getResp, err := http.Get(ts.URL + "/mcp")
	if err != nil {
		t.Fatalf("GET /mcp: %v", err)
	}
	getResp.Body.Close()
	if getResp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for GET /mcp, got %d", getResp.StatusCode)
	}

	// POST /mcp calling cloudslash_findings
	reqBody := `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"cloudslash_findings","arguments":{"limit":10}}}`
	resp, err := http.Post(ts.URL+"/mcp", "application/json", strings.NewReader(reqBody))
	if err != nil {
		t.Fatalf("POST /mcp: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", resp.StatusCode, string(body))
	}
	sBody := string(body)
	if !strings.Contains(sBody, `\"total_findings\": 1`) || !strings.Contains(sBody, "vol-waste") || strings.Contains(sBody, "app-01") {
		t.Fatalf("unexpected cloudslash_findings HTTP response: %s", sBody)
	}
	if !strings.Contains(sBody, `\"read_only\": true`) {
		t.Fatalf("expected read_only marker in findings response: %s", sBody)
	}

	// Notification returns 202 Accepted
	nResp, err := http.Post(ts.URL+"/mcp", "application/json", strings.NewReader(`{"jsonrpc":"2.0","method":"notifications/initialized"}`))
	if err != nil {
		t.Fatalf("POST notification: %v", err)
	}
	nResp.Body.Close()
	if nResp.StatusCode != http.StatusAccepted {
		t.Fatalf("expected 202 for notification, got %d", nResp.StatusCode)
	}
}

func TestNormalizeLoopbackAddr(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{":8765", "127.0.0.1:8765", false},
		{"127.0.0.1:8765", "127.0.0.1:8765", false},
		{"localhost:9000", "localhost:9000", false},
		{"[::1]:8765", "[::1]:8765", false},
		{"0.0.0.0:8765", "", true},
		{"192.168.1.10:8765", "", true},
		{"example.com:8765", "", true},
		{"", "", true},
	}
	for _, tc := range cases {
		got, err := normalizeLoopbackAddr(tc.in)
		if (err != nil) != tc.wantErr {
			t.Fatalf("normalizeLoopbackAddr(%q): err=%v wantErr=%v", tc.in, err, tc.wantErr)
		}
		if !tc.wantErr && got != tc.want {
			t.Fatalf("normalizeLoopbackAddr(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
