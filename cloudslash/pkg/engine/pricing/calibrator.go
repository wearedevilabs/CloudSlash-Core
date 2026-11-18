// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package pricing

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph/temporal"
)

type PricingDelta struct {
	MonthlyDelta float64
	Details      []string
}

type DiscountCache struct {
	Factor    float64 `json:"factor"`
	Timestamp int64   `json:"timestamp"`
}

// Calibrator manages cost estimation tuning.
// The core calibrator no longer reaches a cloud billing API directly; a
// plugin-provided calibration can be surfaced via SetManualOverride.
type Calibrator struct {
	mu             sync.RWMutex
	logger         *slog.Logger
	cachePath      string
	manualOverride float64
}

func NewCalibrator(logger *slog.Logger, cacheDir string, override float64) *Calibrator {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if cacheDir == "" {
		cacheDir = os.TempDir()
	}
	path := filepath.Join(cacheDir, "discounts.json")
	return &Calibrator{
		logger:         logger,
		cachePath:      path,
		manualOverride: override,
	}
}

// SetManualOverride hot-swaps the EDP discount factor at runtime.
// factor is a multiplier: 0.85 = 15% discount. Called by the config reload path.
func (c *Calibrator) SetManualOverride(factor float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.manualOverride = factor
}

// GetDiscountFactor retrieves the calibration factor.
func (c *Calibrator) GetDiscountFactor(_ context.Context) float64 {
	// Check manual override first — hot-swappable via API.
	c.mu.RLock()
	override := c.manualOverride
	c.mu.RUnlock()
	if override > 0 {
		return override
	}
	// Check cache.
	if factor, ok := c.loadCache(); ok {
		return factor
	}

	// No plugin-provided calibration — fail-open to standard list prices.
	return 1.0
}

func (c *Calibrator) loadCache() (float64, bool) {
	data, err := os.ReadFile(c.cachePath)
	if err != nil {
		return 1.0, false
	}

	var cache DiscountCache
	if err := json.Unmarshal(data, &cache); err != nil {
		return 1.0, false
	}

	// Check TTL (24h).
	if time.Since(time.Unix(cache.Timestamp, 0)) > 24*time.Hour {
		return 1.0, false
	}

	return cache.Factor, true
}

// CalculatePricing computes the financial impact of the overlay simulation.
func (c *Calibrator) CalculatePricing(ctx context.Context, g *graph.Graph) (PricingDelta, error) {
	// 1. Access Overlay Graph
	overlay, ok := g.Store.(*temporal.OverlayGraph)
	if !ok {
		return PricingDelta{}, nil
	}

	// 2. Get Mutations
	updated, deletedIDs := overlay.GetMutations()

	var delta float64
	var details []string

	// 3. Process Deletions (Savings)
	for _, id := range deletedIDs {
		original := overlay.Base.GetNode(id)
		if original != nil {
			savings := original.Cost
			if savings > 0 {
				delta -= savings
				details = append(details, fmt.Sprintf("Saved: %s (-$%.2f)", original.CRN, savings))
			}
		}
	}

	// 4. Process Additions/Updates (Costs)
	for _, node := range updated {
		price := c.GetPrice(ctx, node)

		if _, ok := overlay.Base.GetNodeID(node.CRN); ok {
			oldNode := overlay.Base.GetNodeByCRN(node.CRN)
			if oldNode != nil {
				delta -= oldNode.Cost
			}
		}

		delta += price
		if price > 0 {
			details = append(details, fmt.Sprintf("Added/Mod: %s (+$%.2f)", node.CRN, price))
		}

		node.Cost = price
	}

	return PricingDelta{
		MonthlyDelta: delta,
		Details:      details,
	}, nil
}

// GetPrice estimates the monthly cost of a node using a simple heuristic.
func (c *Calibrator) GetPrice(ctx context.Context, n *graph.Node) float64 {
	if n.CRN.Service == "ebs" {
		if size, ok := n.Properties["size"].(float64); ok {
			return size * 0.10
		}
		if size, ok := n.Properties["size"].(int); ok {
			return float64(size) * 0.10
		}
	}
	if n.CRN.Service == "rds" {
		return 500.00 // Placeholder
	}
	return 0.0
}
