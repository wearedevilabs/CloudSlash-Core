// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package telemetry

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// Span names for different operations
const (
	SpanScanStart       = "scan.start"
	SpanScanEnd         = "scan.end"
	SpanSagaExecute     = "saga.execute"
	SpanPolicyEvaluate  = "policy.evaluate"
	SpanGraphOperation  = "graph.operation"
	SpanPluginExecute   = "plugin.execute"
	SpanRemediationExec = "remediation.execute"
)

// StartSpan creates a new span with common attributes
func StartSpan(ctx context.Context, tracerName, spanName string, attrs ...attribute.KeyValue) (context.Context, trace.Span) {
	tracer := Tracer(tracerName)
	ctx, span := tracer.Start(ctx, spanName)
	if len(attrs) > 0 {
		span.SetAttributes(attrs...)
	}
	return ctx, span
}

// RecordError records an error in the span and marks it as failed
func RecordError(span trace.Span, err error) {
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	}
}

// Common attributes
const (
	AttrPhase     = "phase"
	AttrPlanID    = "plan_id"
	AttrResource  = "resource_id"
	AttrProvider  = "provider"
	AttrRegion    = "region"
	AttrService   = "service"
	AttrError     = "error"
	AttrDuration  = "duration_ms"
	AttrComponent = "component"
)

// Attribute helpers
func Phase(phase string) attribute.KeyValue {
	return attribute.String(AttrPhase, phase)
}

func PlanID(id string) attribute.KeyValue {
	return attribute.String(AttrPlanID, id)
}

func ResourceID(id string) attribute.KeyValue {
	return attribute.String(AttrResource, id)
}

func Provider(provider string) attribute.KeyValue {
	return attribute.String(AttrProvider, provider)
}

func Region(region string) attribute.KeyValue {
	return attribute.String(AttrRegion, region)
}

func Service(service string) attribute.KeyValue {
	return attribute.String(AttrService, service)
}

func ErrorAttr(err error) attribute.KeyValue {
	if err != nil {
		return attribute.String(AttrError, err.Error())
	}
	return attribute.String(AttrError, "")
}

func Duration(ms float64) attribute.KeyValue {
	return attribute.Float64(AttrDuration, ms)
}

func Component(component string) attribute.KeyValue {
	return attribute.String(AttrComponent, component)
}
