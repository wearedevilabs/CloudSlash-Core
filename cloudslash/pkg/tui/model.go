// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/provenance"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/rosetta"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/swarm"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/charmbracelet/bubbles/progress"
	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
)

// PaneState identifies the active capability pane in the Omni-Glass TUI.
type PaneState int

const (
	PaneForensics PaneState = iota + 1 // [1] Waste & Bin-Packing
	PanePhysics                        // [2] Min-Cut Egress
	PaneOracle                         // [3] Spot Risk Matrix
	PaneGenesis                        // [4] Cross-Cloud & Pricing
)

// LedgerEntry is one line in the S.A.U. Ledger ring buffer.
type LedgerEntry struct {
	Status  string // "EXEC", "OK", "ROLLBACK", "SAFE", "ERR"
	Message string
	At      time.Time
}

// Toast is a transient corner notification that auto-dismisses after ExpiresAt.
// Pushed via m.pushToast(); drained on tickMsg.
type Toast struct {
	Message   string
	Icon      string    // e.g. "✓" "⚡" "✗"
	Color     string    // lipgloss hex color, e.g. "#6FCF97"
	ExpiresAt time.Time // dismissed when time.Now().After(ExpiresAt)
}

// Async message types for Elm Architecture compliance.
// Heavy computations (MinCut GPU, Genesis HCL compile) run in goroutines
// and deliver results back to Update() as typed messages — never blocking the render loop.

// MinCutResult holds the output of Dinic's MaxFlow algorithm run against the topology graph.
// The dashboard displays this in the [Space] Rosetta AST viewport.
type MinCutResult struct {
	CutValue   float64
	CutNodes   []string
	EgressCost float64
}

// MinCutCalculatedMsg is returned by triggerMinCutCmd after Dinic's algorithm completes.
type MinCutCalculatedMsg struct{ Result MinCutResult }

// GenesisCompleteMsg is returned by triggerGenesisCmd after HCL compilation.
type GenesisCompleteMsg struct {
	HCL string
	Err error
}

// OracleLoadedMsg is returned by triggerOracleCmd after spot risk predictions are ready.
type OracleLoadedMsg struct{ SpotRisk map[string]float64 }

// ChronosphereResultMsg is delivered by the async chronosphere cmd when git blame completes.
// The blame target is the DESTINATION node's RefAttr line \u2014 the exact code that drew the
// cross-AZ connection and introduced the egress friction.
type ChronosphereResultMsg struct {
	Edge   *rosetta.PropertyEdge
	Record *provenance.ProvenanceRecord
	Err    error
}

// DaemonLedgerMsg carries a single ledger entry streamed from the background daemon.
type DaemonLedgerMsg struct {
	Status  string
	Message string
}

// DaemonDoneMsg signals the daemon has finished (COMPLETED or FAILED_ROLLED_BACK).
type DaemonDoneMsg struct {
	Status string // "COMPLETED" | "FAILED_ROLLED_BACK" | "DISCONNECTED"
}

type ViewState int

const (
	ViewStateList ViewState = iota
	ViewStateDetail
	ViewStateTopology
	ViewStateHelp
	ViewStatePhysics
	ViewStateSagaTimeline // [T] — vertical saga step timeline with cursor scrubbing
)

type TopologyLine struct {
	ID    string
	Text  string
	Level int
	Node  *graph.Node
}

