// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/auth"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/remediation"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/audit"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/capsule"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/DrSkyle/cloudslash/v2/pkg/ops"
	"github.com/DrSkyle/cloudslash/v2/pkg/registry"
	"github.com/DrSkyle/cloudslash/v2/pkg/tui/theme"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// ── Mode constants ────────────────────────────────────────────────────────────

const (
	ModeOverview  = 1
	ModeResources = 2
	ModeWaste     = 3
	ModeCarbon    = 4
	ModeTopology  = 5
	ModeLedger    = 6
	ModePlugins   = 7

	// Backward compatibility aliases
	ModeDetail     = 2
	ModeMultiCloud = 5
	Modesau        = 6
	ModeConfig     = 7

	statusTTL = 4 * time.Second
)

// ── Horizon Apple Pro Design System Tokens ─────────────────────────────────

var (
	cWhite      = ColorTextPrimary
	cGray       = ColorTextCaption
	cSlate      = ColorTextSecondary
	cForestSage = ColorSage
	cWarmOchre  = ColorOchre
	cTerracotta = ColorTerracotta

	sViolet  = lipgloss.NewStyle().Foreground(ColorViolet)
	sEmerald = lipgloss.NewStyle().Foreground(ColorSage)
	sRose    = lipgloss.NewStyle().Foreground(ColorTerracotta).Bold(true)
	sAmber   = lipgloss.NewStyle().Foreground(ColorOchre)
	sCyan    = lipgloss.NewStyle().Foreground(ColorSlateBlue)
	sOrange  = lipgloss.NewStyle().Foreground(ColorOchre)
	sGray    = lipgloss.NewStyle().Foreground(ColorTextCaption)
	sBold    = lipgloss.NewStyle().Bold(true)
	sDim     = lipgloss.NewStyle().Foreground(ColorTextCaption)
)

// ── BubbleTea message types ───────────────────────────────────────────────────

// ScanFunc executes a local or demo scan in the background and returns the graph.
type ScanFunc func(ctx context.Context, demo bool) (*graph.Graph, error)

type scanCompletedMsg struct {
	graph *graph.Graph
	demo  bool
	err   error
}

type auditLoadedMsg struct {
	entries []sauItem
}

type capsulesLoadedMsg struct {
	capsules []capsule.Capsule
}

type revertProcessMsg struct {
	scope  string
	dryRun bool
	err    error
}

type pluginsLoadedMsg struct {
	rows []PluginRow
}

func isNoPluginsErr(errStr string) bool {
	return strings.Contains(strings.ToLower(errStr), "no provider plugins")
}

type statusClearMsg struct {
	seq int
}

type horizonStatusMsg struct {
	loggedIn bool
	email    string
	orgID    string
}

type horizonSyncMsg struct {
	result *ops.SyncResult
	err    error
}

type horizonPlansMsg struct {
	result *ops.ListHorizonPlansResult
	err    error
}

type configLoadedMsg struct{ m map[string]interface{} }
type nodesLoadedMsg struct{ nodes []map[string]interface{} }
type planLoadedMsg struct {
	plan *remediation.Plan
	hcl  string
	err  error
}
type detailLoadedMsg struct {
	resourceID string
	content    string
	actions    []Action
	err        error
}
type actionProcessMsg struct {
	dryRun bool
	err    error
}

type actionDraftMsg struct {
	path string
	err  error
}

type pluginActionMsg struct {
	action   string // "install" | "update" | "uninstall" | "outdated"
	text     string
	err      error
	outdated []ops.OutdatedItem // set for "outdated"
}

type registryCatalogMsg struct {
	plugins []registry.CatalogPlugin
	err     error
}

// ── Domain types ──────────────────────────────────────────────────────────────

// NodeRow is one line in the node stream (Mode 1 + 2).
type NodeRow struct {
	ID      string
	Name    string
	Prov    string
	Service string // e.g. "ec2", "s3", "compute"
	Region  string
	Rtype   string
	Cost    float64
	Verdict string // BLOCK DELETE RISK ANCHOR FLAG --
	Engine  string // which engine flagged this node: s.a.u., graph, oracle, dinic, tetris
	Props   map[string]interface{}
}

// TreeNode represents a node in the provider-grouped tree view.
type TreeNode struct {
	ID       string
	Label    string
	Children []*TreeNode
	Expanded bool
	Resource *NodeRow // nil for group nodes (Provider/Service)
	Level    int      // 0=Provider, 1=Service, 2=Resource
}

func (n *NodeRow) verdictStr() string {
	switch n.Verdict {
	case "BLOCK":
		return StyleBadgeBlock.Render("BLOCK")
	case "DELETE":
		return StyleBadgeWaste.Render("DELETE")
	case "RISK":
		return StyleBadgeRisk.Render("RISK")
	case "ANCHOR":
		return StyleBadgeAnchor.Render("ANCHOR")
	case "FLAG":
		return StyleBadgeWaste.Render("WASTE")
	default:
		return StyleBadgeOptimal.Render("OPTIMAL")
	}
}

func (n *NodeRow) shortID() string {
	id := n.ID
	// Strip the scheme prefix for cleaner display.
	if strings.HasPrefix(id, "crn:devi:") {
		id = "crn:" + strings.TrimPrefix(id, "crn:devi:")
	}
	if len(id) > 28 {
		return id[:26] + "..."
	}
	return id
}

func classifyNode(m map[string]interface{}) (verdict, engine string) {
	if blocked, _ := m["policy_blocked"].(bool); blocked {
		return "BLOCK", "Policy"
	}
	if pv, _ := m["policy_verdict"].(string); strings.EqualFold(pv, "BLOCK") {
		return "BLOCK", "Policy"
	}
	dc, _ := m["data_classification"].(string)
	errRate := toFloat(m["api_error_rate"])
	sizeGB := toFloat(m["size_gb"])
	isWaste, _ := m["is_waste"].(bool)
	hasFinding, _ := m["has_finding"].(bool)
	secFinding, _ := m["security_finding"].(bool)
	riskScore := toFloat(m["risk_score"])
	suggestedAct := strings.ToLower(strings.TrimSpace(fmt.Sprint(m["suggested_action"])))
	if suggestedAct == "<nil>" {
		suggestedAct = ""
	}
	lc, _ := m["lifecycle"].(string)
	switch {
	case dc == "PII":
		return "BLOCK", "S.A.U."
	case secFinding && !isWaste && riskScore >= 85:
		return "BLOCK", "Security"
	case secFinding && !isWaste:
		return "RISK", "Security"
	case isWaste && (suggestedAct == "delete" || suggestedAct == "terminate"):
		if hasFinding {
			return "DELETE", "Plugin"
		}
		return "DELETE", "Graph"
	case isWaste && (suggestedAct == "shrink" || suggestedAct == "rightsize"):
		if hasFinding {
			return "RISK", "Plugin"
		}
		return "RISK", "Graph"
	case errRate > 0.1 || lc == "spot":
		return "RISK", "Oracle"
	case sizeGB > 100000:
		return "ANCHOR", "Dinic"
	case m["policy_verdict"] == "FLAG":
		return "FLAG", "Policy"
	case isWaste:
		if hasFinding {
			return "FLAG", "Plugin"
		}
		return "FLAG", "Graph"
	default:
		return "--", "Graph"
	}
}

func toFloat(v interface{}) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	default:
		return 0
	}
}

func truncStr(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if n <= 3 {
		if len(s) > n {
			return s[:n]
		}
		return s
	}
	if len(s) <= n {
		return s
	}
	return s[:n-3] + "..."
}

// isWasteStatus returns "Waste" if the node is waste, "Compliance" otherwise
func isWasteStatus(node *NodeRow) string {
	if node == nil {
		return "Unknown"
	}
	// Check the properties for is_waste flag
	props, ok := node.Props["is_waste"].(bool)
	if ok && props {
		return "Waste"
	}
	// Check data_classification for compliance status
	if dc, ok := node.Props["data_classification"].(string); ok {
		if dc == "PII" {
			return "PII" // Compliance violation
		}
	}
	return "Compliance"
}

