// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/go-plugin"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared"
	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	pb "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
	internalconfig "github.com/DrSkyle/cloudslash/v2/pkg/config"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/heuristics"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/notifier"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/pattern"
	engineplugin "github.com/DrSkyle/cloudslash/v2/pkg/engine/plugin"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/pricing"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/resolver"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/ring"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/verify"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph/linker"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph/temporal"
	"github.com/DrSkyle/cloudslash/v2/pkg/resource"
	"github.com/DrSkyle/cloudslash/v2/pkg/version"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	// s.a.u Integration (cloud-agnostic: backends are injected via RegisterSAUControlPlane)
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/quarantine"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/state"
)

type rawPlugin struct {
	provider     shared.Provider
	client       *plugin.Client
	providerName string
	pluginID     string
	// settings are the resolved user settings sent with every scan request.
	settings map[string]string
	mu       sync.RWMutex
}

func (p *rawPlugin) Name() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.providerName
}

func (p *rawPlugin) Handshake(ctx context.Context, coreVersion string) (*pb.HandshakeResponse, error) {
	return p.provider.Handshake(ctx, coreVersion)
}

func (p *rawPlugin) Scan(ctx context.Context, config map[string]string) (pb.Provider_ScanClient, error) {
	return p.provider.Scan(ctx, config)
}

