// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"github.com/DrSkyle/cloudslash-plugin-sdk/shared"
	internalconfig "github.com/DrSkyle/cloudslash/v2/pkg/config"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/history"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/notifier"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/pricing"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/storage"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/swarm"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/DrSkyle/cloudslash/v2/pkg/telemetry"
	"github.com/DrSkyle/cloudslash/v2/pkg/version"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	engineplugin "github.com/DrSkyle/cloudslash/v2/pkg/engine/plugin"
)

// ErrPartialResult indicates the scan completed but some resources were skipped due to API errors.
var ErrPartialResult = errors.New("scan completed with partial results")

// ExecutionProfile defines the trust boundary in which the engine runs.
// HostedReadOnly is used by the SaaS core runner and makes mutation impossible
// even if remediation environment variables are present.
type ExecutionProfile string

const (
	ExecutionProfileLocal          ExecutionProfile = "local"
	ExecutionProfileHostedReadOnly ExecutionProfile = "hosted-read-only"
)

// Config holds engine settings.
type Config struct {
	Region           string
	ProjectID        string
	SubscriptionID   string
	TFStatePath      string
	MockMode         bool
	RequiredTags     string
	SlackWebhook     string
	SlackChannel     string
	Headless         bool
	Verbose          bool
	ApplyFix         bool
	ExecutionProfile ExecutionProfile
	MaxConcurrency   int
	JsonLogs         bool
	RulesFile        string
	HistoryURL       string // "s3://bucket/key" or empty for local
	OutputDir        string // Directory for generated artifacts
	Heuristics       internalconfig.HeuristicConfig
	Time             string // "2023-10-27" or "-7d"

	// Parallel scanning configuration
	Parallel ParallelConfig

	// StrictMode forces a non-zero exit code on partial failures.
	StrictMode bool

	// Pricing overrides.
	DiscountRate float64 // Manual EDP/RI rate (e.g. 0.82)

	// Telemetry config.
	OtelEndpoint  string // "http://localhost:4318" or via env
	SkipTelemetry bool   // Set true if embedding in an app that already has OTEL

	// Plugin security & selection config.
	AllowUnsignedPlugins bool     // Allow execution of unsigned plugins
	EnabledPlugins       []string // Optional allowlist of plugin names (empty = all active installed plugins)

	// Dependencies.
	Logger   *slog.Logger
	CacheDir string
}

// Engine is the runtime core.
type Engine struct {
	// Core components.
	Graph  *graph.Graph
	Swarm  *swarm.Engine
	Logger *slog.Logger
	Tracer trace.Tracer

	// Immutable config.
	config    Config
	outputDir string
	s3Target  string // "s3://bucket/key" or empty

	// External dependencies.
	History  *history.Client
	Notifier *notifier.SlackClient
	Pricing  *pricing.Client
	Cache    ScanCache

	// ArtifactSink optionally overrides the sink selected from s3Target.
	// Used to inject non-S3 sinks without changing core upload logic.
	ArtifactSink storage.ArtifactSink

	// Dynamic Plugin State
	PluginRegistry map[string]shared.Provider

	// Rate limit manager for per-provider rate limiting with core ceiling
	RateLimitMgr *RateLimitManager

	// Plugin Router for capability-based routing
	PluginRouter *engineplugin.PluginRouter

	// Runtime state.

	// telemetryShutdown flushes OTel trace batches before exit.
	// Stored here so engine.Close() can call it. Was previously discarded with _ = shutdown.
	telemetryShutdown func(context.Context) error

	// OnNodeDiscovered is an optional callback fired after each heuristic completes.
	// args: heuristic name, waste items found, projected monthly savings USD.
	// Used by the daemon to stream real-time discovery events to TUI viewers.
	// Must be goroutine-safe — called from concurrent heuristic goroutines.
	OnNodeDiscovered func(name string, found int, savings float64)

	// OnNodeScanned fires for each individual node streamed from the gRPC plugin.
	// args: resource ID, resource type, AWS region.
	// Fires before heuristics run — gives raw discovery-phase visibility to viewers.
	OnNodeScanned func(id, resourceType, region string)

	// OnPolicyBlock fires when the CEL policy engine blocks a remediation action.
	// args: crn, ruleID, message, enforcementMode, triggerCount.
	OnPolicyBlock func(crn, ruleID, message, enforcementMode string, triggerCount int64)

	// OnGraphReady fires after the engine finishes building the graph.
	// The payload is a JSON-encoded state frame ready to broadcast.
	// Injected by the daemon so that pkg/engine never imports pkg/daemon.
	OnGraphReady func(payload []byte)
}