// exportCSV writes the visible nodes to a CSV file
func (d *Dashboard) exportCSV() error {
	if len(d.visibleNodes) == 0 {
		return fmt.Errorf("no resources to export")
	}

	// Generate default filename with timestamp
	timestamp := time.Now().Format("20060102-150405")
	defaultFilename := fmt.Sprintf("cloudslash-export-%s.csv", timestamp)
	defaultPath := filepath.Join(os.Getenv("HOME"), defaultFilename)

	// Write the artifact to the path reported to the user. CSV is intentionally
	// not streamed into the TUI viewport, where it would overwrite the dashboard.
	file, err := os.Create(defaultPath)
	if err != nil {
		return fmt.Errorf("create export file: %w", err)
	}
	defer file.Close()
	w := csv.NewWriter(file)
	defer w.Flush()

	// Write header
	if err := w.Write([]string{"ID", "Name", "Type", "Provider", "Region", "Cost", "Waste Status", "Verdict"}); err != nil {
		return fmt.Errorf("failed to write header: %w", err)
	}

	// Write rows
	for _, node := range d.visibleNodes {
		if node.Resource != nil {
			row := []string{
				strings.TrimSpace(node.Resource.ID),
				strings.TrimSpace(node.Resource.Name),
				strings.TrimSpace(node.Resource.Rtype),
				strings.TrimSpace(node.Resource.Prov),
				strings.TrimSpace(node.Resource.Region),
				strconv.FormatFloat(node.Resource.Cost, 'f', -1, 64),
				strings.TrimSpace(isWasteStatus(node.Resource)),
				strings.TrimSpace(node.Resource.Verdict),
			}
			if err := w.Write(row); err != nil {
				return fmt.Errorf("failed to write row for %s: %w", node.Resource.ID, err)
			}
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return fmt.Errorf("write export file: %w", err)
	}

	// Show success message with the path
	d.statusMsg = fmt.Sprintf("Exported %d resources to: %s", len(d.visibleNodes), defaultPath)

	return nil
}

// ConnRow is one cross-cloud CIDR/VPC or graph-edge link (Mode 5).
type ConnRow struct {
	CIDR   string
	Provs  string
	Count  int
	CostMo float64
	Status string // COMPLIANT | PII VIOLATION | CROSS-ZONE
	Kind   string // "cidr" | "edge"
}

// EdgeSummary is a lightweight projection of a graph.Edge for inspection.
type EdgeSummary struct {
	SourceID     string
	TargetID     string
	Relationship string
}

// sauItem is one event in the s.a.u audit feed.
type sauItem struct {
	TS     string
	Action string
	Node   string
	Rule   string
}

// ── Dashboard — root BubbleTea model ─────────────────────────────────────────

type Dashboard struct {
	w, h int

	// navigation
	mode           int    // 1-7
	cursor         int    // list cursor within current mode
	subView        string // "" | connDetail | egress | history | revert | chooseAction | confirmAction | actionReview
	inspectorFocus bool   // true when Tab focuses the right-hand inspector in ModeResources

	// Modal sheets (floating overlays)
	helpOpen      bool
	supportOpen   bool
	paletteOpen   bool
	paletteQuery  string
	paletteCursor int
	aiOpen        bool

	// Async scan & demo mode state
	graph    *graph.Graph
	edges    []EdgeSummary
	scanFn   ScanFunc
	scanning bool
	scanErr  string
	demoMode bool
	spinner  spinner.Model

	// Mode 1 + 2 — live node stream
	display  []NodeRow // all ingested nodes (immediate, no drip lag)
	buf      []NodeRow // retained for backward test compatibility
	selected *NodeRow  // node selected by cursor

	// Tree view state (Mode 1 & 2)
	treeRoot     *TreeNode       // hierarchical tree: Provider → Service → Resource
	visibleNodes []*TreeNode     // flattened visible nodes for rendering (virtual scroll)
	treeCursor   int             // cursor position in visibleNodes
	scrollOffset int             // virtual scroll offset
	searchQuery  string          // client-side search filter
	treeState    map[string]bool // map of expanded node IDs (preserved across refresh)

	// aggregate engine stats
	totalSpend  float64 // total monthly spend across all resources
	savings     float64 // addressable monthly waste cost
	blocks      int
	total       int
	egress      float64
	costDiffStr string // Formatted cost diff string

	// Mode 5 — cross-cloud connections
	conns   []ConnRow
	selConn int

	// Mode 6 — plans, Horizon SaaS handoffs & s.a.u enforcement ledger
	localPlan          *remediation.Plan
	planCursor         int
	sauLog             []sauItem
	blocked            []NodeRow
	quarantine         []NodeRow
	enforce            bool
	horizonLoggedIn    bool
	horizonEmail       string
	horizonSyncing     bool
	horizonLastSnap    string
	horizonPlans       []ops.HorizonPlanSummary
	horizonPlansLoaded bool
	horizonPlanErr     string
	horizonCursor      int
	horizonFocus       bool

	// Active config values
	cfgVals map[string]string
	clouds  []string

	// Search/filter for resources
	searchInput  textinput.Model
	searchActive bool

	// Sort state for sorted view
	SortMode  string // "cost", "name", "type"
	SortOrder bool   // true = ascending, false = descending

	// misc
	plan      string
	statusMsg string
	statusSeq int

	// Plugin detail rendering
	paneRouter          *PaneRouter // Registry of detail renderers
	detailLoading       bool        // Loading state for async detail render
	detailContent       string      // Rendered plugin content
	pendingAction       *Action
	actionDraftPath     string
	actionDraftError    string
	actionProcessResult string
	actionDraftBusy     bool
	detailActions       []Action // Available actions for selected resource
	detailError         string   // Error message if render failed
	detailScroll        int

	// Mode 7 — Plugins (installed plugin management)
	pluginRows             []PluginRow // populated on mode entry
	pluginCursor           int
	pluginLoaded           bool
	pluginInstallInput     textinput.Model // ref input for [i]nstall
	pluginInstallActive    bool
	pluginConfirmUninstall bool
	pluginBusy             bool               // an async plugin op is running
	pluginOutdated         []ops.OutdatedItem // populated by [o]utdated
	pluginLogsOpen         bool
	pluginSection          int // 0=[A] Installed | 1=[B] Live Registry
	registryPlugins        []registry.CatalogPlugin
	registryLoaded         bool
	registryErr            string
	registryCursor         int

	// Charm v2 Theme, Chrome, Overlays & Mode Cockpit state
	theme             theme.Theme
	isDark            bool
	noColor           bool
	asciiMode         bool
	unseenTabs        map[int]bool
	wasteGroupMode    int    // 0=Flat, 1=Provider, 2=Action
	wasteActionFilter string // "" | DELETE | SHRINK | RECLAIM | BLOCK
	ledgerSection     int // 0=[A] Local Staged | 1=[B] Horizon Handoffs | 2=[C] Audit Ledger | 3=[D] Rollback Capsules
	sauCapsules       []capsule.Capsule
	capsuleCursor     int
	sauConfirmInput   textinput.Model
	egressCalcOpen    bool
	egressSrcInput    textinput.Model
	egressDstInput    textinput.Model
	egressGBInput     textinput.Model
	egressFocusField  int
}

// ── Constructor ───────────────────────────────────────────────────────────────

func NewDashboard() *Dashboard {
	searchIn := textinput.New()
	searchIn.Placeholder = "Filter resources..."
	searchIn.Prompt = sCyan.Render("/ ")

	pluginInstall := textinput.New()
	pluginInstall.Placeholder = "github:owner/repo  ·  name@^2"
	pluginInstall.Prompt = sAmber.Render("ref > ")

	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = StyleSage

	sauConfirm := textinput.New()
	sauConfirm.Placeholder = "yes"
	sauConfirm.Prompt = "> "

	eSrc := textinput.New()
	eSrc.Placeholder = "us-east-1"
	eDst := textinput.New()
	eDst.Placeholder = "eu-west-1"
	eGB := textinput.New()
	eGB.Placeholder = "1000"

	return &Dashboard{
		mode:               ModeOverview,
		spinner:            sp,
		searchInput:        searchIn,
		pluginInstallInput: pluginInstall,
		sauConfirmInput:    sauConfirm,
		egressSrcInput:     eSrc,
		egressDstInput:     eDst,
		egressGBInput:      eGB,
		clouds:             []string{},
		cfgVals:            map[string]string{},
		treeCursor:         0,
		scrollOffset:       0,
		treeState:          make(map[string]bool),
		unseenTabs:         make(map[int]bool),
		isDark:             true,
		theme:              theme.New(true, false, false),
		paneRouter:         NewPaneRouter(),
		SortMode:           "cost", // default sort by cost descending
		SortOrder:          false,
	}
}

// SetASCII enables the --ascii 1-cell glyph fallback set.
func (d *Dashboard) SetASCII(ascii bool) {
	d.asciiMode = ascii
	d.theme = theme.New(d.isDark, d.noColor, d.asciiMode)
}

// NewDashboardFromGraph builds an in-process Dashboard seeded from an already
// scanned graph. It has no daemon or socket dependency: nodes and edges are
// converted from the core graph into normalized rows and local plans.
func NewDashboardFromGraph(g *graph.Graph) *Dashboard {
	d := NewDashboard()
	d.loadGraph(g)
	return d
}

// NewDashboardWithScanner creates a Dashboard that immediately opens the TUI
// with a spinner while scanFn runs asynchronously in the background.
func NewDashboardWithScanner(demo bool, scanFn ScanFunc) *Dashboard {
	d := NewDashboard()
	d.demoMode = demo
	d.scanFn = scanFn
	if scanFn != nil {
		d.scanning = true
	}
	return d
}

// loadGraph ingests a graph's nodes, edges, and derived local remediation plan.
func (d *Dashboard) loadGraph(g *graph.Graph) {
	d.graph = g
	d.edges = nil
	d.localPlan = nil
	d.plan = ""

	if g == nil {
		d.parseNodes(nil)
		return
	}

	var nodes []map[string]interface{}
	var edges []EdgeSummary
	g.Mu.RLock()
	for n := range g.GetNodes() {
		if n == nil {
			continue
		}
		nodes = append(nodes, nodeToMap(n))
		for _, e := range g.GetEdges(n.GraphID) {
			target := g.GetNodeByID(e.TargetID)
			if target == nil {
				continue
			}
			edges = append(edges, EdgeSummary{
				SourceID:     n.IDStr(),
				TargetID:     target.IDStr(),
				Relationship: string(e.Type),
			})
		}
	}
	g.Mu.RUnlock()

	sort.Slice(edges, func(i, j int) bool {
		if edges[i].SourceID != edges[j].SourceID {
			return edges[i].SourceID < edges[j].SourceID
		}
		if edges[i].TargetID != edges[j].TargetID {
			return edges[i].TargetID < edges[j].TargetID
		}
		return edges[i].Relationship < edges[j].Relationship
	})
	d.edges = edges
	d.parseNodes(nodes)

	// Derive a real local remediation plan from the in-process graph.
	plan := remediation.BuildPlan(g, "local-tui")
	if plan != nil && len(plan.Actions) > 0 {
		d.localPlan = plan
		if raw, err := json.MarshalIndent(plan, "", "  "); err == nil {
			d.plan = string(raw)
		}
	}
}

// SetMode switches the active dashboard viewpoint mode (1..7).
func (d *Dashboard) SetMode(m int) {
	d.mode = m
	d.subView = ""
}

// setStatus sets a transient status message and returns a command to clear it after statusTTL.
func (d *Dashboard) setStatus(text string) tea.Cmd {
	d.statusSeq++
	seq := d.statusSeq
	d.statusMsg = text
	return tea.Tick(statusTTL, func(time.Time) tea.Msg {
		return statusClearMsg{seq: seq}
	})
}

// nodeToMap converts a core graph node into the normalized row shape consumed
// by parseNodes/classifyNode. Provider-specific attributes remain in Properties
// (merged under generic keys) so classification stays provider-agnostic.
func nodeToMap(n *graph.Node) map[string]interface{} {
	cost := n.Cost
	if cost == 0 {
		if c, ok := n.Properties["cost"]; ok {
			cost = toFloat(c)
		}
	}
	isWaste := n.IsWaste
	if !isWaste {
		if w, ok := n.Properties["is_waste"].(bool); ok {
			isWaste = w
		}
	}
	name := n.CRN.ID
	if n.CRN.String() != "" {
		name = n.CRN.String()
	}
	if nName, ok := n.Properties["name"].(string); ok && nName != "" {
		name = nName
	}
	prov := n.CRN.Provider
	if p, ok := n.Properties["provider"].(string); ok && p != "" {
		prov = p
	}

	m := map[string]interface{}{
		"id":            n.IDStr(),
		"name":          name,
		"provider_type": prov,
		"region":        n.CRN.Region,
		"service":       n.CRN.Service,
		"resource_type": n.CRN.Service + "/" + n.CRN.Type,
		"cost":          cost,
		"is_waste":      isWaste,
		"risk_score":    n.RiskScore,
	}
	if len(n.Traits) > 0 {
		m["traits"] = strings.Join(n.Traits, ", ")
	}
	if n.WasteReason != "" {
		m["waste_reason"] = n.WasteReason
		m["reason"] = n.WasteReason
	}
	for k, v := range n.Properties {
		if _, exists := m[k]; !exists {
			m[k] = v
		}
	}
	if _, ok := m["reason"]; !ok {
		if r, ok := n.Properties["Reason"].(string); ok && r != "" {
			m["reason"] = r
		} else if r, ok := n.Properties["policy_message"].(string); ok && r != "" {
			m["reason"] = r
		}
	}
	return m
}

// ── Init ──────────────────────────────────────────────────────────────────────

func (d Dashboard) Init() tea.Cmd {
	cmds := []tea.Cmd{tea.RequestBackgroundColor, loadConfigCmd(), loadAuditCmd(), loadCapsulesCmd(), loadHorizonStatusCmd(), loadPluginsCmd()}
	if d.scanning && d.scanFn != nil {
		cmds = append(cmds, d.spinner.Tick, runScanCmd(d.scanFn, d.demoMode))
	}
	return tea.Batch(cmds...)
}

func loadPluginsCmd() tea.Cmd {
	return func() tea.Msg {
		return pluginsLoadedMsg{rows: ops.ListPlugins()}
	}
}

// ── Commands ──────────────────────────────────────────────────────────────────

func loadHorizonStatusCmd() tea.Cmd {
	return func() tea.Msg {
		tok, err := auth.LoadToken()
		if err != nil || !auth.IsLoggedIn() {
			return horizonStatusMsg{}
		}
		return horizonStatusMsg{
			loggedIn: true,
			email:    tok.Email,
			orgID:    tok.OrgID,
		}
	}
}

func syncToHorizonCmd(g *graph.Graph, demo bool) tea.Cmd {
	return func() tea.Msg {
		if demo {
			return horizonSyncMsg{err: fmt.Errorf("demo mode snapshots are local only; switch to live scan [D] to sync")}
		}
		if g != nil {
			if err := ops.SaveSnapshot(g); err != nil {
				return horizonSyncMsg{err: fmt.Errorf("save snapshot: %w", err)}
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		res, err := ops.Sync(ctx, ops.SyncInput{})
		return horizonSyncMsg{result: res, err: err}
	}
}

func loadHorizonPlansCmd() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		res, err := ops.ListHorizonPlans(ctx, "")
		return horizonPlansMsg{result: res, err: err}
	}
}

func loadRegistryCatalogCmd() tea.Cmd {
	return func() tea.Msg {
		plugins, err := registry.NewCatalogClient().Search("", "")
		return registryCatalogMsg{plugins: plugins, err: err}
	}
}

// capturingExecCmd wraps exec.Cmd for tea.Exec while mirroring stderr into an
// in-memory buffer so the TUI modal shows the real CLI error instead of bare
// "exit status 1" after returning to the alternate screen.
type capturingExecCmd struct {
	cmd       *exec.Cmd
	stderrBuf bytes.Buffer
}

func (c *capturingExecCmd) Run() error            { return c.cmd.Run() }
func (c *capturingExecCmd) SetStdin(r io.Reader)  { c.cmd.Stdin = r }
func (c *capturingExecCmd) SetStdout(w io.Writer) { c.cmd.Stdout = w }
func (c *capturingExecCmd) SetStderr(w io.Writer) {
	if w != nil {
		c.cmd.Stderr = io.MultiWriter(w, &c.stderrBuf)
	} else {
		c.cmd.Stderr = &c.stderrBuf
	}
}

func formatCapturedErr(err error, stderr string) error {
	if err == nil {
		return nil
	}
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line != "" && !strings.HasPrefix(line, "Run '") {
			if len(line) > 160 {
				line = line[:157] + "..."
			}
			return fmt.Errorf("%s", line)
		}
	}
	return err
}

func reviewHorizonPlanCmd(planID string, dryRun bool) tea.Cmd {
	executable, err := os.Executable()
	if err != nil {
		return func() tea.Msg { return actionProcessMsg{dryRun: dryRun, err: err} }
	}
	args := []string{"remediate", "--plan-id", planID}
	if dryRun {
		args = append(args, "--dry-run")
	}
	runner := &capturingExecCmd{cmd: exec.Command(executable, args...)}
	return tea.Exec(runner, func(err error) tea.Msg {
		return actionProcessMsg{dryRun: dryRun, err: formatCapturedErr(err, runner.stderrBuf.String())}
	})
}

