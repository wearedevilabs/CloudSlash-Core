// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package policy

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"sync/atomic"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/ext"

	"github.com/DrSkyle/cloudslash/v2/pkg/telemetry"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"reflect"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/resource"
)

// DynamicRule represents a user-defined CEL policy rule.
// Accepts both engine JSON/YAML keys (condition, action, enforcement_mode, message)
// and CLI policy YAML keys (expression, enforcement, severity, description, providers).
type DynamicRule struct {
	ID              string   `json:"id" yaml:"id"`
	Condition       string   `json:"condition" yaml:"condition"`                                     // CEL expression
	Expression      string   `json:"expression,omitempty" yaml:"expression,omitempty"`               // Alias for condition
	Action          string   `json:"action" yaml:"action"`                                           // "block", "warn", "audit", "approve"
	Enforcement     string   `json:"enforcement,omitempty" yaml:"enforcement,omitempty"`             // Alias for action ("block", "warn", "audit")
	Severity        string   `json:"severity,omitempty" yaml:"severity,omitempty"`                   // "critical", "warning", "info"
	Priority        int      `json:"priority" yaml:"priority"`                                       // Higher wins
	TargetKinds     []string `json:"target_kinds" yaml:"target_kinds"`                               // Efficient filtering (e.g. ["AWS::S3::Bucket"])
	Providers       []string `json:"providers,omitempty" yaml:"providers,omitempty"`                 // Optional provider filter (e.g. ["aws", "gcp"])
	EnforcementMode string   `json:"enforcement_mode" yaml:"enforcement_mode"`                       // "shadow" or "enforcing"
	Message         string   `json:"message" yaml:"message"`                                         // Human-readable explanation
	Description     string   `json:"description,omitempty" yaml:"description,omitempty"`             // Alias for message
	TriggerCount    *int64   `json:"trigger_count" yaml:"-"`                                         // Atomic counter for dashboard visibility
}

// Normalize reconciles alias fields so rules authored for either the CLI YAML
// schema or the engine JSON schema behave identically.
func (r *DynamicRule) Normalize() {
	if strings.TrimSpace(r.Condition) == "" && strings.TrimSpace(r.Expression) != "" {
		r.Condition = strings.TrimSpace(r.Expression)
	}
	if strings.TrimSpace(r.Expression) == "" {
		r.Expression = r.Condition
	}
	if strings.TrimSpace(r.Message) == "" && strings.TrimSpace(r.Description) != "" {
		r.Message = strings.TrimSpace(r.Description)
	}
	if strings.TrimSpace(r.Description) == "" {
		r.Description = r.Message
	}
	if strings.TrimSpace(r.Action) == "" && strings.TrimSpace(r.Enforcement) != "" {
		r.Action = strings.ToLower(strings.TrimSpace(r.Enforcement))
	}
	if strings.TrimSpace(r.Action) == "" {
		r.Action = "warn"
	} else {
		r.Action = strings.ToLower(strings.TrimSpace(r.Action))
	}
	if strings.TrimSpace(r.EnforcementMode) == "" {
		if r.Action == "audit" {
			r.EnforcementMode = "shadow"
		} else {
			r.EnforcementMode = "enforcing"
		}
	}
	if r.Severity == "" {
		switch r.Action {
		case "block":
			r.Severity = "critical"
		case "audit":
			r.Severity = "info"
		default:
			r.Severity = "warning"
		}
	}
}

// CELEngine handles dynamic rule execution.
type CELEngine struct {
	Mu                sync.RWMutex
	env               *cel.Env
	programs          map[string]cel.Program
	rules             map[string]DynamicRule
	index             map[string][]string // Kind -> []RuleID
	violationsCounter metric.Int64Counter
}

