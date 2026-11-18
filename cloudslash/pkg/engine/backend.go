// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package engine

import (
	"context"
	"fmt"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/storage"
)

// SAUControlPlane couples the durable state store and distributed lock
// provider used by the s.a.u reconciliation engine. The default core build
// ships no backend; backends are registered at init time by companion modules
// (see backend-aws, wired in via `-tags awsbackend`).
type SAUControlPlane struct {
	StateStore   storage.StateStore
	LockProvider storage.LockProvider
}

// sauControlPlaneFactory is installed via RegisterSAUControlPlane by backend
// companion modules at init time.
var sauControlPlaneFactory func(ctx context.Context, region, lockTable string) (*SAUControlPlane, error)

// RegisterSAUControlPlane installs a backend constructor. Intended to be
// called from an init() in a backend companion module; calling it twice
// replaces the previous registration.
func RegisterSAUControlPlane(factory func(ctx context.Context, region, lockTable string) (*SAUControlPlane, error)) {
	sauControlPlaneFactory = factory
}

// NewSAUControlPlane returns the registered backend, or an error if the
// core was built without a backend module.
func NewSAUControlPlane(ctx context.Context, region, lockTable string) (*SAUControlPlane, error) {
	if sauControlPlaneFactory == nil {
		return nil, fmt.Errorf("no s.a.u control-plane backend registered (build with -tags awsbackend for the S3+DynamoDB backend)")
	}
	return sauControlPlaneFactory(ctx, region, lockTable)
}

// artifactSinkFactory constructs an ArtifactSink for URL schemes the core
// does not handle natively (the core handles local filesystem output only).
var artifactSinkFactory func(target string) (storage.ArtifactSink, error)

// RegisterArtifactSink registers a fallback sink constructor for custom
// artifact target schemes (e.g. s3://).
func RegisterArtifactSink(factory func(target string) (storage.ArtifactSink, error)) {
	artifactSinkFactory = factory
}

// newArtifactSink selects a storage backend based on the target URL scheme.
// Cloud schemes are served by registered backend modules; the core itself
// only writes to the local filesystem.
func newArtifactSink(target string) (storage.ArtifactSink, error) {
	if artifactSinkFactory != nil {
		return artifactSinkFactory(target)
	}
	if strings.HasPrefix(target, "s3://") {
		return nil, fmt.Errorf("s3:// artifact target requires a backend module (build with -tags awsbackend)")
	}
	return nil, fmt.Errorf("unsupported artifact sink target: %s", target)
}