func runScanCmd(fn ScanFunc, demo bool) tea.Cmd {
	return func() tea.Msg {
		if fn == nil {
			return scanCompletedMsg{demo: demo, err: fmt.Errorf("no scanner configured")}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		g, err := fn(ctx, demo)
		return scanCompletedMsg{graph: g, demo: demo, err: err}
	}
}

func loadCapsulesCmd() tea.Cmd {
	return func() tea.Msg {
		store, err := capsule.OpenDefault()
		if err != nil {
			return capsulesLoadedMsg{}
		}
		all, err := store.ListAll()
		if err != nil {
			return capsulesLoadedMsg{}
		}
		// Present newest first in the TUI.
		rev := make([]capsule.Capsule, len(all))
		for i := range all {
			rev[len(all)-1-i] = all[i]
		}
		return capsulesLoadedMsg{capsules: rev}
	}
}

func revertCRNCmd(crnStr string, dryRun bool) tea.Cmd {
	executable, err := os.Executable()
	if err != nil {
		return func() tea.Msg { return revertProcessMsg{scope: crnStr, dryRun: dryRun, err: err} }
	}
	args := []string{"revert", crnStr}
	if dryRun {
		args = append(args, "--dry-run")
	}
	runner := &capturingExecCmd{cmd: exec.Command(executable, args...)}
	return tea.Exec(runner, func(err error) tea.Msg {
		return revertProcessMsg{scope: crnStr, dryRun: dryRun, err: formatCapturedErr(err, runner.stderrBuf.String())}
	})
}

func revertPlanCmd(planID string, dryRun bool) tea.Cmd {
	executable, err := os.Executable()
	if err != nil {
		return func() tea.Msg { return revertProcessMsg{scope: "plan " + planID, dryRun: dryRun, err: err} }
	}
	args := []string{"revert", "--plan", planID}
	if dryRun {
		args = append(args, "--dry-run")
	}
	runner := &capturingExecCmd{cmd: exec.Command(executable, args...)}
	return tea.Exec(runner, func(err error) tea.Msg {
		return revertProcessMsg{scope: "plan " + planID, dryRun: dryRun, err: formatCapturedErr(err, runner.stderrBuf.String())}
	})
}

func revertLastCmd(dryRun bool) tea.Cmd {
	executable, err := os.Executable()
	if err != nil {
		return func() tea.Msg { return revertProcessMsg{scope: "latest intervention", dryRun: dryRun, err: err} }
	}
	args := []string{"revert", "--last"}
	if dryRun {
		args = append(args, "--dry-run")
	}
	runner := &capturingExecCmd{cmd: exec.Command(executable, args...)}
	return tea.Exec(runner, func(err error) tea.Msg {
		return revertProcessMsg{scope: "latest intervention", dryRun: dryRun, err: formatCapturedErr(err, runner.stderrBuf.String())}
	})
}

func loadAuditCmd() tea.Cmd {
	return func() tea.Msg {
		store, err := audit.OpenDefault()
		if err != nil {
			return auditLoadedMsg{}
		}
		defer store.Close()
		events, err := store.List(50)
		if err != nil || len(events) == 0 {
			return auditLoadedMsg{}
		}
		entries := make([]sauItem, 0, len(events))
		// Newest first.
		for i := len(events) - 1; i >= 0; i-- {
			e := events[i]
			rule := string(e.Outcome)
			if e.Reason != "" {
				rule = fmt.Sprintf("%s · %s", e.Outcome, e.Reason)
			}
			entries = append(entries, sauItem{
				TS:     e.Timestamp.Format("01-02 15:04"),
				Action: strings.ToUpper(string(e.Action)),
				Node:   e.CRN,
				Rule:   rule,
			})
		}
		return auditLoadedMsg{entries: entries}
	}
}

func loadConfigCmd() tea.Cmd {
	return func() tea.Msg {
		m := map[string]interface{}{}
		for k, v := range ops.ConfigAll() {
			m[k] = v
		}
		return configLoadedMsg{m: m}
	}
}

// buildLocalPlanCmd delegates plan compilation directly to Core's
// `remediation.BuildPlan` / `BuildPlanFromCandidates` so CLI, MCP, and TUI
// share one authoritative engine.
func buildLocalPlanCmd(g *graph.Graph, waste []*NodeRow) tea.Cmd {
	return func() tea.Msg {
		var plan *remediation.Plan
		if g != nil {
			plan = remediation.BuildPlan(g, "local-tui")
		} else {
			cands := make([]remediation.Candidate, 0, len(waste))
			for _, n := range waste {
				cands = append(cands, nodeRowToCandidate(n, false))
			}
			plan = remediation.BuildPlanFromCandidates(cands, "local-tui")
		}
		raw, err := json.MarshalIndent(plan, "", "  ")
		if err != nil {
			return planLoadedMsg{err: err}
		}
		return planLoadedMsg{plan: plan, hcl: string(raw)}
	}
}

func saveConfigCmd(key, val string) tea.Cmd {
	return func() tea.Msg {
		if err := ops.ConfigSet(key, val); err != nil {
			return statusMsg(fmt.Sprintf("config save failed: %v", err))
		}
		return statusMsg(fmt.Sprintf("saved %s = %s", key, val))
	}
}

// ── Plugin operations ────────────────────────────────────────────────────────

// selectedPluginName returns the plugin under the cursor, or "".
func (d *Dashboard) selectedPluginName() string {
	if d.pluginCursor < 0 || d.pluginCursor >= len(d.pluginRows) {
		return ""
	}
	return d.pluginRows[d.pluginCursor].Name
}

// pluginInstallCmd installs a plugin by npm-style ref (async).
func pluginInstallCmd(ref string) tea.Cmd {
	return func() tea.Msg {
		res, err := ops.Install(context.Background(), strings.TrimSpace(ref))
		if err != nil {
			return pluginActionMsg{action: "install", err: err}
		}
		switch {
		case res.Manifest != nil:
			note := ""
			if res.PeerToPeer {
				note = " (peer-to-peer from GitHub, not registry-verified)"
			}
			return pluginActionMsg{action: "install",
				text: fmt.Sprintf("installed %s %s (%s)%s", res.Manifest.Name, res.Manifest.Version, res.Manifest.Type, note)}
		case res.DestPath != "":
			return pluginActionMsg{action: "install", text: "installed plugin to " + res.DestPath}
		default:
			return pluginActionMsg{action: "install", text: "installed " + filepath.Base(res.InstallDir)}
		}
	}
}

// pluginUpdateCmd updates one plugin by name, or all outdated plugins when
// name is empty (async).
func pluginUpdateCmd(name string) tea.Cmd {
	return func() tea.Msg {
		results, err := ops.Update(name)
		if err != nil {
			return pluginActionMsg{action: "update", err: err}
		}
		updated := 0
		for _, r := range results {
			if r.Err == nil && r.Skipped == "" && r.To != "" {
				updated++
			}
		}
		switch updated {
		case 0:
			return pluginActionMsg{action: "update", text: "nothing to update"}
		case 1:
			for _, r := range results {
				if r.Err == nil && r.Skipped == "" && r.To != "" {
					return pluginActionMsg{action: "update",
						text: fmt.Sprintf("updated %s %s -> %s", r.Name, r.From, r.To)}
				}
			}
		default:
			return pluginActionMsg{action: "update",
				text: fmt.Sprintf("updated %d plugins", updated)}
		}
		return pluginActionMsg{action: "update", text: "nothing to update"}
	}
}

// pluginUninstallCmd removes an installed plugin or policy (async).
func pluginUninstallCmd(name string) tea.Cmd {
	return func() tea.Msg {
		kind, err := ops.Uninstall(name)
		if err != nil {
			return pluginActionMsg{action: "uninstall", err: err}
		}
		return pluginActionMsg{action: "uninstall", text: fmt.Sprintf("uninstalled %s '%s'", kind, name)}
	}
}

// pluginOutdatedCmd checks installed plugins for newer upstream versions
// (async).
func pluginOutdatedCmd() tea.Cmd {
	return func() tea.Msg {
		outdated := ops.Outdated()
		if len(outdated) == 0 {
			return pluginActionMsg{action: "outdated", text: "all plugins up to date"}
		}
		return pluginActionMsg{action: "outdated",
			text:     fmt.Sprintf("%d plugins outdated — [u] updates the selection, [U] all", len(outdated)),
			outdated: outdated}
	}
}

// loadDetailCmd asynchronously loads plugin detail content for a resource.
// It queries the PaneRouter for a renderer and calls RenderDetail.
func loadDetailCmd(router *PaneRouter, node *NodeRow, width int) tea.Cmd {
	resourceID := ""
	if node != nil {
		resourceID = node.ID
	}
	return func() tea.Msg {
		if node == nil || router == nil {
			return detailLoadedMsg{resourceID: resourceID, err: fmt.Errorf("no node or router")}
		}

		resourceType := GetResourceType(node)
		if resourceType == "" {
			return detailLoadedMsg{resourceID: resourceID, err: fmt.Errorf("no resource type")}
		}

		renderer, ok := router.GetRenderer(resourceType)
		if !ok {
			return detailLoadedMsg{resourceID: resourceID, err: fmt.Errorf("no renderer for %s", resourceType)}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()

		vm, actions, err := renderer.RenderDetail(ctx, node.ID, resourceType)
		if err != nil {
			return detailLoadedMsg{resourceID: resourceID, err: err}
		}

		content, err := renderViewModel(vm, width)
		if err != nil {
			return detailLoadedMsg{resourceID: resourceID, err: err}
		}

		return detailLoadedMsg{resourceID: resourceID, content: content, actions: actions}
	}
}

// prepareActionCmd exports a draft into the existing CLI review/preflight path.
// Plugin UI action IDs alone never authorize cloud mutation.
func prepareActionCmd(node *NodeRow, actionID string) tea.Cmd {
	resourceID := ""
	if node != nil {
		resourceID = node.ID
	}
	return func() tea.Msg {
		path, err := ops.ExportRemediationDraft("", resourceID, actionID)
		return actionDraftMsg{path: path, err: err}
	}
}

// reviewActionCmd hands terminal ownership to the same CLI executable. Arguments
// are passed directly (never through a shell); neither --force nor signature
// bypass flags are supplied. The CLI owns preflight, confirmation and auditing.
func reviewActionCmd(path string, dryRun bool) tea.Cmd {
	executable, err := os.Executable()
	if err != nil {
		return func() tea.Msg { return actionProcessMsg{dryRun: dryRun, err: err} }
	}
	args := []string{"remediate", "--file", path}
	if dryRun {
		args = append(args, "--dry-run")
	}
	runner := &capturingExecCmd{cmd: exec.Command(executable, args...)}
	return tea.Exec(runner, func(err error) tea.Msg {
		return actionProcessMsg{dryRun: dryRun, err: formatCapturedErr(err, runner.stderrBuf.String())}
	})
}

// statusMsg creates a simple status message for display.
func statusMsg(text string) tea.Msg {
	return struct{ text string }{text: text}
}

// ── Update ────────────────────────────────────────────────────────────────────

func (d Dashboard) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {

	case tea.WindowSizeMsg:
		d.w, d.h = msg.Width, msg.Height
		d.searchInput.SetWidth(max(1, d.w-6))
		d.ensureVisible()
		return d, nil

	case tea.BackgroundColorMsg:
		d.isDark = msg.IsDark()
		d.theme = theme.New(d.isDark, d.noColor, d.asciiMode)
		return d, nil

	case spinner.TickMsg:
		if d.scanning || d.horizonSyncing {
			var cmd tea.Cmd
			d.spinner, cmd = d.spinner.Update(msg)
			return d, cmd
		}
		return d, nil

	case horizonStatusMsg:
		d.horizonLoggedIn = msg.loggedIn
		d.horizonEmail = msg.email
		return d, nil

	case horizonSyncMsg:
		d.horizonSyncing = false
		if msg.err != nil {
			cmds = append(cmds, d.setStatus("Horizon sync failed: "+msg.err.Error()))
			return d, tea.Batch(cmds...)
		}
		if msg.result != nil {
			switch {
			case msg.result.NotLoggedIn:
				d.horizonLoggedIn = false
				cmds = append(cmds, d.setStatus("Not logged in to Horizon — run 'cs login' first"))
			case msg.result.Expired:
				d.horizonLoggedIn = false
				cmds = append(cmds, d.setStatus("Horizon session expired — run 'cs login' to re-authenticate"))
			case msg.result.NoScanData:
				cmds = append(cmds, d.setStatus("No local scan snapshot found — run a live scan first"))
			default:
				d.horizonLoggedIn = true
				d.horizonLastSnap = msg.result.SnapshotID
				switch {
				case msg.result.ScanJobID != "":
					cmds = append(cmds, d.setStatus("Synced to Horizon · scan "+msg.result.ScanJobID))
				case msg.result.SnapshotID != "":
					cmds = append(cmds, d.setStatus("Synced to Horizon · snapshot "+msg.result.SnapshotID))
				default:
					cmds = append(cmds, d.setStatus("Synced snapshot to Horizon"))
				}
				cmds = append(cmds, loadHorizonPlansCmd())
			}
		}
		return d, tea.Batch(cmds...)

	case horizonPlansMsg:
		d.horizonPlansLoaded = true
		if msg.err != nil {
			d.horizonPlanErr = msg.err.Error()
			return d, nil
		}
		d.horizonPlanErr = ""
		if msg.result != nil {
			if msg.result.NotLoggedIn || msg.result.Expired {
				d.horizonLoggedIn = false
				d.horizonPlans = nil
				d.horizonCursor = 0
			} else {
				d.horizonLoggedIn = true
				d.horizonPlans = msg.result.Plans
				if d.horizonCursor >= len(d.horizonPlans) {
					d.horizonCursor = max(0, len(d.horizonPlans)-1)
				}
			}
		}
		return d, nil

	case scanCompletedMsg:
		d.scanning = false
		d.demoMode = msg.demo
		if msg.err != nil {
			d.scanErr = msg.err.Error()
			if isNoPluginsErr(d.scanErr) {
				if msg.graph != nil {
					d.loadGraph(msg.graph)
				}
				cmds = append(cmds, d.setStatus("No active plugins — press [7] to install plugins or [D] for Demo Sandbox"))
			} else if msg.graph != nil {
				d.loadGraph(msg.graph)
				cmds = append(cmds, d.setStatus("Partial scan: "+msg.err.Error()))
			} else {
				cmds = append(cmds, d.setStatus("Scan failed: "+msg.err.Error()))
			}
		} else {
			d.scanErr = ""
			d.loadGraph(msg.graph)
			label := "Scan complete"
			if msg.demo {
				label = "Demo environment loaded"
			}
			cmds = append(cmds, d.setStatus(fmt.Sprintf("%s · %d resources", label, d.total)))
		}
		cmds = append(cmds, loadAuditCmd(), loadCapsulesCmd())
		return d, tea.Batch(cmds...)

	case pluginsLoadedMsg:
		d.pluginRows = msg.rows
		d.pluginLoaded = true
		if len(d.pluginRows) == 0 && d.mode != ModePlugins {
			d.pluginSection = 1
		}
		return d, nil

	case auditLoadedMsg:
		d.sauLog = msg.entries
		return d, nil

	case capsulesLoadedMsg:
		if !d.demoMode {
			d.sauCapsules = msg.capsules
			if d.capsuleCursor >= len(d.sauCapsules) {
				d.capsuleCursor = max(0, len(d.sauCapsules)-1)
			}
		}
		return d, nil

	case revertProcessMsg:
		d.actionDraftBusy = false
		if msg.err != nil {
			d.actionDraftError = "S.A.U. rollback failed (" + msg.scope + "): " + msg.err.Error()
			d.actionProcessResult = ""
		} else if msg.dryRun {
			d.actionDraftError = ""
			d.actionProcessResult = "S.A.U. rollback preflight passed for " + msg.scope + ". No cloud changes made."
		} else {
			d.actionDraftError = ""
			d.actionProcessResult = "S.A.U. rollback completed for " + msg.scope + ". Capsule & audit ledger updated."
		}
		d.subView = "actionReview"
		return d, tea.Batch(loadAuditCmd(), loadCapsulesCmd())

	case statusClearMsg:
		if msg.seq == d.statusSeq {
			d.statusMsg = ""
		}
		return d, nil

	case tea.KeyPressMsg:
		k := msg.String()
		if k == "ctrl+c" {
			return d, tea.Quit
		}

		// Egress & Transfer Calculator modal (Mode 5 [e])
		if d.egressCalcOpen {
			switch k {
			case "esc":
				d.egressCalcOpen = false
				return d, nil
			case "tab":
				d.egressFocusField = (d.egressFocusField + 1) % 3
				d.egressSrcInput.Blur()
				d.egressDstInput.Blur()
				d.egressGBInput.Blur()
				switch d.egressFocusField {
				case 0:
					d.egressSrcInput.Focus()
				case 1:
					d.egressDstInput.Focus()
				case 2:
					d.egressGBInput.Focus()
				}
				return d, nil
			default:
				var cmd tea.Cmd
				switch d.egressFocusField {
				case 0:
					d.egressSrcInput, cmd = d.egressSrcInput.Update(msg)
				case 1:
					d.egressDstInput, cmd = d.egressDstInput.Update(msg)
				case 2:
					d.egressGBInput, cmd = d.egressGBInput.Update(msg)
				}
				return d, cmd
			}
		}

		// Command Palette toggle (: or Ctrl+P)
		if (k == ":" || k == "ctrl+p") && !d.searchActive && !d.pluginInstallActive && !d.paletteOpen && d.subView == "" {
			d.paletteOpen = true
			d.paletteQuery = ""
			d.paletteCursor = 0
			d.helpOpen = false
			d.supportOpen = false
			return d, nil
		}

		if d.paletteOpen {
			return d.updatePalette(msg, &cmds)
		}

		// Help modal toggle
		if k == "?" && !d.searchActive && !d.pluginInstallActive {
			d.helpOpen = !d.helpOpen
			d.supportOpen = false
			return d, nil
		}

		// Support / Provenance modal toggle
		if k == "u" && !d.searchActive && !d.pluginInstallActive && d.mode != ModePlugins && d.mode != ModeLedger {
			d.supportOpen = !d.supportOpen
			d.helpOpen = false
			return d, nil
		}

		// Close modal if open
		if d.helpOpen || d.supportOpen {
			if k == "esc" || k == "q" || k == "?" || k == "u" {
				d.helpOpen = false
				d.supportOpen = false
				return d, nil
			}
			return d, nil
		}

		// Text inputs own keys when active
		if (d.mode == ModeOverview || d.mode == ModeResources || d.mode == ModeWaste) && d.searchActive {
			return d.updateMode(msg, &cmds)
		}
		if d.mode == ModePlugins && d.pluginInstallActive {
			return d.updateMode(msg, &cmds)
		}

		// Sub-view routing
		if d.subView != "" {
			return d.updateSubView(msg, &cmds)
		}

		// Detail action shortcuts take precedence over the global mode numbers.
		if (d.mode == ModeDetail || d.mode == ModeResources) && len(k) == 1 {
			idx := int(k[0] - '1')
			if idx >= 0 && idx < len(d.detailActions) && idx < 9 {
				return d.updateMode(msg, &cmds)
			}
		}

		// Global keys (case-insensitive for all single-letter commands)
		if len(k) == 1 && k[0] >= 'A' && k[0] <= 'Z' {
			k = strings.ToLower(k)
		}
		switch k {
		case "1", "2", "3", "4", "5", "6", "7":
			d.switchToMode(int(k[0]-'0'), &cmds)
		case "s":
			if d.mode == ModeLedger {
				return d.updateMode(msg, &cmds)
			}
			d.cycleSort()
			cmds = append(cmds, d.setStatus("Sort: "+d.SortMode))
		case "]":
			next := d.mode + 1
			if next > ModePlugins {
				next = ModeOverview
			}
			d.switchToMode(next, &cmds)
		case "[":
			prev := d.mode - 1
			if prev < ModeOverview {
				prev = ModePlugins
			}
			d.switchToMode(prev, &cmds)
		case "tab", "shift+tab":
			d.inspectorFocus = !d.inspectorFocus
		case "r":
			if d.mode == ModePlugins || d.mode == ModeLedger {
				return d.updateMode(msg, &cmds)
			}
			if d.scanFn != nil && !d.scanning {
				d.scanning = true
				d.scanErr = ""
				cmds = append(cmds, d.spinner.Tick, runScanCmd(d.scanFn, d.demoMode), d.setStatus("Rescanning infrastructure..."))
			}
		case "d", "m":
			if d.scanFn != nil && !d.scanning {
				d.scanning = true
				d.scanErr = ""
				nextDemo := !d.demoMode
				label := "Switching to live scan..."
				if nextDemo {
					label = "Loading synthetic demo environment..."
				}
				cmds = append(cmds, d.spinner.Tick, runScanCmd(d.scanFn, nextDemo), d.setStatus(label))
			} else if d.scanFn == nil {
				d.demoMode = !d.demoMode
				cmds = append(cmds, d.setStatus("Toggled demo flag"))
			}
		case "/":
			if d.mode == ModeOverview || d.mode == ModeResources {
				return d.updateMode(msg, &cmds)
			}
		case "esc":
			if d.mode == ModeResources && d.inspectorFocus {
				d.inspectorFocus = false
				return d, nil
			}
			if d.mode == ModeDetail {
				d.mode = ModeOverview
				d.subView = ""
				d.inspectorFocus = false
				return d, nil
			}
			if d.searchActive {
				d.searchActive = false
				d.searchInput.Blur()
				return d, nil
			}
			if d.searchQuery != "" {
				d.searchQuery = ""
				d.searchInput.SetValue("")
				d.rebuildVisibleNodes()
				return d, nil
			}
		case "q":
			return d, tea.Quit
		default:
			return d.updateMode(msg, &cmds)
		}
		return d, tea.Batch(cmds...)

	case tea.MouseClickMsg:
		return d.handleMouseClick(msg, &cmds)

	case tea.MouseWheelMsg:
		return d.handleMouseWheel(msg, &cmds)

	case nodesLoadedMsg:
		if len(msg.nodes) > 0 {
			d.parseNodes(msg.nodes)
		}

	case configLoadedMsg:
		for k, v := range msg.m {
			d.cfgVals[k] = fmt.Sprintf("%v", v)
		}

	case actionProcessMsg:
		d.actionDraftBusy = false
		if msg.err != nil {
			d.actionDraftError = "CLI remediation failed: " + msg.err.Error()
			d.actionProcessResult = ""
		} else if msg.dryRun {
			d.actionDraftError = ""
			d.actionProcessResult = "Provider preflight passed. No cloud changes made."
		} else {
			d.actionDraftError = ""
			d.actionProcessResult = "Remediation completed. Audit ledger updated."
		}
		d.subView = "actionReview"
		cmds = append(cmds, loadAuditCmd(), loadCapsulesCmd())

	case actionDraftMsg:
		d.actionDraftBusy = false
		d.actionDraftPath = msg.path
		if msg.err != nil {
			d.actionDraftError = msg.err.Error()
		}
		d.subView = "actionReview"

	case planLoadedMsg:
		if msg.err == nil {
			d.localPlan = msg.plan
			d.plan = msg.hcl
			d.planCursor = 0
			count := 0
			if msg.plan != nil {
				count = len(msg.plan.Actions)
			}
			cmds = append(cmds, d.setStatus(fmt.Sprintf("Remediation plan ready (%d actions) · press [6] to review", count)))
		} else {
			d.plan = "Error loading plan: " + msg.err.Error()
			cmds = append(cmds, d.setStatus("Plan generation failed: "+msg.err.Error()))
		}

	case detailLoadedMsg:
		if d.selected == nil || d.selected.ID != msg.resourceID {
			return d, nil
		}
		d.detailLoading = false
		if msg.err != nil {
			d.detailError = msg.err.Error()
			d.detailContent = ""
			d.detailActions = nil
		} else {
			d.detailContent = msg.content
			d.detailActions = msg.actions
			d.detailError = ""
		}

	case struct{ text string }:
		cmds = append(cmds, d.setStatus(msg.text))

	case pluginActionMsg:
		d.pluginBusy = false
		if msg.err != nil {
			cmds = append(cmds, d.setStatus(fmt.Sprintf("plugin %s failed: %v", msg.action, msg.err)))
		} else {
			cmds = append(cmds, d.setStatus("plugin "+msg.text))
		}
		if msg.action == "outdated" {
			d.pluginOutdated = msg.outdated
		}
		// Refresh the plugin view after any plugin mutation.
		if msg.action == "install" || msg.action == "update" || msg.action == "uninstall" {
			d.pluginRows = ops.ListPlugins()
			d.pluginOutdated = nil
			if d.pluginCursor >= len(d.pluginRows) && d.pluginCursor > 0 {
				d.pluginCursor = len(d.pluginRows) - 1
			}
		}

	case registryCatalogMsg:
		d.registryLoaded = true
		if msg.err != nil {
			d.registryErr = msg.err.Error()
		} else {
			d.registryErr = ""
			d.registryPlugins = msg.plugins
			if d.registryCursor >= len(d.registryPlugins) {
				d.registryCursor = max(0, len(d.registryPlugins)-1)
			}
		}
	}

	return d, tea.Batch(cmds...)
}

func (d *Dashboard) switchToMode(mode int, cmds *[]tea.Cmd) {
	if d.unseenTabs != nil {
		d.unseenTabs[mode] = false
	}
	if mode == ModeResources {
		d.enterResourcesMode(cmds)
		return
	}
	d.mode, d.cursor, d.subView, d.inspectorFocus = mode, 0, "", false
	if mode == ModePlugins {
		if !d.pluginLoaded {
			d.pluginRows = ops.ListPlugins()
			d.pluginLoaded = true
			if len(d.pluginRows) == 0 {
				d.pluginSection = 1
			}
		} else if len(d.pluginRows) == 0 {
			d.pluginSection = 1
		}
		if !d.registryLoaded {
			*cmds = append(*cmds, loadRegistryCatalogCmd())
		}
	}
	if mode == ModeLedger {
		*cmds = append(*cmds, loadAuditCmd(), loadHorizonPlansCmd())
	}
}

func (d *Dashboard) enterResourcesMode(cmds *[]tea.Cmd) {
	d.mode, d.subView, d.inspectorFocus = ModeResources, "", false
	if d.selected == nil {
		if res := d.GetSelectedResource(); res != nil {
			d.selected = res
		} else if nodes := d.visibleNodesList(); len(nodes) > 0 {
			d.selected = nodes[0]
		}
	}
	if d.selected != nil {
		d.detailScroll = 0
		d.detailLoading = true
		d.detailError = ""
		*cmds = append(*cmds, loadDetailCmd(d.paneRouter, d.selected, max(1, d.w-48)))
	}
}

// syncSelectedFromCursor keeps d.selected aligned with d.treeCursor in Resources mode.
func (d *Dashboard) syncSelectedFromCursor(cmds *[]tea.Cmd) {
	res := d.GetSelectedResource()
	if res == nil {
		return
	}
	if d.selected != nil && d.selected.ID == res.ID {
		return
	}
	d.selected = res
	d.detailScroll = 0
	d.detailLoading = true
	d.detailError = ""
	d.detailContent = ""
	d.detailActions = nil
	*cmds = append(*cmds, loadDetailCmd(d.paneRouter, d.selected, max(1, d.w-48)))
}

var horizonTabs = []struct {
	num   int
	label string
}{
	{ModeOverview, "1 Overview"},
	{ModeResources, "2 Resources"},
	{ModeWaste, "3 Waste"},
	{ModeCarbon, "4 Carbon"},
	{ModeTopology, "5 Topology"},
	{ModeLedger, "6 Plans"},
	{ModePlugins, "7 Plugins"},
}

func (d *Dashboard) parseNodes(nodes []map[string]interface{}) {
	d.total = len(nodes)
	newRows := make([]NodeRow, 0, len(nodes))
	d.blocks = 0
	d.blocked = d.blocked[:0]
	totalCost := 0.0
	wasteCost := 0.0

	for _, m := range nodes {
		verdict, engine := classifyNode(m)
		id, _ := m["id"].(string)
		name, _ := m["name"].(string)
		if name == "" {
			name, _ = m["Name"].(string)
		}
		prov, _ := m["provider_type"].(string)
		service, _ := m["service"].(string)
		region, _ := m["region"].(string)
		rtype, _ := m["resource_type"].(string)
		if rtype == "" {
			rtype = service
		}
		cost := toFloat(m["cost"])
		totalCost += cost

		row := NodeRow{
			ID: id, Name: name, Prov: prov, Service: service, Region: region,
			Rtype: rtype, Cost: cost, Verdict: verdict, Engine: engine, Props: m,
		}
		if isNodeWaste(&row) {
			wasteCost += cost
		}
		if verdict == "BLOCK" {
			d.blocks++
			d.blocked = append(d.blocked, row)
		}

		newRows = append(newRows, row)
	}
	d.buf = newRows
	d.display = newRows
	d.totalSpend = totalCost
	d.savings = wasteCost
	d.buildConnections(nodes)
}

// buildConnections extracts cross-cloud CIDR/VPC links and graph-edge groups.
func (d *Dashboard) buildConnections(nodes []map[string]interface{}) {
	cidrMap := map[string]map[string]bool{} // cidr/vpc → set of providers
	cidrCost := map[string]float64{}
	cidrCount := map[string]int{}
	cidrPIIViolation := map[string]bool{}
	nodeByID := make(map[string]map[string]interface{}, len(nodes))

	for _, m := range nodes {
		if id, _ := m["id"].(string); id != "" {
			nodeByID[id] = m
		}
		cidr := firstNetworkSegmentProp(m)
		if cidr == "" {
			continue
		}
		prov, _ := m["provider_type"].(string)
		if prov == "" {
			prov = "UNKNOWN"
		}
		if cidrMap[cidr] == nil {
			cidrMap[cidr] = map[string]bool{}
		}
		cidrMap[cidr][strings.ToUpper(prov)] = true
		cidrCost[cidr] += toFloat(m["cost"])
		cidrCount[cidr]++

		if violated, _ := m["compliance_violation"].(bool); violated {
			cidrPIIViolation[cidr] = true
		} else if v, _ := m["data_classification"].(string); v == "PII" {
			if compliant, ok := m["residency_compliant"].(bool); ok && !compliant {
				cidrPIIViolation[cidr] = true
			} else if allowed, ok := m["allowed_region"].(string); ok && allowed != "" {
				if reg, _ := m["region"].(string); reg != "" && reg != allowed {
					cidrPIIViolation[cidr] = true
				}
			}
		}
	}

	d.conns = d.conns[:0]
	for cidr, provSet := range cidrMap {
		provs := make([]string, 0, len(provSet))
		for p := range provSet {
			provs = append(provs, p)
		}
		sort.Strings(provs)
		status := "COMPLIANT"
		if cidrPIIViolation[cidr] {
			status = "PII VIOLATION"
		}
		d.conns = append(d.conns, ConnRow{
			CIDR:   cidr,
			Provs:  strings.Join(provs, " + "),
			Count:  cidrCount[cidr],
			CostMo: cidrCost[cidr],
			Status: status,
			Kind:   "cidr",
		})
	}

	// Also aggregate real graph edges by relationship so topology reflects graph connectivity.
	if len(d.edges) > 0 {
		type edgeGroup struct {
			provs map[string]bool
			count int
			cost  float64
			cross bool
		}
		groups := map[string]*edgeGroup{}
		for _, e := range d.edges {
			rel := e.Relationship
			if rel == "" {
				rel = "CONNECTED_TO"
			}
			g := groups[rel]
			if g == nil {
				g = &edgeGroup{provs: map[string]bool{}}
				groups[rel] = g
			}
			g.count++
			src := nodeByID[e.SourceID]
			dst := nodeByID[e.TargetID]
			if src != nil {
				if p, _ := src["provider_type"].(string); p != "" {
					g.provs[strings.ToUpper(p)] = true
				}
				g.cost += toFloat(src["cost"])
			}
			if dst != nil {
				if p, _ := dst["provider_type"].(string); p != "" {
					g.provs[strings.ToUpper(p)] = true
				}
			}
			if src != nil && dst != nil {
				sr, _ := src["region"].(string)
				dr, _ := dst["region"].(string)
				if sr != "" && dr != "" && sr != dr {
					g.cross = true
				}
			}
		}
		for rel, g := range groups {
			provs := make([]string, 0, len(g.provs))
			for p := range g.provs {
				provs = append(provs, p)
			}
			sort.Strings(provs)
			provLabel := strings.Join(provs, " + ")
			if provLabel == "" {
				provLabel = "GRAPH"
			}
			status := "COMPLIANT"
			if g.cross {
				status = "CROSS-ZONE"
			}
			d.conns = append(d.conns, ConnRow{
				CIDR:   "edge:" + rel,
				Provs:  provLabel,
				Count:  g.count,
				CostMo: g.cost,
				Status: status,
				Kind:   "edge",
			})
		}
	}

	sort.Slice(d.conns, func(i, j int) bool {
		vi := strings.Contains(d.conns[i].Status, "VIOLATION")
		vj := strings.Contains(d.conns[j].Status, "VIOLATION")
		if vi != vj {
			return vi
		}
		if d.conns[i].CostMo != d.conns[j].CostMo {
			return d.conns[i].CostMo > d.conns[j].CostMo
		}
		return d.conns[i].CIDR < d.conns[j].CIDR
	})

	if d.selConn >= len(d.conns) {
		d.selConn = max(0, len(d.conns)-1)
	}

	// Build tree structure for provider-grouped view
	d.buildTree()
}

// firstNetworkSegmentProp extracts a generic network segment identifier
// (CIDR, VPC, subnet, or network ID) case-insensitively from any provider plugin.
func firstNetworkSegmentProp(m map[string]interface{}) string {
	want := []string{"breadcrumb_cidr", "cidr_block", "cidrblock", "cidr", "vpc_id", "vpcid", "network_id", "subnet_id", "subnetid"}
	lowered := make(map[string]string, len(m))
	for k, v := range m {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			lowered[strings.ToLower(k)] = strings.TrimSpace(s)
		}
	}
	for _, key := range want {
		if v, ok := lowered[key]; ok {
			return v
		}
	}
	return ""
}