// EvaluationContext defines CEL rule input data.
type EvaluationContext struct {
	ID             string            `cel:"id"`
	Kind           string            `cel:"kind"`
	Cost           float64           `cel:"cost"`
	Tags           map[string]string `cel:"tags"`
	Traits         []string          `cel:"traits"`
	Intent         string            `cel:"intent"`          // e.g. "DELETE", "MIGRATE"
	TargetLocation string            `cel:"target_location"` // e.g. "eu-central-1"
	Provider       string            `cel:"provider"`        // e.g. "aws"
	Region         string            `cel:"region"`          // e.g. "us-east-1"
	Props          map[string]any    `cel:"props"`           // generic resource properties
	IsWaste        bool              `cel:"is_waste"`        // whether already flagged as waste
	Resource       interface{}       `cel:"resource"`        // Strict Struct (e.g. aws.EC2Instance) or props map
}

// NewCELEngine initializes the CEL environment.
func NewCELEngine() (*CELEngine, error) {
	// Register EvaluationContext and AWS Types.
	// We use Any (Dyn) for 'resource' to allow different struct types,
	// but at runtime it will be a concrete Go struct.
	// To perform static checking on fields, rules should cast: `resource.instance_type` (if supported by libraries)
	// Or better: we declare specific variables for common types?
	// The user request was "Type Safe Policy Definitions".
	// Ideally we register the message types.
	// Since these are Go structs, we relies on automatic type adaptation.

	// 1. Enable Native Go Type Support (Type Safety)
	// This allows CEL to reflect on Go structs directly.

	// 2. Initialize Env with the Registry
	env, err := cel.NewEnv(
		// Register the Go struct type.
		ext.NativeTypes(reflect.TypeOf(&resource.EC2Instance{})),
		cel.Variable("id", cel.StringType),
		cel.Variable("kind", cel.StringType),
		cel.Variable("cost", cel.DoubleType),
		cel.Variable("tags", cel.MapType(cel.StringType, cel.StringType)),
		cel.Variable("traits", cel.ListType(cel.StringType)),
		cel.Variable("intent", cel.StringType),
		cel.Variable("target_location", cel.StringType),

		// Generic graph context: provider, region and the node's full
		// property map. CEL rules evaluate waste against these (e.g.
		// props.State == 'available', metrics.cpu_max_7d < 2.0).
		//
		// The concrete 'resource' variable is still available for AWS-specific
		// structs (e.g. resource.EC2Instance) while kind/provider/region give a
		// provider-neutral surface for cross-cloud rules.
		cel.Variable("provider", cel.StringType),
		cel.Variable("region", cel.StringType),
		cel.Variable("props", cel.MapType(cel.StringType, cel.DynType)),
		cel.Variable("is_waste", cel.BoolType),
		cel.Variable("node", cel.MapType(cel.StringType, cel.DynType)),

		// Users can now cast: resource.InstanceType (if mapped) or use specific type.
		// With NativeTypes, fields are accessible if exported.
		cel.Variable("resource", cel.DynType),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create CEL env: %w", err)
	}

	// Initialize metrics.
	meter := otel.Meter("cloudslash/policy")
	violations, err := meter.Int64Counter("policy_violations_total", metric.WithDescription("Total number of policy violations detected"))
	if err != nil {
		// Log initialization failure.
		slog.Warn("Failed to initialize policy metric", "error", err)
	}
	if err != nil {
		// Log initialization failure.
		slog.Warn("Failed to initialize policy metric", "error", err)
	}

	// Define function implementation
	e := &CELEngine{
		env:               env,
		programs:          make(map[string]cel.Program),
		rules:             make(map[string]DynamicRule),
		index:             make(map[string][]string),
		violationsCounter: violations,
	}

	return e, nil
}