type Model struct {
	// Core Engine Components.
	spinner  spinner.Model
	progress progress.Model
	Engine   *swarm.Engine
	Graph    *graph.Graph

	// state
	state    ViewState
	scanning bool
	isMock   bool
	Region   string

	// physics
	MinCut *MinCutResult

	// metrics
	startTime time.Time

	// filters
	SortMode   string
	FilterMode string
	// FilterQuery is the live text typed after pressing [/] in list view.
	// FilterActive is true while the filter input is focused.
	FilterQuery  string
	FilterActive bool

	// Omni-Glass multi-cloud state — dynamically driven by plugin discovery.
	// CloudGraphs[i] holds the PropertyGraph for CloudLabels[i].
	// The last slot is always reserved for CROSS-CLOUD graph union.
	// Length is determined at startup by plugin.DiscoverAll().
	CloudGraphs    []*rosetta.PropertyGraph // [0]=first provider, ..., [n-1]=CROSS-CLOUD
	CloudLabels    []string                 // tab labels, populated from discovered plugins
	ActiveTabIndex int                      // which cloud tab is active
	ActivePane     PaneState                // which capability pane is active

	// S.A.U. Ledger ring buffer (capped at 8 entries)
	LedgerEntries []LedgerEntry

	// Oracle: AZ → termination probability (0-1) from HMM predictor
	SpotRisk map[string]float64

	// Genesis: last compiled HCL output
	GenesisOutput string

	// Chronosphere: time-travel provenance state
	ChronoRecord  *provenance.ProvenanceRecord // current git blame result
	ChronoEdge    *rosetta.PropertyEdge        // which edge was queried
	ChronoVisible bool                         // modal open?
	SelectedEdge  int                          // cursor in the Min-Cut edge list

	// Swarm bulk selection tray — keys: node IDStr(), value: true when selected.
	// [Space] toggles, [A] selects all, [Esc] clears.
	// [O] drains this set into a single Swarm batch Saga.
	SelectedNodes map[string]bool

	// RepoRoot is the git repository root for provenance.Engine.
	// Set at startup from the working directory.
	RepoRoot string

	// ReadOnly is true when this TUI instance attached to a pre-existing daemon
	// as a secondary viewer. All keypress actions except [q] and Ctrl+C are ignored.
	// A "VIEWER" badge is shown in the HUD top-right.
	ReadOnly bool

	// XRayActive enables the Devi X-Ray overlay — shows raw heuristic telemetry as
	// a translucent amber scrolling panel over the current pane. Toggle: [X].
	XRayActive bool
	// XRayScroll is the vertical scroll offset for the X-Ray overlay.
	XRayScroll int

	// PaneSplitRatio controls content/ledger horizontal split (0.30 – 0.85).
	// Default 0.65 = content takes 65% width, ledger takes 35%.
	// Adjusted with [<] (shrink content) / [>] (grow content), or mouse-drag on border.
	PaneSplitRatio float64
	// DraggingBorder is true while the user is dragging the ledger border with the mouse.
	DraggingBorder bool

	// ToastQueue holds pending corner notification messages.
	// Each Toast auto-dismisses after its TTL expires on the next tickMsg.
	ToastQueue []Toast

	// CEL REPL state — [P] opens an interactive policy editor.
	// User types a CEL expression; on Enter, matching nodes are highlighted in the list.
	ReplOpen    bool
	ReplQuery   string
	ReplResults []*graph.Node // nodes matching the last executed expression
	ReplError   string        // last CEL eval error, shown in modal

	// ForecastVisible shows the cost-forecast overlay ([F] key).
	// Reads history.Client.LoadWindow(30) and projects next-month waste spend.
	ForecastVisible bool

	// SagaCursor is the highlighted row in the Saga Timeline view ([T]).
	SagaCursor int

	// PlaybackActive drives frame-by-frame automatic saga timeline replay.
	// [R] in ViewStateSagaTimeline starts it; each tickMsg advances SagaCursor.
	// [Space] or [Esc] stops it.
	PlaybackActive bool

	// TileMode splits the terminal vertically into two side-by-side panes.
	// Left pane = pane for m.ActivePane, right pane = SecondaryPane.
	// Toggle with [|]. Tab cycles which side has focus (ActiveSide).
	TileMode      bool
	SecondaryPane PaneState // right-side pane when TileMode=true
	ActiveSide    int       // 0=left, 1=right

	// ExportOpen shows the export format picker modal ([E] key).
	ExportOpen bool

	// HelpOpen shows the full keyboard shortcut reference modal ([?] key).
	HelpOpen bool

	// TetrisPacked is true after the [K] key triggers the Tetris Packer().
	// The Physics pane switches from the fragmented ASCII "before" view to the
	// packed "after" view showing empty nodes ready for S.A.U. quarantine.
	TetrisPacked bool

	// Ctrl+K Command Palette — global fuzzy resource finder.
	// PaletteOpen slides open a floating search overlay over the current pane.
	// PaletteQuery is the live typeahead string; PaletteResults holds filtered nodes.
	// PaletteCursor is the highlighted result row.
	PaletteOpen    bool
	PaletteQuery   string
	PaletteCursor  int
	PaletteResults []*graph.Node

	// Breathing S.A.U. Ledger animation.
	// LedgerPulse oscillates 0.0 → 1.0 → 0.0 driven by the tickMsg.
	// SagaActive is true while a batch Saga is in-flight.
	LedgerPulse float64
	SagaActive  bool

	// HoveredEdge tracks which Min-Cut edge the mouse is hovering over
	// for the Physics pane amber tooltip.
	HoveredEdge int
}