// buildTree constructs a hierarchical tree: Provider → Service → Resource
func (d *Dashboard) buildTree() {
	// If no tree state exists, create empty map
	if d.treeState == nil {
		d.treeState = make(map[string]bool)
	}

	// Group nodes by Provider → Service (normalize to uppercase for display)
	providerMap := make(map[string]map[string][]NodeRow)
	for _, n := range d.buf {
		prov := strings.ToUpper(n.Prov)
		if prov == "" {
			prov = "UNKNOWN"
		}
		svc := n.Service
		if svc == "" {
			svc = "Other"
		}
		// Store with original provider for resource lookup
		originalProv := n.Prov
		n.Prov = prov
		if providerMap[prov] == nil {
			providerMap[prov] = make(map[string][]NodeRow)
		}
		providerMap[prov][svc] = append(providerMap[prov][svc], n)
		// Restore original
		n.Prov = originalProv
	}

	// Build tree structure
	d.treeRoot = &TreeNode{
		ID:       "root",
		Label:    "All Providers",
		Children: nil,
		Expanded: true,
		Resource: nil,
		Level:    -1,
	}

	// Sort providers for deterministic order
	providers := make([]string, 0, len(providerMap))
	for p := range providerMap {
		providers = append(providers, p)
	}
	sort.Strings(providers)

	for _, prov := range providers {
		provNode := &TreeNode{
			ID:       "prov:" + prov,
			Label:    prov,
			Children: nil,
			Expanded: d.treeState["prov:"+prov],
			Resource: nil,
			Level:    0,
		}
		// Default to expanded if no state is stored yet.
		if _, ok := d.treeState["prov:"+prov]; !ok {
			provNode.Expanded = true
		}

		// Sort services
		services := make([]string, 0, len(providerMap[prov]))
		for s := range providerMap[prov] {
			services = append(services, s)
		}
		sort.Strings(services)

		for _, svc := range services {
			svcNode := &TreeNode{
				ID:       "svc:" + prov + ":" + svc,
				Label:    svc,
				Children: nil,
				Expanded: d.treeState["svc:"+prov+":"+svc],
				Resource: nil,
				Level:    1,
			}
			// Default to expanded if no state is stored yet.
			if _, ok := d.treeState["svc:"+prov+":"+svc]; !ok {
				svcNode.Expanded = true
			}

			// Sort resources within each service by cost desc, then name.
			svcNodes := providerMap[prov][svc]
			sort.SliceStable(svcNodes, func(i, j int) bool {
				if svcNodes[i].Cost != svcNodes[j].Cost {
					return svcNodes[i].Cost > svcNodes[j].Cost
				}
				return svcNodes[i].Name < svcNodes[j].Name
			})
			// Add resource nodes
			for idx := range svcNodes {
				res := svcNodes[idx]
				resNode := &TreeNode{
					ID:       "res:" + res.ID,
					Label:    res.Name,
					Children: nil,
					Expanded: false,
					Resource: &res,
					Level:    2,
				}
				svcNode.Children = append(svcNode.Children, resNode)
			}
			provNode.Children = append(provNode.Children, svcNode)
		}
		d.treeRoot.Children = append(d.treeRoot.Children, provNode)
	}

	// Build visible nodes list with filtering and auto-expand
	d.rebuildVisibleNodes()
}