func runRealPipeline(ctx context.Context, e *Engine) <-chan error {
	done := make(chan error, 1)
	fail := func(err error) <-chan error {
		done <- err
		close(done)
		return done
	}
	var err error

	// Init pricing. Provider-specific credential discovery lives inside the
	// provider plugins; the core pricing client is SDK-free.
	if e.Pricing == nil {
		e.Pricing, err = pricing.NewClient(ctx, e.Logger, e.config.CacheDir, e.config.DiscountRate)
		if err != nil {
			e.Logger.Warn("Pricing Client initialization failed", "error", err)
		}
	}

	// Initialize Temporal Store (BadgerDB) in $CLOUDSLASH_HOME/data or ~/.cloudslash/data
	// so scans never pollute arbitrary working directories with a stray .cloudslash/ folder.
	storePath := ".cloudslash/data"
	if envHome := strings.TrimSpace(os.Getenv("CLOUDSLASH_HOME")); envHome != "" {
		storePath = filepath.Join(envHome, "data")
	} else if homeDir, hErr := os.UserHomeDir(); hErr == nil && homeDir != "" {
		storePath = filepath.Join(homeDir, ".cloudslash", "data")
	}
	_ = os.MkdirAll(filepath.Dir(storePath), 0o755)
	ts, err := temporal.NewBadgerStore(storePath)
	if err != nil {
		e.Logger.Warn("Failed to initialize Temporal Store (BadgerDB). History will not be saved.", "error", err)
	}
	if e.config.Time != "" && ts == nil {
		return fail(fmt.Errorf("time travel requires a readable temporal store"))
	}

	// Check for Time Travel Request
	if e.config.Time != "" && ts != nil {
		e.Logger.Info("⏳ Time Travel Initiated", "target_time", e.config.Time)

		var targetTime time.Time

		// Custom Deterministic Time Parser
		if t, err := time.Parse("2006-01-02", e.config.Time); err == nil {
			targetTime = t
		} else {
			re := regexp.MustCompile(`^([+-]?\d+)([smhdwMy])$`)
			matches := re.FindStringSubmatch(e.config.Time)

			if len(matches) == 3 {
				val, err := strconv.Atoi(matches[1])
				if err != nil {
					e.Logger.Error("Invalid number in time duration", "error", err)
					return fail(fmt.Errorf("invalid time offset %q: %w", e.config.Time, err))
				}
				unit := matches[2]

				var multiplier time.Duration
				switch unit {
				case "s":
					multiplier = time.Second
				case "m":
					multiplier = time.Minute
				case "h":
					multiplier = time.Hour
				case "d":
					multiplier = 24 * time.Hour
				case "w":
					multiplier = 168 * time.Hour
				case "M":
					multiplier = 730 * time.Hour
				case "y":
					multiplier = 8760 * time.Hour
				}

				duration := time.Duration(val) * multiplier
				targetTime = time.Now().Add(duration)
				e.Logger.Info("Calculated Time Travel Target", "input", e.config.Time, "offset", duration, "target_time", targetTime)

			} else {
				e.Logger.Error("Invalid time format.", "input", e.config.Time)
				return fail(fmt.Errorf("invalid time format %q", e.config.Time))
			}
		}

		snapshot, err := ts.Snapshot(targetTime)
		if err != nil {
			e.Logger.Error("Failed to load snapshot", "error", err)
			return fail(fmt.Errorf("load snapshot: %w", err))
		}

		// Replace Engine Graph Store with Snapshot
		e.Graph.Mu.Lock()
		e.Graph.Store = snapshot
		e.Graph.Mu.Unlock()

		e.Logger.Info("Snapshot Loaded", "nodes", snapshot.NodeCount())
	}

	// START BACKGROUND GOROUTINE
	go func() {
		defer close(done)
		if ts != nil {
			defer ts.Close()
		}
		var scanErrors []error

		// Async Boundary Resolver Pool (Partitioned)
		const ShardCount = 64
		const RingCapacity = 8192

		rings := make([]*ring.RingBuffer, ShardCount)
		var resolverWg sync.WaitGroup

		// Initialize Rings and Workers
		for i := 0; i < ShardCount; i++ {
			rings[i] = ring.New(RingCapacity)
			resolverWg.Add(1)

			// Dedicated Worker for Shard i
			go func(shardID int, r *ring.RingBuffer) {
				defer resolverWg.Done()
				for {
					n := r.Poll()
					if n == nil {
						runtime.Gosched()
						continue
					}
					if n == ring.Sentinel {
						return
					}

					// We need to cast e.Graph.Store to UniversalGraph if ResolveBoundary needs it
					// Or update ResolveBoundary to take Graph interface.
					// Assuming e.Graph.Store is *UniversalGraph
					if ug, ok := e.Graph.Store.(*graph.UniversalGraph); ok {
						resolver.ResolveBoundary(ug, n)
					} else {
						// Fallback or log error?
					}
				}
			}(i, rings[i])
		}

		defer func() {
			for i := 0; i < ShardCount; i++ {
				rings[i].OfferSpin(ring.Sentinel)
			}
			resolverWg.Wait()
		}()

		providersByName := make(map[string]shared.Provider)

		// Only run scan if NOT doing Time Travel
		if e.config.Time == "" {
			// Discover every installed provider binary and optionally filter by --plugin.
			discovered := engineplugin.DiscoverAll()
			if len(discovered) == 0 {
				done <- fmt.Errorf("no provider plugins discovered")
				return
			}
			if len(e.config.EnabledPlugins) > 0 {
				want := make(map[string]bool, len(e.config.EnabledPlugins))
				for _, raw := range e.config.EnabledPlugins {
					for _, part := range strings.Split(raw, ",") {
						if p := strings.ToLower(strings.TrimSpace(part)); p != "" {
							want[p] = true
						}
					}
				}
				var filtered []engineplugin.DiscoveredPlugin
				var available []string
				for _, dp := range discovered {
					available = append(available, strings.ToLower(dp.ProviderName))
					if want[strings.ToLower(dp.ProviderName)] || want[strings.ToLower(dp.Name)] {
						filtered = append(filtered, dp)
					}
				}
				if len(filtered) == 0 {
					done <- fmt.Errorf("requested plugin(s) %v not found or disabled (active plugins: %s)", e.config.EnabledPlugins, strings.Join(available, ", "))
					return
				}
				discovered = filtered
			}

			// Initialize plugin router for capability-based routing
			router := engineplugin.NewPluginRouter()
			if err := router.InitializeRouter(ctx, discovered); err != nil {
				done <- fmt.Errorf("initialize plugin router: %w", err)
				return
			}

			// Load all discovered plugins with security checks
			var allPlugins []*rawPlugin

			for _, dp := range discovered {
				e.Logger.Info("Loading plugin", "path", dp.BinaryPath, "provider", dp.Name)

				// Load plugin with security checks
				provider, client, err := LoadProvider(dp.BinaryPath, e.config.AllowUnsignedPlugins)
				if err != nil {
					e.Logger.Warn("Failed to load plugin with security checks", "plugin", dp.Name, "error", err)
					scanErrors = append(scanErrors, fmt.Errorf("load %s: %w", dp.Name, err))
					continue
				}
				response, err := provider.Handshake(ctx, version.Current)
				if err != nil || response == nil || !response.Compatible {
					client.Kill()
					if err == nil && response != nil {
						err = fmt.Errorf("%s", response.Message)
					}
					if err == nil {
						err = fmt.Errorf("empty handshake response")
					}
					scanErrors = append(scanErrors, fmt.Errorf("%s: incompatible plugin handshake: %w", dp.Name, err))
					continue
				}
				manifest, err := engineplugin.LoadManifest(filepath.Dir(dp.BinaryPath))
				if err != nil {
					client.Kill()
					scanErrors = append(scanErrors, fmt.Errorf("%s: load manifest: %w", dp.Name, err))
					continue
				}
				negotiator := engineplugin.NewCapabilityNegotiator(dp.Name)
				negotiated, err := negotiator.NegotiateWithProvider(manifest.GetCapabilities(), provider, ctx)
				if err != nil || !negotiated.Successful {
					client.Kill()
					if err == nil {
						err = negotiated.Err()
					}
					scanErrors = append(scanErrors, fmt.Errorf("%s: capability negotiation: %w", dp.Name, err))
					continue
				}

				resolved, err := engineplugin.ResolveSettings(
					[]string{dp.ProviderName, dp.Name, manifest.Provider.Name, manifest.Name},
					manifest.Settings, engineplugin.UserSettings(), nil)
				if err != nil {
					client.Kill()
					scanErrors = append(scanErrors, fmt.Errorf("%s: %w", dp.Name, err))
					e.recordFailedScope(strings.ToLower(dp.Name), err)
					continue
				}

				// Ask the plugin to verify its own credentials before scanning, so a
				// missing login fails fast with the plugin's own guidance.
				if err := e.preflightPlugin(ctx, provider); err != nil {
					client.Kill()
					scanErrors = append(scanErrors, fmt.Errorf("%s: %w", dp.Name, err))
					e.recordFailedScope(strings.ToLower(dp.Name), err)
					continue
				}

				// Wrap provider with rate limiting
				pluginID := strings.ToLower(dp.Name) + "-" + filepath.Base(dp.BinaryPath)
				wrappedPlugin := &rawPlugin{
					provider:     provider,
					client:       client,
					providerName: strings.ToLower(dp.Name),
					pluginID:     pluginID,
					settings:     resolved.Config,
				}

				// Register with rate limiter after provider handshake to ensure handshake is allowed through rate limiter
				if e.RateLimitMgr != nil {
					e.RateLimitMgr.RegisterPlugin(strings.ToLower(dp.Name), pluginID)
				}

				allPlugins = append(allPlugins, wrappedPlugin)
				providersByName[strings.ToLower(dp.ProviderName)] = provider
			}

			if len(allPlugins) == 0 {
				done <- errors.Join(scanErrors...)
				return
			}

			e.Logger.Info("Loaded plugins", "count", len(allPlugins))

			// Defer cleanup of all loaded plugins
			defer func() {
				for _, plugin := range allPlugins {
					if plugin.client != nil {
						plugin.client.Kill()
					}
				}
			}()

			validRegions := make([]string, 0)
			for _, region := range strings.Split(e.config.Region, ",") {
				region = strings.TrimSpace(region)
				if region != "" {
					validRegions = append(validRegions, region)
				}
			}
			if len(validRegions) == 0 {
				validRegions = []string{""} // Let each plugin use its own default region.
			}
			succeededPlugins := 0
			for _, activeProvider := range allPlugins {
				pluginOK := false
				for _, region := range validRegions {
					if err := e.scanSingleRegion(ctx, activeProvider, region, ts, rings); err != nil {
						scanErrors = append(scanErrors, fmt.Errorf("%s: %w", activeProvider.Name(), err))
						e.Graph.Mu.Lock()
						e.Graph.Metadata.Partial = true
						e.Graph.Metadata.FailedScopes = append(e.Graph.Metadata.FailedScopes, graph.ScopeError{
							Scope: activeProvider.Name(),
							Error: err.Error(),
						})
						e.Graph.Mu.Unlock()
					} else {
						pluginOK = true
					}
				}
				if pluginOK {
					succeededPlugins++
				}
			}
			// If at least one plugin scanned cleanly, treat other unauthenticated/failed
			// plugins as partial warnings instead of aborting the whole scan.
			if succeededPlugins > 0 && len(scanErrors) > 0 {
				for _, se := range scanErrors {
					e.Logger.Warn("Skipped plugin during scan", "error", se)
				}
				scanErrors = nil
			}
		} // End if config.Time == ""

		// Phase 2: Heuristics Execution
		hEngine := heuristics.NewEngine()
		// Thread per-heuristic discovery callback from the daemon (if set).
		if e.OnNodeDiscovered != nil {
			hEngine.WithOnHeuristicDone(e.OnNodeDiscovered)
		}
		allHeuristics := heuristics.GetAll()
		for _, h := range allHeuristics {
			hEngine.Register(h)
		}

		// ScannerContext — provider-agnostic; cloud clients live in the plugin.
		scannerConfig := internalconfig.DefaultConfig()
		scannerConfig.Heuristics = e.config.Heuristics
		scannerConfig.RequiredTags = e.config.RequiredTags

		scannerContext := &heuristics.ScannerContext{
			Config:  scannerConfig,
			Pricing: e.Pricing,
		}

		if err := hEngine.Run(ctx, e.Graph, scannerContext); err != nil {
			e.Logger.Error("Deep Analysis failed", "error", err)
		}

		// Phase 3: Isomorphic Pattern Recognition
		matcher := pattern.NewMatcher(e.Logger)
		if err := matcher.Run(e.Graph); err != nil {
			e.Logger.Error("Pattern Recognition failed", "error", err)
		}

		// Phase 3.1: Cross-provider edge resolution
		if ug, ok := e.Graph.Store.(*graph.UniversalGraph); ok {
			ghostLinker := linker.NewLinker(ug)
			if err := ghostLinker.ScanGhostConnections(ctx); err != nil {
				e.Logger.Warn("Cross-provider edge resolution failed", "error", err)
			} else {
				e.Logger.Info("Cross-provider edge resolution complete")
			}
		} else {
			e.Logger.Warn("Cross-provider edge resolution skipped: underlying store is not UniversalGraph")
		}

		// Phase 3.2: Cross-Cloud Edge Detection via CRN Tags
		// Detect peer relationships by parsing cloudslash:peer tags on resources
		crossCloudDetector := NewCrossCloudEdgeDetector(e.Logger)
		if peerEdgeCount, err := crossCloudDetector.DetectCrossCloudEdges(e.Graph); err != nil {
			e.Logger.Warn("Cross-cloud edge detection failed", "error", err)
		} else if peerEdgeCount > 0 {
			e.Logger.Info("Cross-cloud edge detection complete", "edges_created", peerEdgeCount)
		}

		// Phase 3.5: Formal Verification (Reachability)
		// Demonstrate Proof Generation: Can Internet reach any Database?
		// 1. Find an internet gateway (canonical network/internet-gateway)
		// 2. Find a managed database (canonical database/instance)
		// 3. Verify
		e.Graph.Mu.RLock()
		var igwID, dbID string

		for n := range e.Graph.GetNodes() {
			provider := strings.ToLower(n.CRN.Provider)
			canonical := n.TypeStr()
			if c, ok := resource.CanonicalType(provider, n.TypeStr()); ok {
				canonical = c
			}
			isIGW := canonical == resource.InternetGateway
			isDB := canonical == resource.ManagedDatabase
			for _, tr := range n.Traits {
				switch strings.ToLower(tr) {
				case "trait:internet-gateway", "trait:gateway":
					isIGW = true
				case "trait:database":
					isDB = true
				}
			}
			if isIGW && igwID == "" {
				igwID = n.CRN.String()
			}
			if isDB && dbID == "" {
				dbID = n.CRN.String()
			}
			if igwID != "" && dbID != "" {
				break
			}
		}
		e.Graph.Mu.RUnlock()

		if igwID != "" && dbID != "" {
			e.Logger.Info("Formal Verification: Analyzing Reachability", "src", igwID, "dst", dbID)
			proof, err := verify.VerifyReachability(&verify.GraphAdapter{G: e.Graph}, igwID, dbID, 443)
			if err != nil {
				e.Logger.Warn("Verification failed", "error", err)
			} else {
				if proof.Reachable {
					e.Logger.Warn("SECURITY ALERT: Database is publicly reachable!", "trace", proof.Trace)
				} else {
					e.Logger.Info("Formal Proof: Database is Isolated", "trace", proof.Trace)
				}
			}
		}

		// Phase 4: s.a.u Autonomous Remediation
		// Live mutation requires a remote state backend (SAU_STATE_BUCKET /
		// SAU_STATE_KEY / SAU_LOCK_TABLE) and a backend module is compiled in
		// (default build: none; -tags awsbackend: S3 + DynamoDB).
		sauBucket := os.Getenv("SAU_STATE_BUCKET")
		sauKey := os.Getenv("SAU_STATE_KEY")
		sauLockTable := os.Getenv("SAU_LOCK_TABLE")

		// Review proposals do not access or mutate remote Terraform state. An
		// explicit repository opts into creating GitHub draft review artifacts.
		proposalRepo := strings.TrimSpace(os.Getenv("SAU_GITHUB_REPO"))
		proposalBase := strings.TrimSpace(os.Getenv("SAU_GITHUB_BASE_BRANCH"))
		if e.config.ExecutionProfile != ExecutionProfileHostedReadOnly && !e.config.ApplyFix && proposalRepo != "" {
			sauEngine := sau.NewEngine(e.Graph, nil, nil, e.Logger, true)
			sauEngine.DryRunRepo = proposalRepo
			sauEngine.DryRunBranch = proposalBase
			sauEngine.OnPolicyBlock = e.OnPolicyBlock
			results, err := sauEngine.Run(ctx, 80)
			if err != nil {
				e.Logger.Error("s.a.u: review proposal run failed", "error", err)
			} else {
				e.Logger.Info("s.a.u: review proposals complete", "attempted", results.Attempted,
					"proposals_created", results.Succeeded, "failed", results.Failed, "skipped_safety", results.Skipped)
			}
		}

		if e.config.ExecutionProfile != ExecutionProfileHostedReadOnly && e.config.ApplyFix && sauBucket != "" && sauLockTable != "" && len(providersByName) > 0 {
			cp, cpErr := NewSAUControlPlane(ctx, e.config.Region, sauLockTable)
			if cpErr != nil {
				e.Logger.Warn("s.a.u: remote state backend not available", "error", cpErr)
			} else {
				if sauKey == "" {
					sauKey = "terraform.tfstate"
				} // Default key

				e.Logger.Info("s.a.u: initializing remote state backend", "bucket", sauBucket, "lock_table", sauLockTable)

				tm := state.NewTransactionManager(cp.StateStore, cp.LockProvider, sauBucket, sauKey, e.config.Region)
				qm := &quarantine.QuarantineManager{
					PluginRegistry: &staticRegistry{providers: providersByName},
					Graph:          e.Graph,
				}

				sauEngine := sau.NewEngine(e.Graph, tm, qm, e.Logger, !e.config.ApplyFix)
				// Wire the AppendLedger callback injected by the daemon at engine construction.
				// OnPolicyBlock is set via WithOnPolicyBlock() before Run() is called.
				if e.OnPolicyBlock != nil {
					sauEngine.OnPolicyBlock = e.OnPolicyBlock
				}

				// Risk Threshold: 80? (High Risk)
				results, err := sauEngine.Run(ctx, 80)
				if err != nil {
					e.Logger.Error("s.a.u: Autonomous Run Failed", "error", err)
				} else {
					e.Logger.Info("s.a.u: Autonomous Run Complete",
						"attempted", results.Attempted,
						"succeeded", results.Succeeded,
						"failed", results.Failed,
						"skipped_safety", results.Skipped)
				}
			}
		}

		e.Graph.CloseAndWait()

		// Always evaluate active CEL policies (~/.cloudslash/policies/, installed packs, --rules).
		if err := runPolicyEngine(ctx, e.config.RulesFile, e.Graph); err != nil {
			e.Logger.Error("Policy Engine failed", "error", err)
		}

		// Presentation is handled by the interactive TUI and Horizon web UI.

		if e.config.SlackWebhook != "" && e.config.Headless {
			e.Logger.Info("Transmitting Cost Report to Slack")
			client := notifier.NewSlackClient(e.config.SlackWebhook, e.config.SlackChannel)
			client.SendMessage("CloudSlash scan complete. Open the Web UI for the live infrastructure graph.")
		}

		var slackClient *notifier.SlackClient
		if e.config.SlackWebhook != "" {
			slackClient = notifier.NewSlackClient(e.config.SlackWebhook, e.config.SlackChannel)
		}
		performSignalAnalysis(e.Graph, slackClient, e.History)

		e.Graph.Mu.RLock()
		if e.Graph.Metadata.Partial {
			e.Logger.Warn("Partial Graph Results: Graph incomplete due to API errors")
			for _, failure := range e.Graph.Metadata.FailedScopes {
				e.Logger.Warn("Graph Scope Failed", "scope", failure.Scope, "error", failure.Error)
			}
		}
		e.Graph.Mu.RUnlock()

		if e.s3Target != "" {
			if err := e.UploadArtifacts(context.Background()); err != nil {
				e.Logger.Error("Failed to persist artifacts to S3", "target", e.s3Target, "error", err)
			} else {
				e.Logger.Info("Artifacts successfully uploaded to S3", "target", e.s3Target)
			}
		}
		if len(scanErrors) > 0 {
			done <- errors.Join(scanErrors...)
		} else if err := ctx.Err(); err != nil {
			done <- err
		}
	}()

	return done
}