type tickMsg time.Time

// NewModel creates a Model before provider discovery completes.
func NewModel(e *swarm.Engine, g *graph.Graph, isMock bool, region string) Model {
	s := spinner.New()
	s.Spinner = spinner.Points
	prog := progress.New(progress.WithGradient("#4E876A", "#C29B38"))

	return Model{
		spinner:        s,
		progress:       prog,
		scanning:       !isMock,
		isMock:         isMock,
		Engine:         e,
		Graph:          g,
		state:          ViewStateList,
		startTime:      time.Now(),
		Region:         region,
		ActivePane:     PaneForensics,
		CloudLabels:    []string{},
		CloudGraphs:    []*rosetta.PropertyGraph{},
		ActiveTabIndex: 0,
		SpotRisk:       make(map[string]float64),
		SelectedNodes:  make(map[string]bool),
		LedgerEntries:  []LedgerEntry{{Status: "OK", Message: "S.A.U. CRDT engine online", At: time.Now()}},
		PaneSplitRatio: 0.65,
	}
}

// NewModelWithPlugins creates a Model with tabs dynamically driven by the
// result of plugin.DiscoverAll(). The CROSS-CLOUD tab is always appended last.
// Call this from scan.go after plugin discovery completes at startup.
func NewModelWithPlugins(e *swarm.Engine, g *graph.Graph, isMock bool, region string, pluginNames []string) Model {
	m := NewModel(e, g, isMock, region)

	if len(pluginNames) == 0 {
		return m
	}

	// Build labels: one tab per discovered provider, always ending with CROSS-CLOUD.
	labels := make([]string, 0, len(pluginNames)+1)
	labels = append(labels, pluginNames...)
	labels = append(labels, "CROSS-CLOUD")

	m.CloudLabels = labels
	m.CloudGraphs = make([]*rosetta.PropertyGraph, len(labels))
	return m
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(
		m.spinner.Tick,
		tea.Tick(500*time.Millisecond, func(t time.Time) tea.Msg {
			return tickMsg(t)
		}),
	)
}

// NewModelViewer creates a ReadOnly TUI model for secondary daemon viewers.
// It has no live engine or graph — it only receives streaming daemon.Frame updates
// from the socket via daemon.StreamCmd(conn).
func NewModelViewer(ledgerEntries []LedgerEntry, region string) Model {
	s := spinner.New()
	s.Spinner = spinner.Points
	prog := progress.New(progress.WithGradient("#4E876A", "#5E9C7C"))

	if len(ledgerEntries) == 0 {
		ledgerEntries = []LedgerEntry{{Status: "OK", Message: "S.A.U. daemon is active", At: time.Now()}}
	}

	return Model{
		spinner:        s,
		progress:       prog,
		scanning:       true, // show spinner until DaemonDoneMsg arrives
		ReadOnly:       true,
		state:          ViewStateList,
		startTime:      time.Now(),
		Region:         region,
		ActivePane:     PaneForensics,
		CloudLabels:    []string{"DAEMON"},
		CloudGraphs:    make([]*rosetta.PropertyGraph, 1),
		SpotRisk:       make(map[string]float64),
		SelectedNodes:  make(map[string]bool),
		LedgerEntries:  ledgerEntries,
		PaneSplitRatio: 0.65,
	}
}