// nodeMatchesSearch checks if a tree node matches the search query
func (d *Dashboard) nodeMatchesSearch(node *TreeNode, query string) bool {
	if query == "" {
		return true
	}
	q := strings.ToLower(query)

	if node.Resource != nil {
		// This is a resource node - check ID, name, type
		if strings.Contains(strings.ToLower(node.Resource.ID), q) ||
			strings.Contains(strings.ToLower(node.Resource.Name), q) ||
			strings.Contains(strings.ToLower(node.Resource.Rtype), q) ||
			strings.Contains(strings.ToLower(node.Resource.Prov), q) ||
			strings.Contains(strings.ToLower(node.Resource.Region), q) {
			return true
		}
	}
	// Group nodes match if their label matches
	if strings.Contains(strings.ToLower(node.Label), q) {
		return true
	}
	return false
}

// SetSearchQuery updates the search filter and rebuilds visible nodes
func (d *Dashboard) SetSearchQuery(query string) {
	d.searchQuery = query
	d.rebuildVisibleNodes()
}

// toggleExpand expands/collapses a node at the current cursor position
func (d *Dashboard) toggleExpand() {
	if d.treeCursor >= 0 && d.treeCursor < len(d.visibleNodes) {
		node := d.visibleNodes[d.treeCursor]
		if node.Level < 2 { // Can only expand provider/service nodes
			node.Expanded = !node.Expanded
			// Save state
			d.treeState[node.ID] = node.Expanded
			d.rebuildVisibleNodes()
		}
	}
}

// MoveCursorTree moves the cursor up/down through visible nodes
func (d *Dashboard) MoveCursorTree(delta int) {
	newCursor := d.treeCursor + delta
	if newCursor < 0 {
		newCursor = 0
	}
	if newCursor >= len(d.visibleNodes) {
		newCursor = len(d.visibleNodes) - 1
	}
	if newCursor >= 0 {
		d.treeCursor = newCursor
		d.ensureVisible()
	}
}

// ensureVisible ensures the cursor is within the visible viewport (virtual scroll)
func (d *Dashboard) ensureVisible() {
	listH := max(1, d.h-11) // Same row budget as the tree viewport.
	if d.treeCursor < d.scrollOffset {
		d.scrollOffset = d.treeCursor
	}
	if d.treeCursor >= d.scrollOffset+listH {
		d.scrollOffset = d.treeCursor - listH + 1
	}
	if d.scrollOffset < 0 {
		d.scrollOffset = 0
	}
}

// GetSelectedResource returns the resource at the current cursor position
func (d *Dashboard) GetSelectedResource() *NodeRow {
	if d.treeCursor >= 0 && d.treeCursor < len(d.visibleNodes) {
		return d.visibleNodes[d.treeCursor].Resource
	}
	return nil
}

// UpdateSort updates the sort mode and order, then re-sorts visible nodes
func (d *Dashboard) UpdateSort(mode string) {
	// Toggle order if this is the same sort mode
	if d.SortMode == mode {
		d.SortOrder = !d.SortOrder
	} else {
		d.SortMode = mode
		d.SortOrder = false // Default to descending for new sort mode
	}

	d.sortVisibleNodes()
	d.statusMsg = fmt.Sprintf("Sorted by %s (%s)", mode, d.getSortOrderStr())
}

// getSortOrderStr returns a string representation of the current sort order
func (d Dashboard) getSortOrderStr() string {
	if d.SortOrder {
		return "ascending"
	}
	return "descending"
}

// cycleSort rotates through cost -> name -> type sort modes.
func (d *Dashboard) cycleSort() {
	switch d.SortMode {
	case "cost":
		d.SortMode = "name"
		d.SortOrder = true
	case "name":
		d.SortMode = "type"
		d.SortOrder = true
	default:
		d.SortMode = "cost"
		d.SortOrder = false
	}
	d.sortVisibleNodes()
}