type staticRegistry struct {
	providers map[string]shared.Provider
}

func (s *staticRegistry) Get(name string) (interface{}, error) {
	provider, ok := s.providers[strings.ToLower(name)]
	if !ok {
		return nil, fmt.Errorf("no plugin loaded for provider %q", name)
	}
	return provider, nil
}

// scanSingleRegion scans a single region with retry logic and processes the results
func (e *Engine) scanSingleRegion(ctx context.Context, provider *rawPlugin, region string, ts *temporal.BadgerStore, rings []*ring.RingBuffer) error {
	// Get provider name for logging
	providerName := provider.providerName

	retryConfig := RetryFromParallelConfig(e.config.Parallel)

	result := retryWithBackoff(
		ctx,
		providerName,
		region,
		func() error {
			return e.scanSingleRegionInternal(ctx, provider, region, ts, rings)
		},
		e.Logger,
		retryConfig,
	)

	if result.Error != nil {
		return result.Error
	}

	return nil
}

// scanSingleRegionInternal contains the actual scan logic (without retry wrapper)
func (e *Engine) scanSingleRegionInternal(ctx context.Context, provider *rawPlugin, region string, ts *temporal.BadgerStore, rings []*ring.RingBuffer) error {
	// Wait for rate limiter before scanning
	if err := e.RateLimitMgr.WaitPlugin(ctx, provider.providerName, provider.pluginID); err != nil {
		return err
	}

	e.Logger.Info("Scanning via Plugin", "region", region)

	// Settings are the plugin's own, resolved from its manifest and the user's
	// --set values. Core never interprets them.
	scanConfig := make(map[string]string, len(provider.settings)+1)
	for k, v := range provider.settings {
		scanConfig[k] = v
	}
	scanConfig["region"] = region

	stream, err := provider.Scan(ctx, scanConfig)
	if err != nil {
		return fmt.Errorf("plugin scan failed: %w", err)
	}

	var nodesToSave []*graph.Node
	var edgesToSave []*graph.WeightedEdge

	// Consume stream
	for {
		resp, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			e.Logger.Error("Stream receive error", "error", err)
			return fmt.Errorf("plugin stream: %w", err)
		}

		// Add Nodes
		for _, pNode := range resp.Nodes {
			var props map[string]interface{}
			if len(pNode.Properties) > 0 {
				if err := json.Unmarshal(pNode.Properties, &props); err != nil {
					e.Logger.Warn("Failed to unmarshal node properties", "crn", pNode.Crn, "error", err)
					props = make(map[string]interface{})
				}
			} else {
				props = make(map[string]interface{})
			}

			id, err := crn.Parse(pNode.Crn)
			if err != nil {
				return fmt.Errorf("invalid resource CRN from plugin %s: %w", provider.providerName, err)
			}

			node := &graph.Node{
				CRN:        id,
				Properties: props,
				Traits:     extractTraitsFromProps(props),
			}

			// Preserve explicit node cost; fall back to cost_monthly for older script runtimes.
			node.Cost = pNode.Cost
			if node.Cost == 0 {
				if v, ok := props["cost_monthly"].(float64); ok && v > 0 {
					node.Cost = v
				}
			}

			// Let's use internal method if available, or just replicate AddNode logic safely
			e.Graph.Mu.Lock()
			gid := e.Graph.Store.AddNode(node)
			e.Graph.Mu.Unlock()

			// Queue for persistence
			node.ValidFrom = time.Now().Unix()
			node.ValidTo = 9223372036854775807
			nodesToSave = append(nodesToSave, node)

			shardIdx := gid % 64
			if shardIdx < 0 {
				shardIdx = -shardIdx
			}
			rings[shardIdx].OfferSpin(node)

			// Fire per-node callback for daemon viewer streaming.
			if e.OnNodeScanned != nil {
				rType := node.CRN.Service
				rRegion := node.CRN.Region
				e.OnNodeScanned(node.IDStr(), rType, rRegion)
			}
		}

		// Add Edges
		for _, pEdge := range resp.Edges {
			src, err := crn.Parse(pEdge.SourceCrn)
			if err != nil {
				return fmt.Errorf("invalid relationship source CRN from plugin %s: %w", provider.providerName, err)
			}
			dst, err := crn.Parse(pEdge.TargetCrn)
			if err != nil {
				return fmt.Errorf("invalid relationship target CRN from plugin %s: %w", provider.providerName, err)
			}

			etype := graph.EdgeType(pEdge.Relation)
			if etype == "" {
				etype = graph.EdgeTypeUnknown
			}

			e.Graph.AddTypedEdge(src, dst, etype, 1)

			// Create WeightedEdge for persistence
			e.Graph.Mu.RLock()
			sid, ok1 := e.Graph.Store.GetNodeID(src)
			tid, ok2 := e.Graph.Store.GetNodeID(dst)
			var sNode, tNode *graph.Node
			if ok1 {
				sNode = e.Graph.Store.GetNode(sid)
			}
			if ok2 {
				tNode = e.Graph.Store.GetNode(tid)
			}
			e.Graph.Mu.RUnlock()

			if ok1 && ok2 && sNode != nil && tNode != nil {
				we := &graph.WeightedEdge{
					F:         sNode,
					T:         tNode,
					W:         1.0,
					Type:      etype,
					ValidFrom: time.Now().Unix(),
					ValidTo:   9223372036854775807,
				}
				edgesToSave = append(edgesToSave, we)
			}
		}

		// Apply ALL provider-side findings (both waste and security/compliance findings).
		for _, f := range resp.Findings {
			if f == nil || strings.TrimSpace(f.Crn) == "" {
				continue
			}
			fcrn, err := crn.Parse(f.Crn)
			if err != nil {
				return fmt.Errorf("invalid finding CRN from plugin %s: %w", provider.providerName, err)
			}
			applyPluginFinding(e.Graph, fcrn, f)
		}
	} // End Stream loop

	if ts != nil {
		for _, n := range nodesToSave {
			if err := ts.SaveNode(n); err != nil {
				e.Logger.Error("Failed to persist node", "crn", n.CRN, "error", err)
			}
		}
		for _, edge := range edgesToSave {
			if err := ts.SaveEdge(edge); err != nil {
				e.Logger.Error("Failed to persist edge", "error", err)
			}
		}
		e.Logger.Info("Persisted Graph to Temporal Store", "nodes", len(nodesToSave), "edges", len(edgesToSave))
	}

	return nil
}

