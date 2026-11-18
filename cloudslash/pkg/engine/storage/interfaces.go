// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package storage

import (
	"context"
	"io"
)

// StateStore provides cloud-agnostic durable object storage for Terraform
// state files and similar versioned payloads. Implementations handle provider
// specifics such as S3, GCS, or Azure Blob Storage.
type StateStore interface {
	// GetBucketVersioning reports whether versioning is enabled on the bucket.
	GetBucketVersioning(ctx context.Context, bucket string) (bool, error)

	// GetObject returns the object's body and its ETag (or equivalent optimistic
	// concurrency token). The caller is responsible for closing the body.
	GetObject(ctx context.Context, bucket, key string) (io.ReadCloser, string, error)

	// PutObject writes the object under bucket/key. If etag is non-empty the
	// implementation must perform an atomic compare-and-swap, failing if the
	// object was modified since etag was read.
	PutObject(ctx context.Context, bucket, key string, body io.Reader, etag string) error
}

// LockProvider provides cloud-agnostic distributed locking. Implementations
// map the resourceID to their native lock key schema (e.g. DynamoDB LockID).
type LockProvider interface {
	// AcquireLock attempts to acquire an exclusive lock for resourceID and
	// returns a lock token that must be supplied to ReleaseLock.
	AcquireLock(ctx context.Context, resourceID string) (string, error)

	// ReleaseLock releases the lock previously acquired for resourceID. The
	// lockID token proves ownership and prevents unauthenticated unlocks.
	ReleaseLock(ctx context.Context, resourceID string, lockID string) error
}

// ArtifactSink provides cloud-agnostic artifact upload. Implementations
// absorb target-specific configuration (bucket, prefix, credentials) at
// construction time so callers can upload relative keys.
type ArtifactSink interface {
	// Upload writes the contents of body to the sink at the relative key.
	Upload(ctx context.Context, key string, body io.Reader) error

	// Close releases any resources held by the sink.
	Close() error
}