// Option defines a functional configuration override.
type Option func(*Engine)

// New initializes the Engine.
func New(ctx context.Context, opts ...Option) (*Engine, error) {
	// Safe defaults.
	handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		ReplaceAttr: redactSensitiveData,
	})
	e := &Engine{
		Graph:     graph.NewGraph(),
		Swarm:     swarm.NewEngine(),
		Logger:    slog.New(handler),
		Tracer:    otel.Tracer("cloudslash/engine"),
		outputDir: "cloudslash-out",
	}

	// Apply options.
	for _, opt := range opts {
		opt(e)
	}
	if e.config.ExecutionProfile == "" {
		e.config.ExecutionProfile = ExecutionProfileLocal
	}
	switch e.config.ExecutionProfile {
	case ExecutionProfileLocal, ExecutionProfileHostedReadOnly:
	default:
		return nil, fmt.Errorf("unknown execution profile %q", e.config.ExecutionProfile)
	}
	if e.config.ExecutionProfile == ExecutionProfileHostedReadOnly && e.config.ApplyFix {
		return nil, errors.New("hosted read-only execution cannot enable remediation")
	}

	slog.SetDefault(e.Logger)

	// Initialize RateLimitManager with core ceiling from config or default (100 RPS)
	ceiling := DefaultCoreCeiling
	if e.config.Parallel.MaxConcurrency > 0 {
		ceiling = float64(e.config.Parallel.MaxConcurrency)
	}
	e.RateLimitMgr = NewRateLimitManager(ceiling, e.Logger)
	e.RateLimitMgr.ConfigureFromConfig(e.config.Parallel)

	// Initialize telemetry. Store the shutdown func so engine.Close() can
	// flush the OTel batch before the process exits. The original code
	// discarded it with `_ = shutdown` which silently dropped all trace spans.
	if !e.config.SkipTelemetry {
		shutdown, err := telemetry.Init(ctx, version.AppName, version.Current, e.config.OtelEndpoint)
		if err != nil {
			e.Logger.Warn("Telemetry failed", "error", err)
		} else {
			e.telemetryShutdown = shutdown
		}
	}

	// Initialize history.
	var backend history.Backend
	if e.config.HistoryURL != "" {
		backend = history.NewLocalBackend(".cloudslash/history")
	} else {
		backend = history.NewLocalBackend(".cloudslash/history")
	}

	e.History = history.NewClient(backend)

	// Initialize scan cache if cache directory is configured.
	if e.config.CacheDir != "" {
		cache, err := NewMemoryScanCache(e.config.CacheDir)
		if err != nil {
			e.Logger.Warn("Failed to initialize scan cache", "error", err)
		} else {
			e.Cache = cache
		}
	}

	return e, nil
}

// WithLogger sets the logger.
func WithLogger(l *slog.Logger) Option {
	return func(e *Engine) {
		e.Logger = l
	}
}

// WithConcurrency sets the swarm limit.
func WithConcurrency(n int) Option {
	return func(e *Engine) {
		if n > 0 {
			e.Swarm.MaxWorkers = n
		}
	}
}

// WithPricing sets pricing provider.
func WithPricing(p *pricing.Client) Option {
	return func(e *Engine) {
		e.Pricing = p
	}
}