// saveLocalPlan writes d.localPlan to ~/.cloudslash/plans/plan-<timestamp>.json.
func (d *Dashboard) saveLocalPlan() (string, error) {
	if d.localPlan == nil || len(d.localPlan.Actions) == 0 {
		return "", fmt.Errorf("no remediation actions to save")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".cloudslash", "plans")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, fmt.Sprintf("plan-%s.json", time.Now().Format("20060102-150405")))
	raw, err := json.MarshalIndent(d.localPlan, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

// updateMode routes mode-specific key presses (case-insensitive for single-letter commands).
func (d Dashboard) updateMode(msg tea.KeyPressMsg, cmds *[]tea.Cmd) (tea.Model, tea.Cmd) {
	k := msg.String()
	if len(k) == 1 && k[0] >= 'A' && k[0] <= 'Z' {
		k = strings.ToLower(k)
	}
	switch d.mode {
	case ModeOverview:
		if d.searchActive {
			switch k {
			case "esc":
				d.searchActive = false
				d.searchInput.Blur()
				d.searchQuery = ""
				d.searchInput.SetValue("")
				d.rebuildVisibleNodes()
			case "enter":
				d.searchActive = false
				d.searchInput.Blur()
				d.searchQuery = d.searchInput.Value()
				d.rebuildVisibleNodes()
			default:
				var cmd tea.Cmd
				d.searchInput, cmd = d.searchInput.Update(msg)
				*cmds = append(*cmds, cmd)
				d.searchQuery = d.searchInput.Value()
				d.rebuildVisibleNodes()
			}
			return d, tea.Batch(*cmds...)
		}

		switch k {
		case "s":
			d.cycleSort()
			*cmds = append(*cmds, d.setStatus(fmt.Sprintf("Sorted by %s (%s)", d.SortMode, d.getSortOrderStr())))
		case "w":
			d.mode = ModeWaste
			d.cursor = 0
		case "c":
			d.mode = ModeCarbon
			d.cursor = 0
		case " ", "space":
			d.toggleExpand()
		case "n":
			d.UpdateSort("name")
			*cmds = append(*cmds, d.setStatus(d.statusMsg))
		case "t":
			d.UpdateSort("type")
			*cmds = append(*cmds, d.setStatus(d.statusMsg))
		case "e", "x":
			if err := d.exportCSV(); err != nil {
				*cmds = append(*cmds, d.setStatus("Export failed: "+err.Error()))
			} else {
				*cmds = append(*cmds, d.setStatus(d.statusMsg))
			}
		case "p":
			*cmds = append(*cmds, buildLocalPlanCmd(d.graph, d.wasteNodes()))
		case "b":
			d.triggerAutoDecide(cmds)
		case "j", "down":
			d.MoveCursorTree(1)
		case "k", "up":
			d.MoveCursorTree(-1)
		case "pgdown", "ctrl+d":
			d.MoveCursorTree(10)
		case "pgup", "ctrl+u":
			d.MoveCursorTree(-10)
		case "g":
			d.treeCursor = 0
			d.ensureVisible()
		case "G":
			if len(d.visibleNodes) > 0 {
				d.treeCursor = len(d.visibleNodes) - 1
				d.ensureVisible()
			}
		case "enter":
			if d.treeCursor >= 0 && d.treeCursor < len(d.visibleNodes) {
				if d.visibleNodes[d.treeCursor].Resource == nil {
					d.toggleExpand()
				} else {
					d.selected = d.visibleNodes[d.treeCursor].Resource
					d.mode = ModeResources
					d.inspectorFocus = false
					d.detailScroll = 0
					d.detailLoading = true
					d.detailError = ""
					*cmds = append(*cmds, loadDetailCmd(d.paneRouter, d.selected, max(1, d.w-48)))
				}
			} else {
				d.enterResourcesMode(cmds)
			}
		case "/":
			d.searchActive = true
			*cmds = append(*cmds, d.searchInput.Focus())
		default:
			if len(k) == 1 && k[0] >= '1' && k[0] <= '9' {
				idx := int(k[0] - '1')
				if idx >= 0 && idx < len(d.detailActions) {
					action := d.detailActions[idx]
					d.pendingAction = &action
					d.actionDraftPath, d.actionDraftError, d.actionProcessResult = "", "", ""
					d.subView = "confirmAction"
				}
			}
		}

	case ModeResources:
		if d.searchActive {
			switch k {
			case "esc":
				d.searchActive = false
				d.searchInput.Blur()
				d.searchQuery = ""
				d.searchInput.SetValue("")
				d.rebuildVisibleNodes()
			case "enter":
				d.searchActive = false
				d.searchInput.Blur()
				d.searchQuery = d.searchInput.Value()
				d.rebuildVisibleNodes()
				d.syncSelectedFromCursor(cmds)
			default:
				var cmd tea.Cmd
				d.searchInput, cmd = d.searchInput.Update(msg)
				*cmds = append(*cmds, cmd)
				d.searchQuery = d.searchInput.Value()
				d.rebuildVisibleNodes()
				d.syncSelectedFromCursor(cmds)
			}
			return d, tea.Batch(*cmds...)
		}

		if d.inspectorFocus {
			switch k {
			case "j", "down":
				d.detailScroll++
			case "k", "up":
				if d.detailScroll > 0 {
					d.detailScroll--
				}
			case "pgdown", "ctrl+d":
				d.detailScroll += 8
			case "pgup", "ctrl+u":
				d.detailScroll = max(0, d.detailScroll-8)
			case "g":
				d.detailScroll = 0
			case "a":
				if d.selected != nil {
					d.subView = "chooseAction"
				}
			case "t":
				d.mode = ModeTopology
				d.inspectorFocus = false
				d.selConn = 0
			case "p":
				*cmds = append(*cmds, buildLocalPlanCmd(d.graph, d.wasteNodes()))
			case "e", "x":
				if err := d.exportCSV(); err != nil {
					*cmds = append(*cmds, d.setStatus("Export failed: "+err.Error()))
				} else {
					*cmds = append(*cmds, d.setStatus(d.statusMsg))
				}
			}
			return d, tea.Batch(*cmds...)
		}

		switch k {
		case "s":
			d.cycleSort()
			d.syncSelectedFromCursor(cmds)
			*cmds = append(*cmds, d.setStatus(fmt.Sprintf("Sorted by %s (%s)", d.SortMode, d.getSortOrderStr())))
		case "c":
			d.UpdateSort("cost")
			d.syncSelectedFromCursor(cmds)
			*cmds = append(*cmds, d.setStatus(d.statusMsg))
		case "n":
			d.UpdateSort("name")
			d.syncSelectedFromCursor(cmds)
			*cmds = append(*cmds, d.setStatus(d.statusMsg))
		case "t":
			d.UpdateSort("type")
			d.syncSelectedFromCursor(cmds)
			*cmds = append(*cmds, d.setStatus(d.statusMsg))
		case "j", "down":
			d.MoveCursorTree(1)
			d.syncSelectedFromCursor(cmds)
		case "k", "up":
			d.MoveCursorTree(-1)
			d.syncSelectedFromCursor(cmds)
		case "pgdown", "ctrl+d":
			d.MoveCursorTree(10)
			d.syncSelectedFromCursor(cmds)
		case "pgup", "ctrl+u":
			d.MoveCursorTree(-10)
			d.syncSelectedFromCursor(cmds)
		case "g":
			d.treeCursor = 0
			d.ensureVisible()
			d.syncSelectedFromCursor(cmds)
		case "G":
			if len(d.visibleNodes) > 0 {
				d.treeCursor = len(d.visibleNodes) - 1
				d.ensureVisible()
				d.syncSelectedFromCursor(cmds)
			}
		case "J":
			d.detailScroll++
		case "K":
			if d.detailScroll > 0 {
				d.detailScroll--
			}
		case " ", "space":
			d.toggleExpand()
			d.syncSelectedFromCursor(cmds)
		case "enter":
			if d.treeCursor >= 0 && d.treeCursor < len(d.visibleNodes) {
				if d.visibleNodes[d.treeCursor].Resource == nil {
					d.toggleExpand()
				} else {
					d.selected = d.visibleNodes[d.treeCursor].Resource
					d.detailScroll = 0
					d.detailLoading = true
					d.detailError = ""
					*cmds = append(*cmds, loadDetailCmd(d.paneRouter, d.selected, max(1, d.w-48)))
				}
			}
		case "a":
			if d.selected != nil {
				d.subView = "chooseAction"
			}
		case "e", "x":
			if err := d.exportCSV(); err != nil {
				*cmds = append(*cmds, d.setStatus("Export failed: "+err.Error()))
			} else {
				*cmds = append(*cmds, d.setStatus(d.statusMsg))
			}
		case "p":
			*cmds = append(*cmds, buildLocalPlanCmd(d.graph, d.wasteNodes()))
		case "b":
			d.triggerAutoDecide(cmds)
		case "/":
			d.searchActive = true
			*cmds = append(*cmds, d.searchInput.Focus())
		default:
			if len(k) == 1 && k[0] >= '1' && k[0] <= '9' {
				idx := int(k[0] - '1')
				if idx >= 0 && idx < len(d.detailActions) {
					action := d.detailActions[idx]
					d.pendingAction = &action
					d.actionDraftPath, d.actionDraftError, d.actionProcessResult = "", "", ""
					d.subView = "confirmAction"
				}
			}
		}

	case ModeWaste:
		waste := d.filteredWasteNodes()
		switch k {
		case "j", "down":
			if d.cursor < len(waste)-1 {
				d.cursor++
			}
		case "k", "up":
			if d.cursor > 0 {
				d.cursor--
			}
		case " ", "space":
			if len(waste) > 0 && d.cursor < len(waste) {
				n := waste[d.cursor]
				staged := d.toggleStageWasteNode(n)
				count := 0
				if d.localPlan != nil {
					count = len(d.localPlan.Actions)
				}
				label := nonEmptyOr(n.Name, n.shortID())
				if staged {
					*cmds = append(*cmds, d.setStatus(fmt.Sprintf("Selected %s (%d staged · press [p] or [6] to review/apply)", label, count)))
				} else {
					*cmds = append(*cmds, d.setStatus(fmt.Sprintf("Deselected %s (%d staged)", label, count)))
				}
			}
		case "c":
			d.localPlan = nil
			d.plan = ""
			*cmds = append(*cmds, d.setStatus("Cleared staged selection"))
		case "pgdown", "ctrl+d":
			if len(waste) > 0 {
				d.cursor = min(len(waste)-1, d.cursor+10)
			}
		case "pgup", "ctrl+u":
			d.cursor = max(0, d.cursor-10)
		case "g":
			d.wasteGroupMode = (d.wasteGroupMode + 1) % 3
			d.cursor = 0
			*cmds = append(*cmds, d.setStatus("Waste grouping: "+d.wasteGroupLabel()))
		case "G":
			if len(waste) > 0 {
				d.cursor = len(waste) - 1
			}
		case "enter":
			if len(waste) > 0 && d.cursor < len(waste) {
				d.selected = waste[d.cursor]
				d.mode = ModeResources
				d.inspectorFocus = false
				d.detailScroll = 0
				d.detailLoading = true
				d.detailError = ""
				*cmds = append(*cmds, loadDetailCmd(d.paneRouter, d.selected, max(1, d.w-48)))
			}
		case "a":
			if len(waste) > 0 && d.cursor < len(waste) {
				d.selected = waste[d.cursor]
				d.subView = "chooseAction"
			}
		case "b":
			d.triggerAutoDecide(cmds)
		case "p":
			if d.localPlan != nil && len(d.localPlan.Actions) > 0 {
				d.mode = ModeLedger
				d.ledgerSection = 0
				d.cursor = 0
				*cmds = append(*cmds, d.setStatus(fmt.Sprintf("Reviewing %d selected item(s) — [r] dry-run · [x] apply", len(d.localPlan.Actions))))
			} else {
				*cmds = append(*cmds, buildLocalPlanCmd(d.graph, waste))
			}
		case "e", "x":
			if err := d.exportCSV(); err != nil {
				*cmds = append(*cmds, d.setStatus("Export failed: "+err.Error()))
			} else {
				*cmds = append(*cmds, d.setStatus(d.statusMsg))
			}
		}

	case ModeCarbon:
		cNodes := d.carbonNodes()
		switch k {
		case "j", "down":
			if d.cursor < len(cNodes)-1 {
				d.cursor++
			}
		case "k", "up":
			if d.cursor > 0 {
				d.cursor--
			}
		case "pgdown", "ctrl+d":
			if len(cNodes) > 0 {
				d.cursor = min(len(cNodes)-1, d.cursor+10)
			}
		case "pgup", "ctrl+u":
			d.cursor = max(0, d.cursor-10)
		case "g":
			d.cursor = 0
		case "G":
			if len(cNodes) > 0 {
				d.cursor = len(cNodes) - 1
			}
		case "enter":
			if len(cNodes) > 0 && d.cursor < len(cNodes) {
				d.selected = cNodes[d.cursor].node
				d.mode = ModeResources
				d.inspectorFocus = false
				d.detailScroll = 0
				d.detailLoading = true
				d.detailError = ""
				*cmds = append(*cmds, loadDetailCmd(d.paneRouter, d.selected, max(1, d.w-48)))
			}
		case "e", "x":
			if err := d.exportCSV(); err != nil {
				*cmds = append(*cmds, d.setStatus("Export failed: "+err.Error()))
			} else {
				*cmds = append(*cmds, d.setStatus(d.statusMsg))
			}
		}

	case ModeTopology:
		switch k {
		case "j", "down":
			if d.selConn < len(d.conns)-1 {
				d.selConn++
			}
		case "k", "up":
			if d.selConn > 0 {
				d.selConn--
			}
		case "g":
			d.selConn = 0
		case "G":
			if len(d.conns) > 0 {
				d.selConn = len(d.conns) - 1
			}
		case "enter":
			if len(d.conns) > 0 && d.selConn < len(d.conns) {
				d.subView = "connDetail"
			} else {
				*cmds = append(*cmds, d.setStatus("no measured connection selected"))
			}
		case "e":
			d.egressCalcOpen = true
			d.egressFocusField = 0
			d.egressSrcInput.Focus()
		}

	case ModeLedger:
		planCount := 0
		if d.localPlan != nil {
			planCount = len(d.localPlan.Actions)
		}
		focusHorizon := (d.horizonFocus || planCount == 0) && len(d.horizonPlans) > 0
		selectedHorizonID := func() string {
			if len(d.horizonPlans) == 0 {
				return ""
			}
			if d.horizonCursor >= 0 && d.horizonCursor < len(d.horizonPlans) {
				return d.horizonPlans[d.horizonCursor].ID
			}
			for _, hp := range d.horizonPlans {
				if hp.ExecutionState == "pending_execution" || hp.Status == "completed" {
					return hp.ID
				}
			}
			return d.horizonPlans[0].ID
		}
		switch k {
		case "h":
			d.ledgerSection = (d.ledgerSection + 1) % 4
			d.horizonFocus = d.ledgerSection == 1
			d.inspectorFocus = false
			secNames := []string{"Local Staged [A]", "Horizon Handoffs [B]", "Audit Ledger [C]", "Rollback Capsules [D]"}
			*cmds = append(*cmds, d.setStatus("Section: "+secNames[d.ledgerSection]))
		case "j", "down":
			switch d.ledgerSection {
			case 1:
				if d.horizonCursor < len(d.horizonPlans)-1 {
					d.horizonCursor++
				}
			case 2:
				if d.cursor < len(d.sauLog)-1 {
					d.cursor++
				}
			case 3:
				if d.capsuleCursor < len(d.sauCapsules)-1 {
					d.capsuleCursor++
				}
			default:
				if planCount > 0 && d.planCursor < planCount-1 {
					d.planCursor++
				}
			}
		case "k", "up":
			switch d.ledgerSection {
			case 1:
				if d.horizonCursor > 0 {
					d.horizonCursor--
				}
			case 2:
				if d.cursor > 0 {
					d.cursor--
				}
			case 3:
				if d.capsuleCursor > 0 {
					d.capsuleCursor--
				}
			default:
				if d.planCursor > 0 {
					d.planCursor--
				}
			}
		case "g":
			switch d.ledgerSection {
			case 1:
				d.horizonCursor = 0
			case 2:
				d.cursor = 0
			case 3:
				d.capsuleCursor = 0
			default:
				d.planCursor = 0
			}
		case "G":
			switch d.ledgerSection {
			case 1:
				if len(d.horizonPlans) > 0 {
					d.horizonCursor = len(d.horizonPlans) - 1
				}
			case 2:
				if len(d.sauLog) > 0 {
					d.cursor = len(d.sauLog) - 1
				}
			case 3:
				if len(d.sauCapsules) > 0 {
					d.capsuleCursor = len(d.sauCapsules) - 1
				}
			default:
				if planCount > 0 {
					d.planCursor = planCount - 1
				}
			}
		case "u":
			if len(d.sauCapsules) == 0 {
				*cmds = append(*cmds, d.setStatus("No S.A.U. rollback capsules available yet"))
				break
			}
			cur := clampInt(d.capsuleCursor, 0, len(d.sauCapsules)-1)
			c := &d.sauCapsules[cur]
			if c.Reverted {
				*cmds = append(*cmds, d.setStatus("Capsule "+c.ID+" is already reverted"))
				break
			}
			if d.demoMode {
				now := time.Now().UTC()
				c.Reverted = true
				c.RevertedAt = &now
				c.RevertStatus = "demo-reverted"
				d.sauLog = append([]sauItem{{
					TS:     now.Format("2006-01-02 15:04:05"),
					Action: "RESTORE",
					Node:   c.CRN,
					Rule:   "demo-revert",
				}}, d.sauLog...)
				*cmds = append(*cmds, d.setStatus("[DEMO] Reverted single resource "+c.CRN+" via "+c.RollbackAction))
			} else {
				d.actionDraftBusy = true
				*cmds = append(*cmds, revertCRNCmd(c.CRN, false), d.setStatus("Reverting single resource "+c.CRN+"..."))
			}
		case "v":
			if len(d.sauCapsules) == 0 {
				*cmds = append(*cmds, d.setStatus("No S.A.U. rollback capsules available yet"))
				break
			}
			cur := clampInt(d.capsuleCursor, 0, len(d.sauCapsules)-1)
			planID := d.sauCapsules[cur].PlanID
			if planID == "" {
				*cmds = append(*cmds, d.setStatus("Selected capsule is standalone — press [u] to revert single resource"))
				break
			}
			if d.demoMode {
				now := time.Now().UTC()
				revertedCount := 0
				// sauCapsules is already ordered newest-first (LIFO).
				for i := range d.sauCapsules {
					if d.sauCapsules[i].PlanID == planID && !d.sauCapsules[i].Reverted {
						d.sauCapsules[i].Reverted = true
						d.sauCapsules[i].RevertedAt = &now
						d.sauCapsules[i].RevertStatus = "demo-reverted"
						d.sauLog = append([]sauItem{{
							TS:     now.Format("2006-01-02 15:04:05"),
							Action: "RESTORE",
							Node:   d.sauCapsules[i].CRN,
							Rule:   "demo-plan-lifo",
						}}, d.sauLog...)
						revertedCount++
					}
				}
				*cmds = append(*cmds, d.setStatus(fmt.Sprintf("[DEMO] Reverted entire plan %s (%d resource(s) in reverse LIFO order)", planID, revertedCount)))
			} else {
				d.actionDraftBusy = true
				*cmds = append(*cmds, revertPlanCmd(planID, false), d.setStatus("Reverting entire plan "+planID+" in LIFO order..."))
			}
		case "l":
			if d.demoMode {
				if len(d.sauCapsules) == 0 {
					*cmds = append(*cmds, d.setStatus("[DEMO] No un-reverted capsules to undo"))
					break
				}
				now := time.Now().UTC()
				var targetPlan string
				revertedCount := 0
				for i := range d.sauCapsules {
					if !d.sauCapsules[i].Reverted {
						targetPlan = d.sauCapsules[i].PlanID
						if targetPlan == "" {
							d.sauCapsules[i].Reverted = true
							d.sauCapsules[i].RevertedAt = &now
							d.sauCapsules[i].RevertStatus = "demo-reverted"
							revertedCount = 1
						}
						break
					}
				}
				if targetPlan != "" {
					for i := range d.sauCapsules {
						if d.sauCapsules[i].PlanID == targetPlan && !d.sauCapsules[i].Reverted {
							d.sauCapsules[i].Reverted = true
							d.sauCapsules[i].RevertedAt = &now
							d.sauCapsules[i].RevertStatus = "demo-reverted"
							revertedCount++
						}
					}
				}
				*cmds = append(*cmds, d.setStatus(fmt.Sprintf("[DEMO] Undid latest intervention (%d resource(s))", revertedCount)))
			} else {
				d.actionDraftBusy = true
				*cmds = append(*cmds, revertLastCmd(false), d.setStatus("Undoing latest S.A.U. intervention..."))
			}
		case "p":
			*cmds = append(*cmds, buildLocalPlanCmd(d.graph, d.wasteNodes()))
		case "b":
			d.triggerAutoDecide(cmds)
		case "w":
			if path, err := d.saveLocalPlan(); err != nil {
				*cmds = append(*cmds, d.setStatus("Save plan failed: "+err.Error()))
			} else {
				*cmds = append(*cmds, d.setStatus("Plan written to "+path))
			}
		case "enter":
			if focusHorizon {
				if id := selectedHorizonID(); id != "" {
					*cmds = append(*cmds, reviewHorizonPlanCmd(id, true))
				}
			} else if planCount > 0 && d.planCursor < planCount {
				act := d.localPlan.Actions[d.planCursor]
				d.selected = &NodeRow{ID: act.CRN, Name: act.CRN, Rtype: act.ResourceType, Cost: act.EstCostSavingsUSD}
				a := Action{ID: act.Action, Label: strings.ToUpper(act.Action), Dangerous: true}
				d.pendingAction = &a
				d.actionDraftPath, d.actionDraftError, d.actionProcessResult = "", "", ""
				d.subView = "confirmAction"
			} else if len(d.sauLog) > 0 {
				d.subView = "revert"
			} else {
				*cmds = append(*cmds, d.setStatus("no local audit entry selected"))
			}
		case "t":
			d.enforce = !d.enforce
			state := "Advisory"
			if d.enforce {
				state = "Enforcing"
			}
			*cmds = append(*cmds, d.setStatus("S.A.U. policy mode: "+state))
		case "s":
			if !d.horizonSyncing {
				d.horizonSyncing = true
				*cmds = append(*cmds, d.spinner.Tick, syncToHorizonCmd(d.graph, d.demoMode), d.setStatus("Syncing snapshot to Horizon..."))
			}
		case "f":
			*cmds = append(*cmds, loadHorizonPlansCmd(), d.setStatus("Refreshing Horizon signed plans..."))
		case "r":
			if d.ledgerSection == 3 && len(d.sauCapsules) > 0 {
				cur := clampInt(d.capsuleCursor, 0, len(d.sauCapsules)-1)
				c := d.sauCapsules[cur]
				if d.demoMode {
					d.actionDraftError = ""
					d.actionDraftBusy = false
					d.actionDraftPath = "(demo rollback simulation)"
					d.actionProcessResult = fmt.Sprintf("[DEMO] Rollback preflight ready: %s -> %s (capsule %s).", c.CRN, c.RollbackAction, c.ID)
					d.subView = "actionReview"
				} else {
					d.actionDraftBusy = true
					*cmds = append(*cmds, revertCRNCmd(c.CRN, true), d.setStatus("Dry-run verifying rollback for "+c.CRN+"..."))
				}
			} else if d.ledgerSection == 0 && planCount > 0 {
				if d.demoMode {
					d.actionDraftError = ""
					d.actionDraftBusy = false
					d.actionDraftPath = "(demo simulation)"
					d.actionProcessResult = fmt.Sprintf("[DEMO] Preflight passed: %d actions verified (0 blocking edges, -%s/mo).", planCount, theme.FormatCurrency(d.localPlanSavings()))
					d.subView = "actionReview"
				} else if path, err := d.saveLocalPlan(); err != nil {
					*cmds = append(*cmds, d.setStatus("Dry-run save failed: "+err.Error()))
				} else {
					d.actionDraftPath = path
					d.actionDraftBusy = true
					d.subView = "actionReview"
					*cmds = append(*cmds, reviewActionCmd(path, true), d.setStatus("Running local S.A.U. dry-run preflight..."))
				}
			} else if targetID := selectedHorizonID(); targetID == "" {
				*cmds = append(*cmds, d.setStatus("No plan available — press [p] to compile local plan or [f] to fetch Horizon"))
			} else {
				*cmds = append(*cmds, reviewHorizonPlanCmd(targetID, true))
			}
		case "x":
			if d.ledgerSection == 0 && planCount > 0 {
				act := d.localPlan.Actions[clampInt(d.planCursor, 0, planCount-1)]
				d.selected = &NodeRow{ID: act.CRN, Name: act.CRN, Rtype: act.ResourceType, Cost: act.EstCostSavingsUSD}
				a := Action{ID: act.Action, Label: strings.ToUpper(act.Action), Dangerous: true}
				d.pendingAction = &a
				d.sauConfirmInput.SetValue("")
				d.sauConfirmInput.Focus()
				d.subView = "confirmAction"
			} else if targetID := selectedHorizonID(); targetID == "" {
				*cmds = append(*cmds, d.setStatus("No plan available — press [p] to compile local plan or [f] to fetch Horizon"))
			} else {
				*cmds = append(*cmds, reviewHorizonPlanCmd(targetID, false))
			}
		}

	case ModePlugins:
		if d.pluginInstallActive {
			switch k {
			case "esc":
				d.pluginInstallActive = false
				d.pluginInstallInput.Blur()
				d.pluginInstallInput.SetValue("")
			case "enter":
				ref := strings.TrimSpace(d.pluginInstallInput.Value())
				d.pluginInstallActive = false
				d.pluginInstallInput.Blur()
				d.pluginInstallInput.SetValue("")
				if ref == "" {
					*cmds = append(*cmds, d.setStatus("plugin install: empty ref"))
					break
				}
				if d.pluginBusy {
					*cmds = append(*cmds, d.setStatus("plugin operation already running"))
					break
				}
				d.pluginBusy = true
				*cmds = append(*cmds, d.setStatus("installing "+ref+"..."), pluginInstallCmd(ref))
			default:
				var cmd tea.Cmd
				d.pluginInstallInput, cmd = d.pluginInstallInput.Update(msg)
				*cmds = append(*cmds, cmd)
			}
			break
		}

		switch k {
		case "h":
			d.pluginSection = (d.pluginSection + 1) % 2
			if d.pluginSection == 1 && !d.registryLoaded {
				*cmds = append(*cmds, loadRegistryCatalogCmd())
			}
		case "j", "down":
			if d.pluginSection == 1 {
				if d.registryCursor < len(d.registryPlugins)-1 {
					d.registryCursor++
				}
			} else if d.pluginCursor < len(d.pluginRows)-1 {
				d.pluginCursor++
			}
			d.pluginConfirmUninstall = false
		case "k", "up":
			if d.pluginSection == 1 {
				if d.registryCursor > 0 {
					d.registryCursor--
				}
			} else if d.pluginCursor > 0 {
				d.pluginCursor--
			}
			d.pluginConfirmUninstall = false
		case " ", "space", "enter":
			if d.pluginSection == 0 {
				name := d.selectedPluginName()
				if name != "" {
					active, err := ops.TogglePlugin(name)
					if err != nil {
						*cmds = append(*cmds, d.setStatus("toggle failed: "+err.Error()))
					} else {
						d.pluginRows = ops.ListPlugins()
						state := "inactive"
						if active {
							state = "active"
						}
						*cmds = append(*cmds, d.setStatus("plugin "+name+": "+state))
					}
				}
			} else if d.pluginSection == 1 && len(d.registryPlugins) > 0 && !d.pluginBusy {
				p := d.registryPlugins[clampInt(d.registryCursor, 0, len(d.registryPlugins)-1)]
				if _, installed := d.installedPluginStatus(p.Name); installed {
					active, err := ops.TogglePlugin(p.Name)
					if err != nil {
						*cmds = append(*cmds, d.setStatus("toggle failed: "+err.Error()))
					} else {
						d.pluginRows = ops.ListPlugins()
						state := "inactive"
						if active {
							state = "active"
						}
						*cmds = append(*cmds, d.setStatus("plugin "+p.Name+": "+state))
					}
				} else if k == "enter" {
					d.pluginBusy = true
					*cmds = append(*cmds, d.setStatus("installing "+p.Name+" from registry..."), pluginInstallCmd(p.Name))
				}
			}
		case "a":
			if d.pluginSection == 0 {
				if name := d.selectedPluginName(); name != "" {
					executable, err := os.Executable()
					if err != nil {
						*cmds = append(*cmds, d.setStatus("auth failed: "+err.Error()))
					} else {
						runner := &capturingExecCmd{cmd: exec.Command(executable, "plugin", "auth", name)}
						*cmds = append(*cmds, tea.Exec(runner, func(err error) tea.Msg {
							if err != nil {
								return statusMsg("auth failed: " + formatCapturedErr(err, runner.stderrBuf.String()).Error())
							}
							return statusMsg("updated OS Keychain auth for plugin " + name)
						}))
					}
				}
			}
		case "esc":
			d.pluginConfirmUninstall = false
		case "i":
			d.pluginInstallActive = true
			d.pluginInstallInput.SetValue("")
			d.pluginInstallInput.Focus()
			d.pluginConfirmUninstall = false
		case "o":
			if d.pluginBusy {
				break
			}
			d.pluginBusy = true
			d.pluginConfirmUninstall = false
			*cmds = append(*cmds, d.setStatus("checking for outdated plugins..."), pluginOutdatedCmd())
		case "u":
			name := d.selectedPluginName()
			if name == "" || d.pluginBusy {
				break
			}
			d.pluginBusy = true
			d.pluginConfirmUninstall = false
			*cmds = append(*cmds, d.setStatus("updating "+name+"..."), pluginUpdateCmd(name))
		case "U":
			if d.pluginBusy {
				break
			}
			d.pluginBusy = true
			d.pluginConfirmUninstall = false
			*cmds = append(*cmds, d.setStatus("updating all outdated plugins..."), pluginUpdateCmd(""))
		case "x":
			name := d.selectedPluginName()
			if name == "" || d.pluginBusy {
				break
			}
			if !d.pluginConfirmUninstall {
				d.pluginConfirmUninstall = true
				break
			}
			d.pluginConfirmUninstall = false
			d.pluginBusy = true
			*cmds = append(*cmds, d.setStatus("uninstalling "+name+"..."), pluginUninstallCmd(name))
		case "l":
			d.pluginLogsOpen = !d.pluginLogsOpen
		case "r":
			d.pluginRows = ops.ListPlugins()
			d.pluginLoaded = true
			d.pluginConfirmUninstall = false
			*cmds = append(*cmds, loadRegistryCatalogCmd(), d.setStatus("reloaded plugins & live registry"))
		}
	}
	return d, tea.Batch(*cmds...)
}

// updateSubView routes key presses inside sub-views.
func (d Dashboard) updateSubView(msg tea.KeyPressMsg, cmds *[]tea.Cmd) (tea.Model, tea.Cmd) {
	switch d.subView {
	case "chooseAction":
		switch msg.String() {
		case "esc":
			d.subView = ""
		case "1", "2", "3":
			actions := []Action{{ID: "stop", Label: "Stop", Dangerous: true}, {ID: "start", Label: "Start", Dangerous: true}, {ID: "delete", Label: "Delete", Dangerous: true}}
			action := actions[int(msg.String()[0]-'1')]
			d.pendingAction = &action
			d.actionDraftPath, d.actionDraftError, d.actionProcessResult = "", "", ""
			d.subView = "confirmAction"
		}

	case "confirmAction":
		switch msg.String() {
		case "esc":
			d.pendingAction = nil
			d.sauConfirmInput.SetValue("")
			d.sauConfirmInput.Blur()
			d.subView = ""
		case "enter":
			val := strings.TrimSpace(d.sauConfirmInput.Value())
			if d.planHasDelete() && !strings.EqualFold(val, "yes") && !strings.EqualFold(val, "y") {
				*cmds = append(*cmds, d.setStatus(`Type "yes" and press Enter to execute`))
				break
			}
			d.sauConfirmInput.SetValue("")
			d.sauConfirmInput.Blur()
			if d.demoMode {
				// Simulate S.A.U. execution cleanly in demo mode without mutating real cloud accounts.
				count := 1
				saved := 0.0
				nowTS := time.Now().UTC().Format("2006-01-02 15:04Z")
				if d.pendingAction != nil && d.pendingAction.ID == "auto" && d.localPlan != nil && len(d.localPlan.Actions) > 0 {
					count = len(d.localPlan.Actions)
					saved = d.localPlanSavings()
					demoPlanID := d.localPlan.PlanID
					if demoPlanID == "" {
						demoPlanID = "demo-plan-" + time.Now().UTC().Format("150405")
					}
					for i, a := range d.localPlan.Actions {
						if i >= 25 {
							break
						}
						d.sauLog = append([]sauItem{{
							TS:     nowTS,
							Action: strings.ToUpper(a.Action),
							Node:   a.CRN,
							Rule:   "demo-ok",
						}}, d.sauLog...)
						d.sauCapsules = append([]capsule.Capsule{{
							ID:             fmt.Sprintf("cap_demo_%d_%d", time.Now().UnixNano(), i+1),
							PlanID:         demoPlanID,
							Seq:            i + 1,
							CRN:            a.CRN,
							Provider:       "demo",
							Action:         a.Action,
							RollbackAction: capsule.DefaultRollbackVerb(a.Action, nil),
							Snapshot:       map[string]string{"demo_snapshot": "pre_change_state", "plan_id": demoPlanID},
							Status:         "applied",
							ExecutedBy:     "demo",
							ExecutedAt:     time.Now().UTC(),
						}}, d.sauCapsules...)
					}
					d.localPlan.Actions = nil
					d.planCursor = 0
				} else if d.pendingAction != nil && d.selected != nil {
					saved = d.selected.Cost
					d.sauLog = append([]sauItem{{
						TS:     nowTS,
						Action: strings.ToUpper(d.pendingAction.ID),
						Node:   d.selected.ID,
						Rule:   "demo-ok",
					}}, d.sauLog...)
					d.sauCapsules = append([]capsule.Capsule{{
						ID:             fmt.Sprintf("cap_demo_%d", time.Now().UnixNano()),
						Seq:            1,
						CRN:            d.selected.ID,
						Provider:       d.selected.Prov,
						Action:         d.pendingAction.ID,
						RollbackAction: capsule.DefaultRollbackVerb(d.pendingAction.ID, nil),
						Snapshot:       map[string]string{"demo_snapshot": "pre_change_state"},
						Status:         "applied",
						ExecutedBy:     "demo",
						ExecutedAt:     time.Now().UTC(),
					}}, d.sauCapsules...)
				}
				d.actionDraftBusy = false
				d.actionDraftError = ""
				d.actionDraftPath = "(demo simulation — no live cloud mutations)"
				d.actionProcessResult = fmt.Sprintf("[DEMO] Simulated %d safe action(s) (-%s/mo). Capsules saved in Mode 6 [D] Rollback Capsules.", count, theme.FormatCurrency(saved))
				d.subView = "actionReview"
				break
			}
			if d.pendingAction != nil && d.pendingAction.ID == "auto" && d.localPlan != nil {
				if path, err := d.saveLocalPlan(); err != nil {
					*cmds = append(*cmds, d.setStatus("Save batch plan failed: "+err.Error()))
					d.subView = ""
				} else {
					d.actionDraftPath = path
					d.actionDraftBusy = true
					d.subView = "actionReview"
					*cmds = append(*cmds, reviewActionCmd(path, false), d.setStatus("Executing autonomous S.A.U. batch plan..."))
				}
			} else if d.pendingAction != nil && d.selected != nil {
				d.actionDraftBusy = true
				d.subView = "actionReview"
				*cmds = append(*cmds, prepareActionCmd(d.selected, d.pendingAction.ID))
			}
		default:
			if d.planHasDelete() {
				var cmd tea.Cmd
				d.sauConfirmInput, cmd = d.sauConfirmInput.Update(msg)
				*cmds = append(*cmds, cmd)
			}
		}
	case "actionReview":
		if d.actionDraftBusy {
			break
		}
		switch strings.ToLower(msg.String()) {
		case "esc":
			d.pendingAction = nil
			d.subView = ""
		case "v", "e":
			if d.actionDraftPath != "" && d.actionDraftError == "" {
				d.actionDraftBusy = true
				*cmds = append(*cmds, reviewActionCmd(d.actionDraftPath, strings.ToLower(msg.String()) == "v"))
			}
		}
	case "connDetail":
		switch strings.ToLower(msg.String()) {
		case "esc":
			d.subView = ""
		case "e":
			d.egressCalcOpen = true
			d.egressFocusField = 0
			d.egressSrcInput.Focus()
		}
	case "egress", "revert", "history", "quarantine", "costOverride":
		if msg.String() == "esc" {
			d.subView = ""
		}
	}
	return d, tea.Batch(*cmds...)
}

// triggerAutoDecide builds a full safe remediation plan from all unblocked waste
// findings and opens the Autonomous S.A.U. batch confirmation modal.
// triggerAutoDecide delegates plan compilation straight to Core's remediation
// engine (`remediation.BuildPlan` / `BuildPlanFromCandidates`) so TUI stays a
// pure presentation layer over Core.
func (d *Dashboard) triggerAutoDecide(cmds *[]tea.Cmd) {
	var plan *remediation.Plan
	if d.graph != nil && !d.demoMode {
		plan = remediation.BuildPlan(d.graph, "cloudslash-sau-auto")
	} else {
		waste := d.wasteNodes()
		cands := make([]remediation.Candidate, 0, len(waste))
		for _, n := range waste {
			cands = append(cands, nodeRowToCandidate(n, d.demoMode))
		}
		plan = remediation.BuildPlanFromCandidates(cands, "cloudslash-sau-auto")
	}
	if plan == nil || len(plan.Actions) == 0 {
		*cmds = append(*cmds, d.setStatus("No remediable waste findings available for autonomous execution"))
		return
	}
	d.localPlan = plan
	if raw, err := json.MarshalIndent(plan, "", "  "); err == nil {
		d.plan = string(raw)
	}
	d.mode = ModeLedger
	d.ledgerSection = 0
	d.horizonFocus = false
	d.pendingAction = &Action{ID: "auto", Label: "AUTONOMOUS S.A.U. BATCH", Dangerous: d.planHasDelete()}
	d.sauConfirmInput.SetValue("")
	d.sauConfirmInput.Focus()
	d.subView = "confirmAction"
	*cmds = append(*cmds, d.setStatus(fmt.Sprintf("CloudSlash selected %d safe actions (-%s/mo)", len(plan.Actions), theme.FormatCurrency(d.localPlanSavings()))))
}

// ── View ──────────────────────────────────────────────────────────────────────

func (d Dashboard) modeTitle() string {
	switch d.mode {
	case ModeOverview:
		return "Overview"
	case ModeResources:
		return "Resources"
	case ModeWaste:
		return "Waste & Sprawl"
	case ModeCarbon:
		return "Carbon (SCI)"
	case ModeTopology:
		return "Topology"
	case ModeLedger:
		return "Plans & Audit Ledger"
	case ModePlugins:
		return "Plugin Manager"
	default:
		return "Dashboard"
	}
}

func (d Dashboard) View() tea.View {
	v := tea.NewView(d.renderCompositedFrame())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.ReportFocus = true
	v.WindowTitle = fmt.Sprintf("CloudSlash — %s", d.modeTitle())
	if d.scanning {
		v.ProgressBar = tea.NewProgressBar(tea.ProgressBarIndeterminate, 0)
	}
	return v
}

// renderMain dispatches to the current mode renderer.
func (d Dashboard) renderMain(h int) string {
	if d.subView == "egress" || d.subView == "revert" || d.subView == "history" || d.subView == "quarantine" || d.subView == "costOverride" {
		return d.renderSubView(h)
	}
	if d.scanning && d.total == 0 {
		return d.renderScanningState(h)
	}

	switch d.mode {
	case ModeOverview:
		return d.renderMode1(h)
	case ModeResources:
		return d.renderMode2(h)
	case ModeWaste:
		return d.renderMode3(h)
	case ModeCarbon:
		return d.renderMode4(h)
	case ModeTopology:
		return d.renderMode5(h)
	case ModeLedger:
		return d.renderMode6(h)
	case ModePlugins:
		return d.renderMode7(h)
	default:
		return d.renderMode1(h)
	}
}

func (d Dashboard) renderScanningState(h int) string {
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(ColorBorder).
		Background(ColorSurface).
		Padding(1, 3).
		Width(min(64, max(20, d.w-4)))

	label := "Scanning configured plugins and local sources..."
	if d.demoMode {
		label = "Generating synthetic demo environment..."
	}
	content := []string{
		StyleIndigo.Render("◆ ") + StyleTitle.Render("CloudSlash Horizon"),
		StyleCaption.Render(rule(min(56, max(10, d.w-12)))),
		"",
		fmt.Sprintf("  %s  %s", d.spinner.View(), StyleSage.Render(label)),
		"",
		StyleCaption.Render("  Press [q] or [Ctrl+C] to exit at any time."),
	}
	rendered := box.Render(strings.Join(content, "\n"))
	return fitFrame(lipgloss.Place(d.w, h, lipgloss.Center, lipgloss.Center, rendered), d.w, h)
}

// UpdateCostDiff updates the cost diff display based on new scan results.
func (d *Dashboard) UpdateCostDiff(change float64, lastCost, currentCost float64) {
	if change == 0 {
		d.costDiffStr = ""
	} else {
		sign := "+"
		if change < 0 {
			sign = ""
		}
		d.costDiffStr = fmt.Sprintf("  cost: %s$%.1f/mo (prev: $%.1f → curr: $%.1f)",
			sign, change, lastCost, currentCost)
	}
}

// renderSubView renders overlay sub-views.
func (d Dashboard) renderSubView(h int) string {
	switch d.subView {
	case "chooseAction":
		return "Prepare a local remediation draft\n\n[1] Stop\n[2] Start\n[3] Delete\n\nThese are candidate actions, not confirmed provider capabilities.\nThe CLI must validate provider support and asks for confirmation.\nNo changes are made by selecting an action.\n\n[Esc] Cancel"

	case "confirmAction":
		if d.pendingAction == nil || d.selected == nil {
			return "No action selected. [Esc] Back"
		}
		return fmt.Sprintf("Prepare remediation draft\n\nResource: %s\nAction: %s\n\nThis exports an unsigned local plan. No cloud changes are made.\nReview and execute it through the CLI's remediation workflow.\nThe CLI will ask you to type yes before any mutation.\n\n[Enter] Export draft  [Esc] Cancel", d.selected.ID, d.pendingAction.ID)
	case "actionReview":
		if d.actionDraftBusy {
			return "Preparing draft or running CLI remediation…"
		}
		if d.actionDraftError != "" {
			return "Unable to prepare action: " + d.actionDraftError + "\n\n[Esc] Back"
		}
		quotedPath := "'" + strings.ReplaceAll(d.actionDraftPath, "'", "'\"'\"'") + "'"
		return "Draft saved.\n" + d.actionProcessResult + "\n\n" + d.actionDraftPath + "\n\nReview and provider preflight:\n  cs remediate --file " + quotedPath + " --dry-run\n\nAfter review, execute with confirmation:\n  cs remediate --file " + quotedPath + "\n\nThis is an unsigned local plan, not a Horizon-approved plan.\n[v] Run provider preflight  [e] Open CLI execution and confirmation  [Esc] Back"

	case "connDetail":
		return d.renderConnDetail(h)
	case "egress":
		return d.renderEgressCalc(h)
	case "history":
		return d.renderHistory(h)
	case "revert":
		return d.renderRevert(h)
	default:
		return sDim.Render("  [Esc] back") + "\n"
	}
}
