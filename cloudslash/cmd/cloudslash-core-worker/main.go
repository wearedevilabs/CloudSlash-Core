// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// cloudslash-core-worker is a private, read-only command processor. Its input
// comes from a trusted job adapter, never directly from an HTTP request.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/v3"
	"github.com/DrSkyle/cloudslash/v2/pkg/core"
	"github.com/DrSkyle/cloudslash/v2/pkg/worker"
)

const maxCommandBytes = 64 << 20

type commandEnvelope struct {
	Collection *worker.CollectionCommand `json:"collection,omitempty"`
	Snapshot   *worker.SnapshotCommand   `json:"snapshot,omitempty"`
	Command    string                    `json:"command"`
	Scan       *scanInput                `json:"scan,omitempty"`
	Plan       *planInput                `json:"plan,omitempty"`
	Outcome    *outcomeInput             `json:"outcome,omitempty"`
	Comparison *comparisonInput          `json:"comparison,omitempty"`
}

type scanInput struct {
	Command worker.ScanCommand `json:"command"`
	Batches []v3.Batch         `json:"batches"`
}

type planInput struct {
	Command  worker.PlanCommand `json:"command"`
	Snapshot core.Snapshot      `json:"snapshot"`
	Analysis core.Analysis      `json:"analysis"`
}

type outcomeInput struct {
	Plan           core.Plan     `json:"plan"`
	Before         core.Snapshot `json:"before"`
	BeforeAnalysis core.Analysis `json:"before_analysis"`
	After          core.Snapshot `json:"after"`
	AfterAnalysis  core.Analysis `json:"after_analysis"`
}

type comparisonInput struct {
	Before core.Snapshot `json:"before"`
	After  core.Snapshot `json:"after"`
}

type batchSource struct {
	batches []v3.Batch
	next    int
}

func (s *batchSource) Next(context.Context) (v3.Batch, error) {
	if s.next >= len(s.batches) {
		return v3.Batch{}, io.EOF
	}
	batch := s.batches[s.next]
	s.next++
	return batch, nil
}

type planSource struct{ input planInput }

func (s planSource) LoadAnalysis(_ context.Context, orgID, snapshotID string) (core.Snapshot, core.Analysis, error) {
	if orgID != s.input.Command.OrganizationID || snapshotID != s.input.Command.SnapshotID {
		return core.Snapshot{}, core.Analysis{}, errors.New("plan source binding mismatch")
	}
	return s.input.Snapshot, s.input.Analysis, nil
}

func run(ctx context.Context, input io.Reader, output io.Writer) error {
	return runBounded(ctx, input, output, maxCommandBytes)
}

func runBounded(ctx context.Context, input io.Reader, output io.Writer, limit int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	raw, err := io.ReadAll(io.LimitReader(input, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return errors.New("invalid or oversized command data")
	}
	// JSONB may reorder properties and add whitespace. Canonicalize all JSON
	// objects without float conversion before validating embedded core digests.
	var value any
	normalizer := json.NewDecoder(bytes.NewReader(raw))
	normalizer.UseNumber()
	if normalizer.Decode(&value) != nil || normalizer.Decode(new(any)) != io.EOF {
		return errors.New("invalid command data")
	}
	canonical, err := json.Marshal(value)
	if err != nil {
		return errors.New("invalid command data")
	}
	decoder := json.NewDecoder(bytes.NewReader(canonical))
	decoder.DisallowUnknownFields()
	var request commandEnvelope
	if err := decoder.Decode(&request); err != nil {
		return errors.New("invalid command envelope")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return errors.New("trailing or oversized command data")
	}
	inputs := 0
	for _, present := range []bool{request.Scan != nil, request.Plan != nil, request.Outcome != nil, request.Comparison != nil, request.Snapshot != nil, request.Collection != nil} {
		if present {
			inputs++
		}
	}
	if inputs != 1 {
		return errors.New("core command requires exactly one input")
	}
	switch request.Command {
	case "collection.analyze":
		if request.Collection == nil {
			return errors.New("invalid collection command")
		}
		result, err := worker.RunCollection(ctx, *request.Collection)
		if err != nil {
			return err
		}
		return json.NewEncoder(output).Encode(result)
	case "snapshot.analyze":
		if request.Snapshot == nil {
			return errors.New("invalid snapshot command")
		}
		result, err := worker.RunSnapshot(ctx, *request.Snapshot)
		if err != nil {
			return err
		}
		return json.NewEncoder(output).Encode(result)
	case "scan.analyze":
		if request.Scan == nil || request.Plan != nil || request.Outcome != nil || request.Comparison != nil {
			return errors.New("invalid scan command")
		}
		result, err := worker.RunScan(ctx, request.Scan.Command, &batchSource{batches: request.Scan.Batches})
		if err != nil {
			return err
		}
		return json.NewEncoder(output).Encode(result)
	case "plan.generate":
		if request.Plan == nil || request.Scan != nil || request.Outcome != nil || request.Comparison != nil {
			return errors.New("invalid plan command")
		}
		result, err := worker.RunPlan(ctx, request.Plan.Command, planSource{input: *request.Plan})
		if err != nil {
			return err
		}
		return json.NewEncoder(output).Encode(result)
	case "outcome.verify":
		if request.Outcome == nil || request.Scan != nil || request.Plan != nil || request.Comparison != nil {
			return errors.New("invalid outcome command")
		}
		result, err := core.VerifyOutcome(ctx, request.Outcome.Plan, request.Outcome.Before,
			request.Outcome.BeforeAnalysis, request.Outcome.After, request.Outcome.AfterAnalysis)
		if err != nil {
			return err
		}
		return json.NewEncoder(output).Encode(result)
	case "snapshot.compare":
		if request.Comparison == nil || request.Scan != nil || request.Plan != nil || request.Outcome != nil {
			return errors.New("invalid comparison command")
		}
		result, err := core.Compare(ctx, request.Comparison.Before, request.Comparison.After)
		if err != nil {
			return err
		}
		return json.NewEncoder(output).Encode(result)
	default:
		return errors.New("unsupported core command")
	}
}

func main() {
	if err := run(context.Background(), os.Stdin, os.Stdout); err != nil {
		// Do not print plugin-supplied data or database details to process logs.
		_, _ = os.Stderr.WriteString("core worker command failed\n")
		os.Exit(1)
	}
}