// WithConfig sets raw config.
func WithConfig(cfg Config) Option {
	return func(e *Engine) {
		e.config = cfg
		if cfg.OutputDir != "" {
			if strings.HasPrefix(cfg.OutputDir, "s3://") {
				e.s3Target = cfg.OutputDir
				e.outputDir = "cloudslash-out" // Generate locally first
			} else {
				e.outputDir = cfg.OutputDir
			}
		}
		if cfg.Logger != nil {
			e.Logger = cfg.Logger
		}
		if cfg.MaxConcurrency > 0 {
			e.Swarm.MaxWorkers = cfg.MaxConcurrency
		}
	}
}

// WithOnNodeScanned registers a per-individual-node callback, fired as each
// resource streams in from the gRPC plugin (before heuristics run).
// The daemon uses this to show raw discovery events to TUI viewers.
func WithOnNodeScanned(fn func(id, resourceType, region string)) Option {
	return func(e *Engine) {
		e.OnNodeScanned = fn
	}
}

// WithOnNodeDiscovered registers a per-heuristic completion callback.
// Fires after every heuristic finishes, regardless of whether it found waste.
// The daemon uses this to broadcast real discovery events to TUI viewers instead
// of a heartbeat timer.
func WithOnNodeDiscovered(fn func(name string, found int, savings float64)) Option {
	return func(e *Engine) {
		e.OnNodeDiscovered = fn
	}
}

// WithOnPolicyBlock registers a callback that fires when the CEL policy engine
// blocks a remediation action in enforcing mode.
func WithOnPolicyBlock(fn func(crn, ruleID, message, enforcementMode string, triggerCount int64)) Option {
	return func(e *Engine) {
		e.OnPolicyBlock = fn
	}
}

// WithOnGraphReady registers a callback fired after the mock graph is ready.
// The daemon injects a closure to broadcast graph state without pkg/engine
// importing pkg/daemon.
func WithOnGraphReady(fn func(payload []byte)) Option {
	return func(e *Engine) {
		e.OnGraphReady = fn
	}
}

// Run starts the analysis.
func (e *Engine) Run(ctx context.Context) (bool, *graph.Graph, *swarm.Engine, error) {
	ctx, span := e.Tracer.Start(ctx, "Engine.Run")
	defer span.End()

	// Crash safety.
	defer e.recoverPanic(ctx)

	if !e.config.Headless && !e.config.JsonLogs {
		fmt.Printf("%s %s [%s]\n", version.AppName, version.Current, version.License)
	}

	e.Logger.Info("Starting CloudSlash Engine", "concurrency", e.Swarm.MaxWorkers)
	e.Swarm.Start(ctx)
	defer e.Swarm.Stop()

	// Execute strategy.
	if e.config.MockMode {
		runMockMode(ctx, e)
		return true, e.Graph, e.Swarm, nil
	}

	// Real mode.
	done := runRealPipeline(ctx, e)

	// Await completion.
	if done != nil {
		if err := <-done; err != nil {
			return false, e.Graph, e.Swarm, err
		}
	}

	e.Graph.Mu.RLock()
	isPartial := e.Graph.Metadata.Partial
	failureCount := len(e.Graph.Metadata.FailedScopes)
	e.Graph.Mu.RUnlock()

	if isPartial {
		// 1. Add Telemetry Event (Observability)
		span.SetAttributes(attribute.Bool("scan.partial", true))
		span.SetAttributes(attribute.Int("scan.failed_scopes", failureCount))

		// 2. Enforce Strictness
		if e.config.StrictMode {
			e.Logger.Error("Strict Mode: Failing due to partial scan results")
			return true, e.Graph, e.Swarm, ErrPartialResult
		}

		// If not strict, we log but return nil (success)
		e.Logger.Warn("Scan finished with partial errors (StrictMode=false)")
	}

	return true, e.Graph, e.Swarm, nil
}

// recoverPanic handles failures.
func (e *Engine) recoverPanic(ctx context.Context) {
	if r := recover(); r != nil {
		tr := otel.Tracer("cloudslash/engine")
		// Use independent context.
		_, span := tr.Start(ctx, "CriticalPanic")

		stack := debug.Stack()

		// Record Exception in OTEL
		span.RecordError(fmt.Errorf("%v", r), trace.WithStackTrace(true))
		span.SetStatus(codes.Error, "CRITICAL FAILURE")
		span.SetAttributes(
			attribute.String("crash.stack", string(stack)),
			attribute.String("crash.reason", fmt.Sprintf("%v", r)),
		)
		span.End()

		// Log to Stdout (Container/Serverless friendly)
		e.Logger.Error("CRITICAL FAILURE", "error", r, "stack", string(stack))

		// Note: We do not os.Exit(1) here to allow the caller to handle the error state
		// if CloudSlash is used as a library.
	}
}