// extractTraitsFromProps pulls string slice traits emitted by plugins under
// either "Traits" or "traits" so Core heuristics, CEL policies, and TUI views
// can inspect node.Traits directly.
func extractTraitsFromProps(props map[string]interface{}) []string {
	if props == nil {
		return nil
	}
	raw, ok := props["Traits"]
	if !ok {
		raw, ok = props["traits"]
	}
	if !ok || raw == nil {
		return nil
	}
	var out []string
	switch v := raw.(type) {
	case []string:
		out = append(out, v...)
	case []interface{}:
		for _, item := range v {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

// applyPluginFinding records both waste and security/hygiene findings emitted by
// a provider plugin directly onto the graph node under a write lock.
func applyPluginFinding(g *graph.Graph, fcrn crn.CRN, f *pb.Finding) {
	if g == nil || f == nil {
		return
	}
	g.Mu.Lock()
	defer g.Mu.Unlock()

	idx, ok := g.Store.GetNodeID(fcrn)
	if !ok {
		return
	}
	n := g.Store.GetNode(idx)
	if n == nil {
		return
	}
	if n.Properties == nil {
		n.Properties = make(map[string]interface{})
	}

	risk := int(f.RiskScore)
	if risk > n.RiskScore {
		n.RiskScore = risk
	}
	if f.IsWaste {
		n.IsWaste = true
		n.Properties["is_waste"] = true
	} else {
		n.Properties["security_finding"] = true
	}
	n.Properties["has_finding"] = true

	reason := strings.TrimSpace(f.Reason)
	if reason != "" {
		if n.WasteReason == "" {
			n.WasteReason = reason
		} else if !strings.Contains(n.WasteReason, reason) {
			n.WasteReason += " | " + reason
		}
		n.Properties["reason"] = n.WasteReason
		n.Properties["Reason"] = n.WasteReason
	}

	if act := strings.TrimSpace(f.SuggestedAction); act != "" {
		if existing, _ := n.Properties["suggested_action"].(string); existing == "" || act == "delete" || act == "terminate" {
			n.Properties["suggested_action"] = act
		}
	}
	if f.ProjectedSavingsUsd > 0 {
		prev, _ := n.Properties["projected_savings_usd"].(float64)
		if f.ProjectedSavingsUsd > prev {
			n.Properties["projected_savings_usd"] = f.ProjectedSavingsUsd
		}
		if n.Cost == 0 {
			n.Cost = f.ProjectedSavingsUsd
		}
	}

	entry := map[string]interface{}{
		"reason":                reason,
		"risk_score":            risk,
		"is_waste":              f.IsWaste,
		"suggested_action":      f.SuggestedAction,
		"projected_savings_usd": f.ProjectedSavingsUsd,
	}
	var list []interface{}
	if existing, ok := n.Properties["findings"].([]interface{}); ok {
		list = existing
	}
	list = append(list, entry)
	n.Properties["findings"] = list
}

// recordFailedScope marks a plugin as skipped so the scan reports a partial
// result instead of silently dropping it.
func (e *Engine) recordFailedScope(scope string, err error) {
	e.Graph.Mu.Lock()
	defer e.Graph.Mu.Unlock()
	e.Graph.Metadata.Partial = true
	e.Graph.Metadata.FailedScopes = append(e.Graph.Metadata.FailedScopes, graph.ScopeError{Scope: scope, Error: err.Error()})
}

// preflightTimeout bounds the plugin's credential self-check.
const preflightTimeout = 20 * time.Second

// preflightPlugin runs the plugin's PreflightCheck. A plugin that does not
// implement it (gRPC Unimplemented) is assumed ready; credential errors then
// surface when the scan runs.
func (e *Engine) preflightPlugin(ctx context.Context, provider shared.Provider) error {
	pctx, cancel := context.WithTimeout(ctx, preflightTimeout)
	defer cancel()
	resp, err := provider.PreflightCheck(pctx)
	if err != nil {
		if status.Code(err) == codes.Unimplemented {
			return nil
		}
		return fmt.Errorf("preflight: %w", err)
	}
	if resp != nil && !resp.Ok {
		msg := strings.TrimSpace(resp.Error)
		if msg == "" {
			msg = "plugin reported it is not ready"
		}
		return fmt.Errorf("preflight failed: %s", msg)
	}
	return nil
}

// ApplyPolicies evaluates the active CEL policies (the --rules file, installed
// packs and ~/.cloudslash/policies) against a graph that did not come from a
// live scan, such as one built from a Terraform plan.
func ApplyPolicies(ctx context.Context, rulesFile string, g *graph.Graph) error {
	return runPolicyEngine(ctx, rulesFile, g)
}