// Compile prepares rules for execution.
func (e *CELEngine) Compile(rules []DynamicRule) error {
	e.Mu.Lock()
	defer e.Mu.Unlock()

	// Wipe maps for a clean hot-reload state
	oldRules := e.rules
	e.programs = make(map[string]cel.Program)
	e.rules = make(map[string]DynamicRule)
	e.index = make(map[string][]string)

	for _, r := range rules {
		r.Normalize()
		if r.ID == "" {
			return fmt.Errorf("rule missing required 'id' field")
		}
		if r.Condition == "" {
			return fmt.Errorf("rule %s missing required 'condition' (or 'expression') field", r.ID)
		}
		ast, issues := e.env.Compile(r.Condition)
		if issues != nil && issues.Err() != nil {
			return fmt.Errorf("rule %s compilation error: %w", r.ID, issues.Err())
		}
		if outType := ast.OutputType(); outType != cel.BoolType && outType != cel.DynType {
			return fmt.Errorf("rule %s expression must evaluate to bool, got %s", r.ID, outType)
		}

		prg, err := e.env.Program(ast)
		if err != nil {
			return fmt.Errorf("rule %s program creation error: %w", r.ID, err)
		}

		e.programs[r.ID] = prg

		if r.EnforcementMode == "" {
			r.EnforcementMode = "enforcing"
		}

		if old, exists := oldRules[r.ID]; exists && old.TriggerCount != nil {
			r.TriggerCount = old.TriggerCount
		} else {
			var zero int64
			r.TriggerCount = &zero
		}

		e.rules[r.ID] = r

		// Handle global rules.
		if len(r.TargetKinds) == 0 {
			e.index["*"] = append(e.index["*"], r.ID)
		} else {
			for _, kind := range r.TargetKinds {
				if kind == "*" {
					e.index["*"] = append(e.index["*"], r.ID)
				} else {
					e.index[kind] = append(e.index[kind], r.ID)
				}
			}
		}
	}
	return nil
}

// Evaluate validates input against compiled rules.
// Uses inverted index for O(1) lookup.
// Returns sorted matches.
func (e *CELEngine) Evaluate(ctx context.Context, evalCtx EvaluationContext) ([]DynamicRule, error) {
	ctx, span := telemetry.StartSpan(ctx, "policy", telemetry.SpanPolicyEvaluate,
		attribute.String("resource.id", evalCtx.ID),
		attribute.String("resource.kind", evalCtx.Kind),
		attribute.String("resource.provider", evalCtx.Provider),
		attribute.String("resource.region", evalCtx.Region))
	defer span.End()

	e.Mu.RLock()
	defer e.Mu.RUnlock()

	var matches []DynamicRule

	// Map variables (never pass nil maps/slices to CEL).
	tags := evalCtx.Tags
	if tags == nil {
		tags = map[string]string{}
	}
	traits := evalCtx.Traits
	if traits == nil {
		traits = []string{}
	}
	props := evalCtx.Props
	if props == nil {
		props = map[string]any{}
	}
	resVal := evalCtx.Resource
	if resVal == nil {
		resVal = props
	}
	nodeMap := map[string]any{
		"id":       evalCtx.ID,
		"kind":     evalCtx.Kind,
		"cost":     evalCtx.Cost,
		"tags":     tags,
		"traits":   traits,
		"provider": evalCtx.Provider,
		"region":   evalCtx.Region,
		"props":    props,
		"is_waste": evalCtx.IsWaste,
	}
	vars := map[string]interface{}{
		"id":              evalCtx.ID,
		"kind":            evalCtx.Kind,
		"cost":            evalCtx.Cost,
		"tags":            tags,
		"traits":          traits,
		"intent":          evalCtx.Intent,
		"target_location": evalCtx.TargetLocation,
		"provider":        evalCtx.Provider,
		"region":          evalCtx.Region,
		"props":           props,
		"is_waste":        evalCtx.IsWaste,
		"node":            nodeMap,
		"resource":        resVal,
	}

	// Fetch candidate rules.
	// Rules targeting this specific Kind + Global Rules
	candidates := make([]string, 0, len(e.index[evalCtx.Kind])+len(e.index["*"]))
	candidates = append(candidates, e.index[evalCtx.Kind]...)
	candidates = append(candidates, e.index["*"]...)

	// Dedup is only needed if a rule is in both...
	// For performance, we assume user is sane.

	evaluated := make(map[string]bool)

	// Evaluate candidates (O(k)).
	for _, id := range candidates {
		if evaluated[id] {
			continue // Skip duplicates.
		}
		evaluated[id] = true

		prg, ok := e.programs[id]
		if !ok {
			continue
		}
		if rule, exists := e.rules[id]; exists && len(rule.Providers) > 0 {
			provMatched := false
			for _, p := range rule.Providers {
				if p == "*" || strings.EqualFold(p, evalCtx.Provider) {
					provMatched = true
					break
				}
			}
			if !provMatched {
				continue
			}
		}

		_, ruleSpan := telemetry.StartSpan(ctx, "policy", "rule.evaluate",
			attribute.String("rule.id", id),
			attribute.String("resource.id", evalCtx.ID))

		out, _, err := prg.Eval(vars)
		if err != nil {
			telemetry.RecordError(ruleSpan, err)
			slog.Error("Rule evaluation failed", "rule_id", id, "error", err)
			ruleSpan.End()
			continue
		}
		ruleSpan.End()

		if match, ok := out.Value().(bool); ok && match {
			if rule, exists := e.rules[id]; exists {
				if rule.TriggerCount != nil {
					atomic.AddInt64(rule.TriggerCount, 1)
				}
				matches = append(matches, rule)

				// Record violation metric.
				if e.violationsCounter != nil {
					e.violationsCounter.Add(ctx, 1, metric.WithAttributes(
						attribute.String("rule_id", id),
						attribute.String("resource_type", evalCtx.Kind),
						attribute.String("enforcement_mode", rule.EnforcementMode),
					))
				}
			}
		}
	}

	// Sort by priority.
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].Priority != matches[j].Priority {
			return matches[i].Priority > matches[j].Priority
		}
		return matches[i].ID < matches[j].ID // Stable sort.
	})

	span.SetAttributes(
		attribute.Int("evaluation.matches", len(matches)),
		attribute.Int("evaluation.candidates", len(candidates)))

	return matches, nil
}