// redactSensitiveData scrubs sensitive keys from logs.
func redactSensitiveData(groups []string, a slog.Attr) slog.Attr {
	// List of keys to redact
	sensitiveKeys := map[string]bool{
		"account": true, "password": true, "access_key": true, "token": true,
		"secret": true, "api_key": true, "private_key": true, "auth_token": true,
		"refresh_token": true, "certificate": true, "signature": true,
		"credential": true, "ssh_key": true, "connection_string": true,
	}

	if sensitiveKeys[a.Key] {
		return slog.Attr{
			Key:   a.Key,
			Value: slog.StringValue("[REDACTED]"),
		}
	}
	return a
}

// HotLoadPlugin spins up a new incoming binary, establishes the gRPC handshake,
// registers the new schemas, and dynamically rebinds the Swarm orchestrator
// without dropping active connections or restarting the daemon.
func (e *Engine) HotLoadPlugin(ctx context.Context, path string) error {
	e.Logger.Info("Initiating Zero-Downtime Hot-Load", "plugin", path)

	// 1. Load the gRPC plugin sub-process
	provider, client, err := LoadProvider(path, e.config.AllowUnsignedPlugins)
	if err != nil {
		e.Logger.Error("Failed to spin up go-plugin", "err", err)
		return fmt.Errorf("failed to spin up go-plugin: %w", err)
	}

	// Extract provider name
	providerName := extractProviderName(path)
	pluginID := providerName + "-" + filepath.Base(path)

	// 2. Register with rate limiter
	if e.RateLimitMgr != nil {
		e.RateLimitMgr.RegisterPlugin(providerName, pluginID)
	}

	// 3. Establish Handshake
	resp, err := provider.Handshake(ctx, version.Current)
	if err != nil || resp == nil || !resp.Compatible {
		client.Kill()
		if e.RateLimitMgr != nil {
			e.RateLimitMgr.UnregisterPlugin(providerName, pluginID)
		}
		if err == nil && resp != nil {
			err = fmt.Errorf("%s", resp.Message)
		}
		if err == nil {
			err = fmt.Errorf("empty handshake response")
		}
		e.Logger.Error("Plugin handshake failed", "err", err)
		return fmt.Errorf("plugin handshake failed: %w", err)
	}

	e.Logger.Info("Handshake established with new plugin", "provider", providerName, "plugin_version", resp.PluginVersion, "compatible", resp.Compatible)

	// Acquire graph lock to register the new provider.
	e.Graph.Mu.Lock()
	defer e.Graph.Mu.Unlock()

	// Register the new provider in the Engine's internal registry map
	if e.PluginRegistry == nil {
		e.PluginRegistry = make(map[string]shared.Provider)
	}
	e.PluginRegistry[providerName] = provider

	// The Swarm allocator will pick up the new provider from the registry for future tasks.
	e.Logger.Info("Provider registered. Swarm will route future tasks to the new plugin.", "provider", providerName)

	return nil
}

// Close flushes telemetry spans and releases held resources.
// Call it with a short deadline before process exit so OTel batches are sent
// and the BadgerDB scan cache is properly closed.
//
//	defer e.Close()
func (e *Engine) Close() {
	if e.telemetryShutdown != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := e.telemetryShutdown(ctx); err != nil {
			e.Logger.Warn("telemetry shutdown error", "err", err)
		}
	}
	if e.Cache != nil {
		// ScanCache doesn't mandate Close() in its interface, but BadgerScanCache
		// wraps a BadgerDB that must be closed. Use io.Closer type assertion.
		type closer interface{ Close() error }
		if c, ok := e.Cache.(closer); ok {
			_ = c.Close()
		}
	}
}
