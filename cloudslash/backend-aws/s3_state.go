// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package awsbackend

import (
	"context"
	"io"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/storage"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// S3StateStore implements storage.StateStore using AWS S3.
type S3StateStore struct {
	client *s3.Client
}

// NewS3StateStore creates an S3-backed state store.
func NewS3StateStore(client *s3.Client) storage.StateStore {
	return &S3StateStore{client: client}
}

// GetBucketVersioning reports whether versioning is enabled on the bucket.
func (s *S3StateStore) GetBucketVersioning(ctx context.Context, bucket string) (bool, error) {
	out, err := s.client.GetBucketVersioning(ctx, &s3.GetBucketVersioningInput{
		Bucket: aws.String(bucket),
	})
	if err != nil {
		return false, err
	}
	return out.Status == types.BucketVersioningStatusEnabled, nil
}

// GetObject returns the object's body and ETag. The caller must close the body.
func (s *S3StateStore) GetObject(ctx context.Context, bucket, key string) (io.ReadCloser, string, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, "", err
	}
	return out.Body, aws.ToString(out.ETag), nil
}

// PutObject writes the object, performing an atomic compare-and-swap when etag
// is non-empty.
func (s *S3StateStore) PutObject(ctx context.Context, bucket, key string, body io.Reader, etag string) error {
	input := &s3.PutObjectInput{
		Bucket:      aws.String(bucket),
		Key:         aws.String(key),
		Body:        body,
		ContentType: aws.String("application/json"),
	}
	if etag != "" {
		input.IfMatch = aws.String(etag)
	}
	_, err := s.client.PutObject(ctx, input)
	return err
}