var (
	globalEngine *CELEngine
	engineOnce   sync.Once
)

// GetGlobalEngine returns a thread-safe singleton instance of the CELEngine.
// This allows the Daemon's fsnotify loader to hot-swap policies that S.A.U. and Swarm instantly read.
func GetGlobalEngine() *CELEngine {
	engineOnce.Do(func() {
		engine, err := NewCELEngine()
		if err != nil {
			slog.Error("Failed to initialize Global CELEngine", "error", err)
		}
		globalEngine = engine
	})
	return globalEngine
}

// PolicySnapshot is the JSON-safe representation of a live DynamicRule.
// TriggerCount is read atomically so encoding/json never races the Evaluate goroutines.
type PolicySnapshot struct {
	ID              string   `json:"id"`
	Condition       string   `json:"condition"`
	Action          string   `json:"action"`
	Priority        int      `json:"priority"`
	TargetKinds     []string `json:"target_kinds"`
	EnforcementMode string   `json:"enforcement_mode"`
	Message         string   `json:"message"`
	TriggerCount    int64    `json:"trigger_count"`
}

// GetPolicySnapshots reads the live RWMutex map and returns a sorted,
// JSON-safe slice with every TriggerCount read via atomic.LoadInt64.
// This is the single source of truth for the Daemon API, TUI, and React UI.
func (e *CELEngine) GetPolicySnapshots() []PolicySnapshot {
	e.Mu.RLock()
	defer e.Mu.RUnlock()

	out := make([]PolicySnapshot, 0, len(e.rules))
	for _, r := range e.rules {
		var count int64
		if r.TriggerCount != nil {
			count = atomic.LoadInt64(r.TriggerCount)
		}
		out = append(out, PolicySnapshot{
			ID:              r.ID,
			Condition:       r.Condition,
			Action:          r.Action,
			Priority:        r.Priority,
			TargetKinds:     r.TargetKinds,
			EnforcementMode: r.EnforcementMode,
			Message:         r.Message,
			TriggerCount:    count,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Priority != out[j].Priority {
			return out[i].Priority > out[j].Priority
		}
		return out[i].ID < out[j].ID
	})
	return out
}
