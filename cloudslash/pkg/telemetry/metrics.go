// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package telemetry owns CloudSlash observability primitives: OpenTelemetry
// tracing setup (Init) and the core metric instruments used by the CLI and TUI.
package telemetry

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
)

// Core metric instruments. They are no-ops unless a meter provider is
// configured (OTEL_EXPORTER_OTLP_ENDPOINT / --otel-endpoint), mirroring how
// tracing degrades gracefully without an exporter.
var (
	ScansTotal           metric.Int64Counter // infrastructure scans completed
	WasteNodesFound      metric.Int64Counter // waste nodes flagged across scans
	PlansGenerated       metric.Int64Counter // remediation plans created
	RemediationsExecuted metric.Int64Counter // individual plan actions executed
	RemediationsFailed   metric.Int64Counter // individual plan actions failed/skipped
)

// InitMetrics registers the core counters on the global meter provider.
// It is safe to call multiple times; later calls re-register harmlessly.
func InitMetrics() error {
	meter := otel.Meter("github.com/DrSkyle/cloudslash")

	var err error
	if ScansTotal, err = meter.Int64Counter(
		"cloudslash.scans.total",
		metric.WithDescription("Number of infrastructure scans completed"),
	); err != nil {
		return err
	}
	if WasteNodesFound, err = meter.Int64Counter(
		"cloudslash.waste.nodes.found",
		metric.WithDescription("Waste nodes flagged during scans"),
	); err != nil {
		return err
	}
	if PlansGenerated, err = meter.Int64Counter(
		"cloudslash.plans.generated",
		metric.WithDescription("Remediation plans generated or fetched"),
	); err != nil {
		return err
	}
	if RemediationsExecuted, err = meter.Int64Counter(
		"cloudslash.remediations.executed",
		metric.WithDescription("Plan actions executed successfully"),
	); err != nil {
		return err
	}
	if RemediationsFailed, err = meter.Int64Counter(
		"cloudslash.remediations.failed",
		metric.WithDescription("Plan actions that failed or were skipped"),
	); err != nil {
		return err
	}
	return nil
}

// count increments a counter if it is initialized. Safe on nil instruments.
func count(c metric.Int64Counter, n int64) {
	if c != nil {
		c.Add(context.Background(), n)
	}
}

// CountScan records a completed scan and the number of waste nodes found.
func CountScan(wasteNodes int64) {
	count(ScansTotal, 1)
	count(WasteNodesFound, wasteNodes)
}

// CountPlan records a remediation plan being generated or fetched.
func CountPlan() { count(PlansGenerated, 1) }

// CountRemediation records one executed plan action outcome.
func CountRemediation(success bool) {
	if success {
		count(RemediationsExecuted, 1)
		return
	}
	count(RemediationsFailed, 1)
}
