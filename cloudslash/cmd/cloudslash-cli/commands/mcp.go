// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/policy"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/remediation"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/DrSkyle/cloudslash/v2/pkg/ops"
	"github.com/DrSkyle/cloudslash/v2/pkg/snap"
	"github.com/DrSkyle/cloudslash/v2/pkg/version"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
)

// McpCmd exposes CloudSlash Core's local infrastructure graph, blast-radius
// analysis, CEL policy engine, and S.A.U. plan compiler as a local read-only
// Model Context Protocol (MCP) server over stdio for AI coding agents.
var McpCmd = &cobra.Command{
	Use:   "mcp",
	Short: "Run a local, read-only MCP server for AI agents (Claude Code, Cursor, Codex, Antigravity)",
	Long: `Starts a local Model Context Protocol (MCP) JSON-RPC 2.0 server over stdio.

Give AI coding assistants (Claude Code, Cursor, Windsurf, Antigravity, Codex)
safe, read-only access to your local CloudSlash infrastructure graph, blast-radius
edges, live CEL policy evaluation, and reviewable S.A.U. plan compilation — with
zero cloud credentials ever exposed to the model and zero direct mutations.

Run 'cs mcp config' to print ready-to-paste client configs.`,
	RunE: runMCPServer,
}

var mcpConfigCmd = &cobra.Command{
	Use:   "config",
	Short: "Print ready-to-paste MCP configuration for Claude Code, Cursor, Antigravity, and Claude Desktop",
	Run:   runMCPConfig,
}

var mcpHTTPAddr string

func init() {
	McpCmd.Flags().StringVar(&mcpHTTPAddr, "http", "", "Serve streamable HTTP MCP JSON-RPC on a loopback address (e.g. :8765 binds to 127.0.0.1:8765); defaults to stdio")
	McpCmd.AddCommand(mcpConfigCmd)
}

func runMCPConfig(cmd *cobra.Command, args []string) {
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#F4F4F5"))
	accent := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#5BA899"))
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#71717A"))

	bin := "cs"
	if exe, err := os.Executable(); err == nil && filepath.Base(exe) != "" {
		// Prefer clean `cs` on PATH when installed via Homebrew or /usr/local/bin.
		if !strings.Contains(exe, "go-build") {
			bin = "cs"
		}
	}

	fmt.Println(title.Render("CLOUDSLASH HORIZON — LOCAL MCP SERVER CONFIG"))
	fmt.Println(dim.Render("  100% local stdio (default) or loopback HTTP (--http :8765) · strictly read-only · zero cloud keys sent to LLMs"))
	fmt.Println()

	fmt.Println(accent.Render("1. Claude Code (CLI):"))
	fmt.Printf("   claude mcp add cloudslash -- %s mcp\n", bin)
	fmt.Println()

	fmt.Println(accent.Render("2. Claude Desktop (claude_desktop_config.json):"))
	fmt.Printf(`   {
     "mcpServers": {
       "cloudslash": {
         "command": %q,
         "args": ["mcp"]
       }
     }
   }
`, bin)
	fmt.Println()

	fmt.Println(accent.Render("3. Cursor (.cursor/mcp.json):"))
	fmt.Printf(`   {
     "mcpServers": {
       "cloudslash": {
         "command": %q,
         "args": ["mcp"]
       }
     }
   }
`, bin)
	fmt.Println()

	fmt.Println(accent.Render("4. Antigravity (mcp_config.json):"))
	fmt.Printf(`   {
     "mcpServers": {
       "cloudslash": {
         "command": %q,
         "args": ["mcp"]
       }
     }
   }
`, bin)
	fmt.Println()

	fmt.Println(accent.Render("5. Codex (~/.codex/config.toml):"))
	fmt.Printf(`   [mcp_servers.cloudslash]
   command = %q
   args = ["mcp"]
`, bin)
	fmt.Println()

	fmt.Println(accent.Render("6. VS Code (.vscode/mcp.json):"))
	fmt.Printf(`   {
     "servers": {
       "cloudslash": {
         "type": "stdio",
         "command": %q,
         "args": ["mcp"]
       }
     }
   }
`, bin)
	fmt.Println()

	fmt.Println(accent.Render("Note — ChatGPT Developer Mode (known limitation):"))
	fmt.Println(dim.Render("  ChatGPT remote MCP requires a public HTTPS URL. CloudSlash binds --http strictly"))
	fmt.Println(dim.Render("  to loopback (127.0.0.1) by default. To connect ChatGPT, expose 'cs mcp --http :8765'"))
	fmt.Println(dim.Render("  only behind your own authenticated HTTPS tunnel, or use 'cs ask --open chatgpt'."))
	fmt.Println()
	fmt.Println(dim.Render("  Exposed tools: cloudslash_graph_summary, cloudslash_findings,"))
	fmt.Println(dim.Render("                 cloudslash_query_resources, cloudslash_blast_radius,"))
	fmt.Println(dim.Render("                 cloudslash_evaluate_cel, cloudslash_compile_plan,"))
	fmt.Println(dim.Render("                 cloudslash_list_plugins"))
}

