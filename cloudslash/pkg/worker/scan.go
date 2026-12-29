// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package worker runs read-only core commands over validated plugin input.
// It has no executor imports or mutation RPCs.
package worker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/v3"
	"github.com/DrSkyle/cloudslash/v2/pkg/core"
)

type BatchSource interface {
	Next(context.Context) (v3.Batch, error)
}

var (
	ErrInvalidPluginOutput = errors.New("worker: invalid plugin output")
	ErrSourceUnavailable   = errors.New("worker: source unavailable")
)

type ScanCommand struct {
	Environment      v3.Environment    `json:"environment"`
	Capability       v3.Capability     `json:"capability"`
	ExpectedEnvelope v3.Envelope       `json:"expected_envelope"`
	Profile          core.Profile      `json:"profile"`
	Dependencies     map[string]string `json:"dependencies,omitempty"`
	Provenance       core.Provenance   `json:"provenance"`
}

type ScanResult struct {
	Snapshot     core.Snapshot    `json:"snapshot"`
	Analysis     core.Analysis    `json:"analysis"`
	Signals      []v3.Signal      `json:"signals,omitempty"`
	Presentation *v3.Presentation `json:"presentation,omitempty"`
}

// RunScan accepts only v3 read source capabilities. Plugins contribute data
// and signals; the shared core validates the graph and creates findings.
func RunScan(ctx context.Context, command ScanCommand, source BatchSource) (ScanResult, error) {
	if command.Environment != v3.Hosted && command.Environment != v3.CustomerRunner {
		return ScanResult{}, errors.New("worker: unsupported background environment")
	}
	return runScan(ctx, command, source)
}

// RunLocalScan applies the same bounded v3 validation and core analysis to a
// locally supplied source. It grants no hosted or customer-runner authority.
func RunLocalScan(ctx context.Context, command ScanCommand, source BatchSource) (ScanResult, error) {
	if command.Environment != v3.Local {
		return ScanResult{}, errors.New("worker: local scan requires local environment")
	}
	return runScan(ctx, command, source)
}

func runScan(ctx context.Context, command ScanCommand, source BatchSource) (ScanResult, error) {
	if source == nil {
		return ScanResult{}, errors.New("worker: missing source runtime")
	}
	// The scan command currently carries organization-authored rules only.
	// Action definitions need a separately pinned, reviewed policy-pack path;
	// never promote a rule embedded in this command to executable authority.
	for _, rule := range command.Profile.Rules {
		if rule.Action != nil {
			return ScanResult{}, errors.New("worker: profile actions require a trusted policy pack")
		}
	}
	if !command.Capability.AvailableIn(command.Environment) {
		return ScanResult{}, errors.New("worker: capability unavailable in this environment")
	}
	if command.Provenance.PluginID == "" || command.Provenance.PluginVersion == "" ||
		command.Provenance.PluginDigest != command.ExpectedEnvelope.PluginDigest ||
		command.Provenance.Capability != command.Capability.Name ||
		command.Provenance.CapabilityVersion != command.Capability.Version ||
		command.Provenance.ConnectionID == "" {
		return ScanResult{}, errors.New("worker: plugin provenance mismatch")
	}
	validator, err := v3.NewStreamValidator(command.Capability, command.ExpectedEnvelope, time.Now())
	if err != nil {
		return ScanResult{}, err
	}
	// Enforce the declared acquisition limit even when a source waits without
	// delivering another batch. Sources must honor the supplied context.
	ctx, cancel := context.WithTimeout(ctx, time.Duration(command.Capability.Limits.MaxDurationMS)*time.Millisecond)
	defer cancel()
	input := core.Envelope{Provenance: command.Provenance}
	signals := make([]v3.Signal, 0)
	for !validator.Finished() {
		if err := ctx.Err(); err != nil {
			return ScanResult{}, err
		}
		batch, err := source.Next(ctx)
		if errors.Is(err, io.EOF) {
			return ScanResult{}, errors.New("worker: source ended without final batch")
		}
		if err != nil {
			if ctx.Err() != nil {
				return ScanResult{}, ctx.Err()
			}
			return ScanResult{}, ErrSourceUnavailable
		}
		duplicate, err := validator.Receive(ctx, batch, time.Now())
		if err != nil {
			return ScanResult{}, ErrInvalidPluginOutput
		}
		if duplicate {
			continue
		}
		for _, item := range batch.Resources {
			input.Resources = append(input.Resources, core.Resource{
				CRN: item.CRN, Properties: item.Properties, Evidence: item.EvidenceIDs,
			})
		}
		for _, edge := range batch.Relationships {
			input.Relationships = append(input.Relationships, core.Relationship{
				SourceCRN: edge.SourceCRN, TargetCRN: edge.TargetCRN, Kind: edge.Kind,
			})
		}
		for _, item := range batch.Evidence {
			input.Evidence = append(input.Evidence, core.Evidence{
				ID: item.ID, Source: item.Source, Observation: item.Observation,
			})
		}
		signals = append(signals, batch.Signals...)
		input.Diagnostics = append(input.Diagnostics, batch.Diagnostics...)
		if batch.Final {
			input.State = core.State(batch.State)
		}
	}
	snapshot, err := core.Ingest(ctx, input)
	if err != nil {
		return ScanResult{}, ErrInvalidPluginOutput
	}
	result, err := RunSnapshot(ctx, SnapshotCommand{Snapshot: snapshot, Profile: command.Profile, Dependencies: command.Dependencies})
	if err != nil {
		return ScanResult{}, fmt.Errorf("worker: analyze: %w", err)
	}
	result.Signals = signals
	return result, nil
}
