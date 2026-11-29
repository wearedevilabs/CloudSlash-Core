// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package engine

import (
	"context"
	"encoding/json"
	"fmt"

	internalconfig "github.com/DrSkyle/cloudslash/v2/pkg/config"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/heuristics"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/notifier"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

func runMockMode(ctx context.Context, e *Engine) {
	if e.config.Headless {
		fmt.Println("[mock] Seeding demo graph with 10,000 nodes...")
	}
	graph.GenerateChaosGraph(e.Graph, 10_000)
	if e.config.Headless {
		fmt.Println("[mock] Demo graph ready. Running heuristics...")
	}

	// Register heuristics — only the cloud-agnostic heuristics live in the core;
	// provider-specific heuristics run inside the provider plugins.
	heuristicEngine := heuristics.NewEngine()
	if e.OnNodeDiscovered != nil {
		heuristicEngine.WithOnHeuristicDone(e.OnNodeDiscovered)
	}
	for _, h := range heuristics.GetAll() {
		heuristicEngine.Register(h)
	}

	if err := heuristicEngine.Run(ctx, e.Graph, &heuristics.ScannerContext{Config: internalconfig.DefaultConfig()}); err != nil {
		e.Logger.Warn("Heuristic run failed", "error", err)
	}

	// Policy engine.
	if e.config.RulesFile != "" {
		e.Logger.Info("Initializing Policy Engine", "rules_file", e.config.RulesFile)
		if err := runPolicyEngine(ctx, e.config.RulesFile, e.Graph); err != nil {
			e.Logger.Error("Policy Engine failed", "error", err)
		}
	}

	// Finalize graph.
	e.Graph.CloseAndWait()

	// Broadcast the full graph payload to any registered receiver (e.g. daemon WebSocket).
	e.Graph.Mu.RLock()
	var rawNodes []map[string]interface{}
	for node := range e.Graph.Store.GetAllNodes() {
		providerType := ""
		if p, ok := node.Properties["provider"].(string); ok {
			providerType = p
		}
		region := ""
		if r, ok := node.Properties["region"].(string); ok {
			region = r
		}
		rawNodes = append(rawNodes, map[string]interface{}{
			"id":            node.CRN.String(),
			"name":          node.IDStr(),
			"region":        region,
			"service":       node.TypeStr(),
			"cost":          node.Cost,
			"risk":          node.Properties["risk_reason"],
			"status":        node.Phase,
			"provider_type": providerType,
			"volume_gb":     node.Mass,
			"reason":        node.Properties["risk_reason"],
			// Verdict-classification fields — read by TUI to assign BLOCK/DELETE/RISK/ANCHOR/FLAG
			"data_classification": node.Properties["data_classification"],
			"is_waste":            node.Properties["is_waste"],
			"State":               node.Properties["State"],
			"api_error_rate":      node.Properties["api_error_rate"],
			"size_gb":             node.Properties["size_gb"],
			"tf_address":          node.Properties["tf_address"],
			"lifecycle":           node.Properties["lifecycle"],
			"breadcrumb_cidr":     node.Properties["breadcrumb_cidr"],
			"git_blame_author":    node.Properties["git_blame_author"],
			"git_blame_commit":    node.Properties["git_blame_commit"],
			"git_blame_message":   node.Properties["git_blame_message"],
			"compliance":          node.Properties["compliance"],
			"k8s_host":            node.Properties["k8s_host"],
			"resource_type":       node.Properties["resource_type"],
		})
	}
	e.Graph.Mu.RUnlock()

	payload, _ := json.Marshal(map[string]interface{}{
		"nodes": rawNodes,
		"edges": []interface{}{},
	})
	// Broadcast full graph state to all connected UIs.
	// The daemon injects OnGraphReady at startup so pkg/engine never imports pkg/daemon.
	if e.OnGraphReady != nil {
		e.OnGraphReady(payload)
	}

	if e.config.Headless {
		fmt.Printf("[mock] Done. %d nodes ready.\n", len(rawNodes))
	}

	// Slack notification (headless CI mode).
	var slackClient *notifier.SlackClient
	if e.config.SlackWebhook != "" && e.config.Headless {
		slackClient = notifier.NewSlackClient(e.config.SlackWebhook, e.config.SlackChannel)
		// Slack payload is now a simple text summary — no more report package dependency.
		slackClient.SendMessage(fmt.Sprintf("CloudSlash mock scan complete: %d nodes.", len(rawNodes)))
	}
	performSignalAnalysis(e.Graph, slackClient, e.History)
}