// ── JSON-RPC 2.0 / MCP stdio protocol ────────────────────────────────────────

type mcpRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *mcpRPCError    `json:"error,omitempty"`
}

type mcpRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpServer struct {
	cacheDir  string
	loadGraph func(ctx context.Context) (*graph.Graph, *snap.Metadata, error)
}

func newMCPServer(cacheDir string) *mcpServer {
	s := &mcpServer{cacheDir: cacheDir}
	s.loadGraph = s.defaultLoadGraph
	return s
}

func (s *mcpServer) defaultLoadGraph(ctx context.Context) (*graph.Graph, *snap.Metadata, error) {
	g, meta, err := snap.Load(s.cacheDir)
	if err != nil {
		return nil, nil, err
	}
	if g == nil {
		return nil, nil, fmt.Errorf("no local snapshot found in %s — run 'cs scan' or 'cs tui' first", s.cacheDir)
	}
	return g, meta, nil
}

func normalizeLoopbackAddr(raw string) (string, error) {
	addr := strings.TrimSpace(raw)
	if addr == "" {
		return "", fmt.Errorf("empty --http address")
	}
	// Bare port (e.g. ":8765") binds strictly to IPv4 loopback.
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", fmt.Errorf("invalid --http address %q (expected :PORT or 127.0.0.1:PORT): %w", raw, err)
	}
	if port == "" {
		return "", fmt.Errorf("missing port in --http address %q", raw)
	}
	if host == "" {
		host = "127.0.0.1"
	}
	if strings.EqualFold(host, "localhost") {
		return net.JoinHostPort(host, port), nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return "", fmt.Errorf("refusing to bind --http to non-loopback address %q (use :PORT, 127.0.0.1:PORT, or [::1]:PORT)", raw)
	}
	return net.JoinHostPort(host, port), nil
}

