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
)

const (
	HoursPerMonth   = 730.0
	DefaultNATPrice = 0.045
	DefaultEIPPrice = 0.005
	DefaultCacheTTL = 15 * 24 * time.Hour
)

type PriceRecord struct {
	Price     float64 `json:"price"`
	Timestamp int64   `json:"timestamp"`
}

// PriceFetcher supplies live per-resource unit prices. The core uses a no-op
// fallback (live pricing unavailable); a provider plugin injects a real fetcher
// backed by its cloud pricing API.
type PriceFetcher interface {
	FetchEBSPrice(ctx context.Context, region, volumeType string) (float64, error)
	FetchEC2Price(ctx context.Context, region, instanceType string) (float64, error)
	FetchNATPrice(ctx context.Context, region string) (float64, error)
}

// nopFetcher is the default fetcher. Without a plugin-provided implementation,
// live pricing fails and callers rely on cached values or documented defaults.
type nopFetcher struct{}

func (nopFetcher) FetchEBSPrice(context.Context, string, string) (float64, error) {
	return 0, fmt.Errorf("no pricing provider available")
}

func (nopFetcher) FetchEC2Price(context.Context, string, string) (float64, error) {
	return 0, fmt.Errorf("no pricing provider available")
}

func (nopFetcher) FetchNATPrice(context.Context, string) (float64, error) {
	return 0, fmt.Errorf("no pricing provider available")
}

// Client estimates monthly resource costs. The core client is cloud-agnostic:
// it caches results and delegates live lookups to a PriceFetcher (default no-op).
type Client struct {
	logger         *slog.Logger
	fetcher        PriceFetcher
	cache          map[string]PriceRecord
	mu             sync.RWMutex
	cachePath      string
	ttl            time.Duration
	discountFactor float64
}

// NewClient initializes the pricing client. The core client is cloud-agnostic;
// live pricing is supplied by a plugin-provided fetcher.
func NewClient(ctx context.Context, logger *slog.Logger, cacheDir string, manualDiscountRate float64) (*Client, error) {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}

	if cacheDir == "" {
		cacheDir = os.TempDir()
	}
	os.MkdirAll(cacheDir, 0755)

	cal := NewCalibrator(logger, cacheDir, manualDiscountRate)
	factor := cal.GetDiscountFactor(ctx)

	c := &Client{
		logger:         logger,
		fetcher:        nopFetcher{},
		cache:          make(map[string]PriceRecord),
		cachePath:      filepath.Join(cacheDir, "pricing.json"),
		ttl:            DefaultCacheTTL, // 15 Days
		discountFactor: factor,
	}

	c.loadCache()
	return c, nil
}

func (c *Client) loadCache() {
	data, err := os.ReadFile(c.cachePath)
	if err == nil {
		json.Unmarshal(data, &c.cache)
	}
}

func (c *Client) saveCache() {
	data, err := json.MarshalIndent(c.cache, "", "  ")
	if err == nil {
		os.WriteFile(c.cachePath, data, 0644)
	}
}

// GetEBSPrice estimates EBS monthly cost.
func (c *Client) GetEBSPrice(ctx context.Context, region, volumeType string, sizeGB int) (float64, error) {
	cacheKey := fmt.Sprintf("ebs-%s-%s", region, volumeType)

	c.mu.RLock()
	record, ok := c.cache[cacheKey]
	c.mu.RUnlock()

	valid := ok && time.Since(time.Unix(record.Timestamp, 0)) < c.ttl

	if !valid {
		price, err := c.fetcher.FetchEBSPrice(ctx, region, volumeType)
		if err != nil {
			return 0, err
		}

		c.mu.Lock()
		c.cache[cacheKey] = PriceRecord{Price: price, Timestamp: time.Now().Unix()}
		c.saveCache()
		c.mu.Unlock()

		return price * float64(sizeGB), nil
	}

	return record.Price * float64(sizeGB), nil
}

// GetEC2InstancePrice estimates EC2 monthly cost.
func (c *Client) GetEC2InstancePrice(ctx context.Context, region, instanceType string) (float64, error) {
	cacheKey := fmt.Sprintf("ec2-%s-%s", region, instanceType)

	c.mu.RLock()
	record, ok := c.cache[cacheKey]
	c.mu.RUnlock()

	valid := ok && time.Since(time.Unix(record.Timestamp, 0)) < c.ttl

	if !valid {
		price, err := c.fetcher.FetchEC2Price(ctx, region, instanceType)
		if err != nil {
			return 0, err
		}
		c.mu.Lock()
		c.cache[cacheKey] = PriceRecord{Price: price, Timestamp: time.Now().Unix()}
		c.saveCache()
		c.mu.Unlock()

		return price * HoursPerMonth * c.discountFactor, nil
	}

	return record.Price * HoursPerMonth * c.discountFactor, nil // Assumes 730h/month.
}

// GetNATGatewayPrice estimates NAT Gateway monthly cost.
func (c *Client) GetNATGatewayPrice(ctx context.Context, region string) (float64, error) {
	cacheKey := fmt.Sprintf("nat-%s", region)

	c.mu.RLock()
	record, ok := c.cache[cacheKey]
	c.mu.RUnlock()

	valid := ok && time.Since(time.Unix(record.Timestamp, 0)) < c.ttl

	if !valid {
		tCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()

		price, err := c.fetcher.FetchNATPrice(tCtx, region)
		if err != nil {
			// Default timeout fallback.
			return DefaultNATPrice * HoursPerMonth, nil
		}
		c.mu.Lock()
		c.cache[cacheKey] = PriceRecord{Price: price, Timestamp: time.Now().Unix()}
		c.saveCache()
		c.mu.Unlock()
		return price * HoursPerMonth, nil
	}

	return record.Price * HoursPerMonth, nil
}

// GetEIPPrice estimates unattached EIP monthly cost.
func (c *Client) GetEIPPrice(ctx context.Context, region string) (float64, error) {
	return DefaultEIPPrice * HoursPerMonth, nil
}
