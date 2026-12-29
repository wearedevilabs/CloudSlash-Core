// SPDX-License-Identifier: AGPL-3.0-or-later
package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	v3 "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/v3"
	"github.com/DrSkyle/cloudslash/v2/pkg/core"
	"io"
)

// LocalBundle is an unverified offline observation, never an installation or
// a grant of hosted execution authority.
type LocalBundle struct {
	Command      ScanCommand      `json:"command"`
	Batches      []v3.Batch       `json:"batches"`
	Presentation *v3.Presentation `json:"presentation,omitempty"`
}

// ImportLocalBundle owns bounded decoding and validation for local adapters.
func ImportLocalBundle(ctx context.Context, reader io.Reader, profile *core.Profile) (ScanResult, error) {
	if err := ctx.Err(); err != nil {
		return ScanResult{}, err
	}
	if reader == nil {
		return ScanResult{}, errors.New("local bundle: missing input")
	}
	raw, err := io.ReadAll(io.LimitReader(reader, (1<<20)+1))
	if err != nil {
		return ScanResult{}, errors.New("local bundle: read failed")
	}
	if len(raw) > 1<<20 {
		return ScanResult{}, errors.New("local bundle exceeds 1 MiB")
	}
	var bundle LocalBundle
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&bundle) != nil || decoder.Decode(new(any)) != io.EOF {
		return ScanResult{}, errors.New("local bundle: invalid JSON or unknown fields")
	}
	if len(bundle.Batches) == 0 || len(bundle.Batches) > 256 {
		return ScanResult{}, errors.New("local bundle must contain 1-256 batches")
	}
	if bundle.Presentation != nil {
		if err := bundle.Presentation.Validate(); err != nil {
			return ScanResult{}, err
		}
	}
	if bundle.Command.ExpectedEnvelope.PluginDigest != "unverified-local-plugin" || bundle.Command.Provenance.PluginDigest != "unverified-local-plugin" {
		return ScanResult{}, errors.New("local bundles require explicit unverified plugin provenance")
	}
	if profile != nil {
		bundle.Command.Profile = *profile
	}
	if bundle.Command.Profile.ID == "" && bundle.Command.Profile.Version == "" && len(bundle.Command.Profile.Rules) == 0 {
		bundle.Command.Profile = core.Profile{ID: "local-observations", Version: "1", Rules: []core.Rule{}}
	}
	source := &localBatchSource{batches: bundle.Batches}
	result, err := RunLocalScan(ctx, bundle.Command, source)
	if err != nil {
		return ScanResult{}, err
	}
	if source.index != len(bundle.Batches) {
		return ScanResult{}, errors.New("local bundle contains batches after final result")
	}
	result.Presentation = bundle.Presentation
	return result, nil
}

type localBatchSource struct {
	batches []v3.Batch
	index   int
}

func (s *localBatchSource) Next(ctx context.Context) (v3.Batch, error) {
	if err := ctx.Err(); err != nil {
		return v3.Batch{}, err
	}
	if s.index >= len(s.batches) {
		return v3.Batch{}, io.EOF
	}
	b := s.batches[s.index]
	s.index++
	return b, nil
}
