// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package engine

import (
	"log/slog"
	"strings"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// CrossCloudEdgeDetector scans the graph for cloudslash:peer tags and creates
// explicit peer edges between resources across cloud providers.
type CrossCloudEdgeDetector struct {
	Logger *slog.Logger
}

// NewCrossCloudEdgeDetector creates a new detector with the given logger.
func NewCrossCloudEdgeDetector(logger *slog.Logger) *CrossCloudEdgeDetector {
	return &CrossCloudEdgeDetector{
		Logger: logger,
	}
}

// DetectCrossCloudEdges scans all nodes for cloudslash:peer tags and creates
// peer relationships to the referenced CRNs.
//
// Returns the number of edges created and any errors encountered.
func (d *CrossCloudEdgeDetector) DetectCrossCloudEdges(g *graph.Graph) (int, error) {
	if d.Logger == nil {
		d.Logger = slog.Default()
	}

	edgeCount := 0
	peerTagKey := "cloudslash:peer"

	g.Mu.RLock()
	nodes := g.GetNodes()
	g.Mu.RUnlock()

	for node := range nodes {
		// Check if node has peer tag in properties
		if node.Properties == nil {
			continue
		}

		peerTagValue, hasPeerTag := getPeerTagValue(node.Properties, peerTagKey)
		if !hasPeerTag || peerTagValue == "" {
			continue
		}

		// Parse the peer CRN from the tag value
		peerCRN, err := crn.Parse(peerTagValue)
		if err != nil {
			d.Logger.Warn("Invalid peer CRN in cloudslash:peer tag",
				"source_crn", node.CRN.String(),
				"peer_value", peerTagValue,
				"error", err)
			continue
		}

		// Check if the peer node exists in the graph
		g.Mu.RLock()
		_, peerExists := g.Store.GetNodeID(peerCRN)
		g.Mu.RUnlock()

		if !peerExists {
			d.Logger.Debug("Peer resource not found in scan, skipping edge",
				"source_crn", node.CRN.String(),
				"peer_crn", peerCRN.String())
			continue
		}

		// Add the peer edge
		if err := g.AddTypedEdge(node.CRN, peerCRN, graph.EdgeTypePeer, 1); err != nil {
			d.Logger.Warn("Failed to add peer edge",
				"source_crn", node.CRN.String(),
				"peer_crn", peerCRN.String(),
				"error", err)
			continue
		}

		d.Logger.Info("Created cross-cloud peer edge",
			"source_crn", node.CRN.String(),
			"peer_crn", peerCRN.String())
		edgeCount++
	}

	if edgeCount > 0 {
		d.Logger.Info("Cross-cloud edge detection complete",
			"edges_created", edgeCount)
	}

	return edgeCount, nil
}

// getPeerTagValue extracts the peer tag value from node properties.
// It checks for the tag key in various common locations.
func getPeerTagValue(props map[string]interface{}, key string) (string, bool) {
	// Direct property lookup
	if val, ok := props[key]; ok {
		if strVal, ok := val.(string); ok {
			return strVal, true
		}
	}

	// Check Tags nested structure (common for AWS and other providers)
	if tagsVal, ok := props["Tags"]; ok {
		if tags, ok := tagsVal.(map[string]interface{}); ok {
			if val, ok := tags[key]; ok {
				if strVal, ok := val.(string); ok {
					return strVal, true
				}
			}
		}
	}

	// Check Labels nested structure (common for k8s and GCP)
	if labelsVal, ok := props["Labels"]; ok {
		if labels, ok := labelsVal.(map[string]interface{}); ok {
			if val, ok := labels[key]; ok {
				if strVal, ok := val.(string); ok {
					return strVal, true
				}
			}
		}
	}

	// Check for snake_case variant (some providers use snake_case)
	snakeKey := strings.ReplaceAll(key, ":", "_")
	if val, ok := props[snakeKey]; ok {
		if strVal, ok := val.(string); ok {
			return strVal, true
		}
	}

	return "", false
}