func (s *mcpServer) httpHandler() http.Handler {
	mux := http.NewServeMux()
	handleRPC := func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/health" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ok","transport":"http","read_only":true}` + "\n"))
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "method not allowed (send JSON-RPC 2.0 via POST)", http.StatusMethodNotAllowed)
			return
		}
		defer r.Body.Close()
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4*1024*1024))
		if err != nil {
			http.Error(w, "request body too large or unreadable", http.StatusBadRequest)
			return
		}
		var req mcpRPCRequest
		if err := json.Unmarshal(body, &req); err != nil {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(mcpRPCResponse{
				JSONRPC: "2.0",
				Error:   &mcpRPCError{Code: -32700, Message: "parse error: " + err.Error()},
			})
			return
		}
		resp := s.handleRequest(r.Context(), req)
		if resp == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}
	mux.HandleFunc("/", handleRPC)
	mux.HandleFunc("/mcp", handleRPC)
	mux.HandleFunc("/health", handleRPC)
	return mux
}

func (s *mcpServer) serveHTTP(ctx context.Context, rawAddr string) error {
	bindAddr, err := normalizeLoopbackAddr(rawAddr)
	if err != nil {
		return err
	}
	httpSrv := &http.Server{
		Addr:              bindAddr,
		Handler:           s.httpHandler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		fmt.Fprintf(os.Stderr, "[cloudslash-mcp] listening on http://%s/mcp (loopback only, read-only)\n", bindAddr)
		if serveErr := httpSrv.ListenAndServe(); serveErr != nil && serveErr != http.ErrServerClosed {
			errCh <- serveErr
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return httpSrv.Shutdown(shutCtx)
	case serveErr := <-errCh:
		return serveErr
	}
}

func runMCPServer(cmd *cobra.Command, args []string) error {
	home, _ := os.UserHomeDir()
	srv := newMCPServer(filepath.Join(home, ".cloudslash"))

	if strings.TrimSpace(mcpHTTPAddr) != "" {
		return srv.serveHTTP(cmd.Context(), mcpHTTPAddr)
	}

	// Reserve real stdout strictly for JSON-RPC frames; isolate all logs to stderr.
	rpcOut := os.Stdout
	os.Stdout = os.Stderr
	log.SetOutput(os.Stderr)
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn})))
	defer func() { os.Stdout = rpcOut }()

	return srv.serve(cmd.Context(), os.Stdin, rpcOut)
}

func (s *mcpServer) serve(ctx context.Context, r io.Reader, w io.Writer) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 10*1024*1024)
	enc := json.NewEncoder(w)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req mcpRPCRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			_ = enc.Encode(mcpRPCResponse{
				JSONRPC: "2.0",
				Error:   &mcpRPCError{Code: -32700, Message: "parse error: " + err.Error()},
			})
			continue
		}
		resp := s.handleRequest(ctx, req)
		if resp != nil {
			if err := enc.Encode(resp); err != nil {
				return err
			}
		}
	}
	return scanner.Err()
}

func (s *mcpServer) handleRequest(ctx context.Context, req mcpRPCRequest) *mcpRPCResponse {
	// JSON-RPC notifications have no id and must not receive a response.
	isNotification := len(req.ID) == 0 || string(req.ID) == "null"

	switch req.Method {
	case "initialize":
		return &mcpRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": "2024-11-05",
				"capabilities": map[string]any{
					"tools": map[string]any{},
				},
				"serverInfo": map[string]any{
					"name":    "cloudslash-horizon",
					"version": strings.TrimPrefix(version.Current, "v"),
				},
			},
		}
	case "notifications/initialized", "notifications/cancelled":
		return nil
	case "ping":
		if isNotification {
			return nil
		}
		return &mcpRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}
	case "tools/list":
		return &mcpRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"tools": mcpToolDefinitions()},
		}
	case "tools/call":
		var params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return &mcpRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &mcpRPCError{Code: -32602, Message: "invalid params: " + err.Error()},
			}
		}
		payload, toolErr := s.callTool(ctx, params.Name, params.Arguments)
		if toolErr != nil {
			return &mcpRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result: map[string]any{
					"isError": true,
					"content": []map[string]any{{"type": "text", "text": toolErr.Error()}},
				},
			}
		}
		raw, _ := json.MarshalIndent(payload, "", "  ")
		return &mcpRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"content": []map[string]any{{"type": "text", "text": string(raw)}},
			},
		}
	default:
		if isNotification {
			return nil
		}
		return &mcpRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &mcpRPCError{Code: -32601, Message: "method not found: " + req.Method},
		}
	}
}

func mcpToolDefinitions() []map[string]any {
	return []map[string]any{
		{
			"name":        "cloudslash_graph_summary",
			"description": "Summarize the local CloudSlash infrastructure graph: total nodes, edges, providers, monthly spend, waste findings, recoverable savings, and active CEL policies.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			"name":        "cloudslash_findings",
			"description": "Return top waste and policy findings from the local CloudSlash snapshot, sorted by descending monthly cost.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"provider": map[string]any{"type": "string", "description": "Filter by provider (e.g. aws, gcp, github, saas)"},
					"min_cost": map[string]any{"type": "number", "description": "Minimum monthly USD cost"},
					"limit":    map[string]any{"type": "integer", "description": "Maximum findings to return (default 25, max 100)"},
				},
			},
		},
		{
			"name":        "cloudslash_query_resources",
			"description": "Search and filter infrastructure resources in the local CloudSlash graph by provider, region, text query, waste flag, or minimum monthly cost.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"provider":   map[string]any{"type": "string", "description": "Filter by provider (e.g. aws, gcp, github, k8s)"},
					"region":     map[string]any{"type": "string", "description": "Filter by region/scope (e.g. us-east-1)"},
					"query":      map[string]any{"type": "string", "description": "Substring match against CRN, name, or waste reason"},
					"waste_only": map[string]any{"type": "boolean", "description": "Only return resources flagged as waste or policy violations"},
					"min_cost":   map[string]any{"type": "number", "description": "Minimum monthly USD cost"},
					"limit":      map[string]any{"type": "integer", "description": "Maximum rows to return (default 25, max 100)"},
				},
			},
		},
		{
			"name":        "cloudslash_blast_radius",
			"description": "Inspect a specific resource CRN's properties, direct inbound/outbound graph edges, and full transitive BFS blast radius before making any change.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"crn"},
				"properties": map[string]any{
					"crn": map[string]any{"type": "string", "description": "Canonical CloudSlash Resource Name (crn:devi:...)"},
				},
			},
		},
		{
			"name":        "cloudslash_evaluate_cel",
			"description": "Compile and evaluate any Common Expression Language (CEL) policy expression live against the local infrastructure graph using cel-go.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"expression"},
				"properties": map[string]any{
					"expression": map[string]any{"type": "string", "description": "CEL boolean expression (vars: id, kind, provider, region, cost, is_waste, tags, traits, props, node)"},
					"limit":      map[string]any{"type": "integer", "description": "Maximum sample matching CRNs to return (default 15, max 100)"},
				},
			},
		},
		{
			"name":        "cloudslash_compile_plan",
			"description": "Compile a deterministic, read-only Safe Autonomous Unwind (S.A.U.) remediation plan JSON from the current graph. Never executes mutations; optionally saves a plan file for human 'cs remediate --dry-run' review.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"save": map[string]any{"type": "boolean", "description": "If true, save the plan JSON into ~/.cloudslash/plans/ for human review"},
				},
			},
		},
		{
			"name":        "cloudslash_list_plugins",
			"description": "List locally installed CloudSlash plugins (with active/inactive status) and active CEL policy files.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		},
	}
}

func (s *mcpServer) callTool(ctx context.Context, name string, args map[string]any) (any, error) {
	if args == nil {
		args = map[string]any{}
	}
	switch name {
	case "cloudslash_graph_summary":
		return s.toolGraphSummary(ctx)
	case "cloudslash_findings":
		return s.toolFindings(ctx, args)
	case "cloudslash_query_resources":
		return s.toolQueryResources(ctx, args)
	case "cloudslash_blast_radius":
		return s.toolBlastRadius(ctx, args)
	case "cloudslash_evaluate_cel":
		return s.toolEvaluateCEL(ctx, args)
	case "cloudslash_compile_plan":
		return s.toolCompilePlan(ctx, args)
	case "cloudslash_list_plugins":
		return s.toolListPlugins()
	default:
		return nil, fmt.Errorf("unknown tool %q", name)
	}
}

func (s *mcpServer) toolGraphSummary(ctx context.Context) (any, error) {
	g, meta, err := s.loadGraph(ctx)
	if err != nil {
		return nil, err
	}
	providers := map[string]int{}
	services := map[string]int{}
	var nodeCount, edgeCount, wasteCount, secFindingCount, blockedCount int
	var totalSpend, recoverable float64

	g.Mu.RLock()
	for n := range g.GetNodes() {
		nodeCount++
		totalSpend += n.Cost
		ec := policy.EvalContextFromNode(n)
		prov := ec.Provider
		if prov == "" {
			prov = "unknown"
		}
		providers[prov]++
		if svc := n.CRN.Service; svc != "" {
			services[svc]++
		}
		if n.IsWaste && !n.Ignored {
			wasteCount++
			recoverable += n.Cost
		}
		if sf, _ := n.Properties["security_finding"].(bool); sf && !n.Ignored {
			secFindingCount++
		}
		if b, _ := n.Properties["policy_blocked"].(bool); b {
			blockedCount++
		} else if dc, _ := n.Properties["data_classification"].(string); dc == "PII" {
			blockedCount++
		}
		edgeCount += len(g.GetEdges(n.GraphID))
	}
	g.Mu.RUnlock()

	sources, rules, _ := policy.LoadActivePolicies(config.RulesFile)
	savedAt := ""
	if meta != nil && !meta.SavedAt.IsZero() {
		savedAt = meta.SavedAt.UTC().Format(time.RFC3339)
	}
	return map[string]any{
		"mode":                    "local_snapshot",
		"snapshot_saved_at":       savedAt,
		"node_count":              nodeCount,
		"edge_count":              edgeCount,
		"providers":               providers,
		"services":                services,
		"monthly_spend_usd":       totalSpend,
		"waste_count":             wasteCount,
		"security_finding_count":  secFindingCount,
		"policy_blocked_count":    blockedCount,
		"recoverable_monthly_usd": recoverable,
		"recoverable_annual_usd":  recoverable * 12,
		"active_policy_files":     len(sources),
		"active_policy_rules":     len(rules),
	}, nil
}

func (s *mcpServer) toolFindings(ctx context.Context, args map[string]any) (any, error) {
	qArgs := map[string]any{
		"provider":   stringArg(args, "provider"),
		"min_cost":   floatArg(args, "min_cost"),
		"limit":      intArg(args, "limit", 25),
		"waste_only": true,
	}
	res, err := s.toolQueryResources(ctx, qArgs)
	if err != nil {
		return nil, err
	}
	m, _ := res.(map[string]any)
	return map[string]any{
		"read_only":      true,
		"total_findings": m["total_matched"],
		"returned":       m["returned"],
		"findings":       m["resources"],
	}, nil
}

func (s *mcpServer) toolQueryResources(ctx context.Context, args map[string]any) (any, error) {
	g, _, err := s.loadGraph(ctx)
	if err != nil {
		return nil, err
	}
	provFilter := strings.ToLower(stringArg(args, "provider"))
	regFilter := strings.ToLower(stringArg(args, "region"))
	query := strings.ToLower(stringArg(args, "query"))
	wasteOnly := boolArg(args, "waste_only")
	minCost := floatArg(args, "min_cost")
	limit := intArg(args, "limit", 25)
	if limit < 1 {
		limit = 25
	}
	if limit > 100 {
		limit = 100
	}

	type row struct {
		CRN             string            `json:"crn"`
		Provider        string            `json:"provider"`
		Region          string            `json:"region"`
		Kind            string            `json:"kind"`
		MonthlyCost     float64           `json:"monthly_cost_usd"`
		IsWaste         bool              `json:"is_waste"`
		SecurityFinding bool              `json:"security_finding,omitempty"`
		RiskScore       int               `json:"risk_score,omitempty"`
		WasteReason     string            `json:"waste_reason,omitempty"`
		SuggestedAction string            `json:"suggested_action,omitempty"`
		Traits          []string          `json:"traits,omitempty"`
		Tags            map[string]string `json:"tags,omitempty"`
		OutboundEdges   int               `json:"outbound_edges"`
		InboundEdges    int               `json:"inbound_edges"`
	}

	var matched []row
	g.Mu.RLock()
	for n := range g.GetNodes() {
		ec := policy.EvalContextFromNode(n)
		if provFilter != "" && ec.Provider != provFilter {
			continue
		}
		if regFilter != "" && ec.Region != regFilter {
			continue
		}
		if wasteOnly && (!n.IsWaste || n.Ignored) {
			continue
		}
		if n.Cost < minCost {
			continue
		}
		if query != "" {
			nameVal, _ := n.Properties["name"].(string)
			hay := strings.ToLower(ec.ID + " " + nameVal + " " + n.WasteReason + " " + ec.Kind)
			if !strings.Contains(hay, query) {
				continue
			}
		}
		secFlag, _ := n.Properties["security_finding"].(bool)
		suggested, _ := n.Properties["suggested_action"].(string)
		matched = append(matched, row{
			CRN:             ec.ID,
			Provider:        ec.Provider,
			Region:          ec.Region,
			Kind:            ec.Kind,
			MonthlyCost:     n.Cost,
			IsWaste:         n.IsWaste,
			SecurityFinding: secFlag,
			RiskScore:       n.RiskScore,
			WasteReason:     n.WasteReason,
			SuggestedAction: suggested,
			Traits:          n.Traits,
			Tags:            ec.Tags,
			OutboundEdges:   len(g.GetEdges(n.GraphID)),
			InboundEdges:    len(g.GetReverseEdges(n.GraphID)),
		})
	}
	g.Mu.RUnlock()

	sort.Slice(matched, func(i, j int) bool {
		if matched[i].MonthlyCost != matched[j].MonthlyCost {
			return matched[i].MonthlyCost > matched[j].MonthlyCost
		}
		return matched[i].CRN < matched[j].CRN
	})

	totalMatched := len(matched)
	if len(matched) > limit {
		matched = matched[:limit]
	}
	return map[string]any{
		"total_matched": totalMatched,
		"returned":      len(matched),
		"resources":     matched,
	}, nil
}

func (s *mcpServer) toolBlastRadius(ctx context.Context, args map[string]any) (any, error) {
	targetCRN := strings.TrimSpace(stringArg(args, "crn"))
	if targetCRN == "" {
		return nil, fmt.Errorf("missing required parameter 'crn'")
	}
	g, _, err := s.loadGraph(ctx)
	if err != nil {
		return nil, err
	}

	var target *graph.Node
	if parsed, pErr := crn.Parse(targetCRN); pErr == nil {
		target = g.GetNode(parsed)
	}
	g.Mu.RLock()
	defer g.Mu.RUnlock()

	if target == nil {
		for n := range g.GetNodes() {
			if n.IDStr() == targetCRN {
				target = n
				break
			}
		}
	}
	if target == nil {
		return nil, fmt.Errorf("resource %q not found in local graph", targetCRN)
	}

	type edgeInfo struct {
		CRN      string `json:"crn"`
		Relation string `json:"relation"`
	}
	var outbound, inbound []edgeInfo
	for _, e := range g.GetEdges(target.GraphID) {
		if dst := g.GetNodeByID(e.TargetID); dst != nil {
			outbound = append(outbound, edgeInfo{CRN: dst.IDStr(), Relation: string(e.Type)})
		}
	}
	for _, e := range g.GetReverseEdges(target.GraphID) {
		if src := g.GetNodeByID(e.SourceID); src != nil {
			inbound = append(inbound, edgeInfo{CRN: src.IDStr(), Relation: string(e.Type)})
		}
	}

	// Transitive reverse BFS to compute full blast radius of dependents.
	visited := map[int64]bool{target.GraphID: true}
	queue := []int64{target.GraphID}
	var transitiveDependents []string
	for len(queue) > 0 && len(transitiveDependents) < 100 {
		cur := queue[0]
		queue = queue[1:]
		for _, e := range g.GetReverseEdges(cur) {
			if visited[e.SourceID] {
				continue
			}
			visited[e.SourceID] = true
			if src := g.GetNodeByID(e.SourceID); src != nil {
				transitiveDependents = append(transitiveDependents, src.IDStr())
				queue = append(queue, e.SourceID)
			}
		}
	}

	ec := policy.EvalContextFromNode(target)
	safeToMutate := len(transitiveDependents) == 0
	if b, _ := target.Properties["policy_blocked"].(bool); b {
		safeToMutate = false
	}
	if dc, _ := target.Properties["data_classification"].(string); dc == "PII" {
		safeToMutate = false
	}

	return map[string]any{
		"crn":                   ec.ID,
		"provider":              ec.Provider,
		"region":                ec.Region,
		"kind":                  ec.Kind,
		"monthly_cost_usd":      target.Cost,
		"is_waste":              target.IsWaste,
		"waste_reason":          target.WasteReason,
		"risk_score":            target.RiskScore,
		"safe_to_mutate":        safeToMutate,
		"direct_inbound_count":  len(inbound),
		"direct_outbound_count": len(outbound),
		"blast_radius_count":    len(transitiveDependents),
		"direct_inbound":        inbound,
		"direct_outbound":       outbound,
		"transitive_dependents": transitiveDependents,
		"properties":            target.Properties,
	}, nil
}

func (s *mcpServer) toolEvaluateCEL(ctx context.Context, args map[string]any) (any, error) {
	expr := strings.TrimSpace(stringArg(args, "expression"))
	if expr == "" {
		return nil, fmt.Errorf("missing required parameter 'expression'")
	}
	limit := intArg(args, "limit", 15)
	if limit < 1 {
		limit = 15
	}
	if limit > 100 {
		limit = 100
	}

	eng, err := policy.NewCELEngine()
	if err != nil {
		return nil, err
	}
	if err := eng.Compile([]policy.DynamicRule{{ID: "ad-hoc", Expression: expr, Action: "warn"}}); err != nil {
		return nil, fmt.Errorf("CEL compile error: %w", err)
	}

	g, _, err := s.loadGraph(ctx)
	if err != nil {
		return nil, err
	}

	var matched []string
	var totalNodes int
	var matchedSpend float64

	g.Mu.RLock()
	for n := range g.GetNodes() {
		totalNodes++
		ec := policy.EvalContextFromNode(n)
		res, evalErr := eng.Evaluate(ctx, ec)
		if evalErr == nil && len(res) > 0 {
			matched = append(matched, ec.ID)
			matchedSpend += n.Cost
		}
	}
	g.Mu.RUnlock()

	sort.Strings(matched)
	sample := matched
	if len(sample) > limit {
		sample = sample[:limit]
	}

	return map[string]any{
		"expression":          expr,
		"evaluated_nodes":     totalNodes,
		"matched_count":       len(matched),
		"matched_monthly_usd": matchedSpend,
		"sample_crns":         sample,
	}, nil
}

func (s *mcpServer) toolCompilePlan(ctx context.Context, args map[string]any) (any, error) {
	g, _, err := s.loadGraph(ctx)
	if err != nil {
		return nil, err
	}
	plan := remediation.BuildPlan(g, "mcp-agent")
	var savings float64
	for _, a := range plan.Actions {
		savings += a.EstCostSavingsUSD
	}

	savedPath := ""
	if boolArg(args, "save") {
		plansDir := filepath.Join(s.cacheDir, "plans")
		if mkErr := os.MkdirAll(plansDir, 0o755); mkErr == nil {
			outPath := filepath.Join(plansDir, fmt.Sprintf("mcp-plan-%s.json", time.Now().UTC().Format("20060102-150405")))
			if raw, mErr := json.MarshalIndent(plan, "", "  "); mErr == nil {
				if wErr := os.WriteFile(outPath, raw, 0o600); wErr == nil {
					savedPath = outPath
				}
			}
		}
	}

	actions := plan.Actions
	truncated := false
	if len(actions) > 50 {
		actions = actions[:50]
		truncated = true
	}

	nextCmd := "cs plan --file plan.json && cs remediate --file plan.json --dry-run"
	if savedPath != "" {
		nextCmd = fmt.Sprintf("cs remediate --file %s --dry-run", savedPath)
	}

	return map[string]any{
		"read_only":             true,
		"plan_id":               plan.PlanID,
		"action_count":          len(plan.Actions),
		"truncated":             truncated,
		"estimated_monthly_usd": savings,
		"saved_file":            savedPath,
		"human_review_command":  nextCmd,
		"actions":               actions,
	}, nil
}

func (s *mcpServer) toolListPlugins() (any, error) {
	plugins := ops.ListPlugins()
	sources, rules, _ := policy.LoadActivePolicies(config.RulesFile)
	var policyFiles []map[string]any
	for _, src := range sources {
		policyFiles = append(policyFiles, map[string]any{
			"path":       src.Path,
			"rule_count": len(src.Rules),
		})
	}
	return map[string]any{
		"installed_plugins":   plugins,
		"active_policy_files": policyFiles,
		"active_policy_rules": len(rules),
	}, nil
}

func stringArg(m map[string]any, k string) string {
	v, _ := m[k].(string)
	return v
}

func boolArg(m map[string]any, k string) bool {
	v, _ := m[k].(bool)
	return v
}

func floatArg(m map[string]any, k string) float64 {
	switch v := m[k].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	default:
		return 0
	}
}

func intArg(m map[string]any, k string, def int) int {
	switch v := m[k].(type) {
	case float64:
		return int(v)
	case int:
		return v
	default:
		return def
	}
}
