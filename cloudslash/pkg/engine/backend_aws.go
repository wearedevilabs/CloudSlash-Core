// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

//go:build awsbackend

package engine

import (
	"context"
	"fmt"
	"strings"

	awsbackend "github.com/DrSkyle/cloudslash-backend-aws"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/storage"
)

// Wiring for the AWS backend companion module (backend-aws/). This file is
// only compiled with `-tags awsbackend`, keeping the default core build free
// of cloud SDK dependencies.
func init() {
	RegisterSAUControlPlane(func(ctx context.Context, region, lockTable string) (*SAUControlPlane, error) {
		cp, err := awsbackend.NewControlPlane(ctx, region, lockTable)
		if err != nil {
			return nil, err
		}
		return &SAUControlPlane{
			StateStore:   cp.StateStore,
			LockProvider: cp.LockProvider,
		}, nil
	})

	RegisterArtifactSink(func(target string) (storage.ArtifactSink, error) {
		if strings.HasPrefix(target, "s3://") {
			return awsbackend.NewS3ArtifactSinkFromTarget(target)
		}
		return nil, fmt.Errorf("unsupported artifact sink target: %s", target)
	})
}
