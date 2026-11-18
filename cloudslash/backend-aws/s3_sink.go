// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package awsbackend

import (
	"context"
	"io"
	"path/filepath"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/storage"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// S3ArtifactSink implements storage.ArtifactSink using AWS S3.
type S3ArtifactSink struct {
	client *s3.Client
	bucket string
	prefix string
}

// NewS3ArtifactSink creates an S3 artifact sink for the configured bucket and
// key prefix.
func NewS3ArtifactSink(client *s3.Client, bucket, prefix string) storage.ArtifactSink {
	return &S3ArtifactSink{client: client, bucket: bucket, prefix: prefix}
}

// NewS3ArtifactSinkFromTarget parses an s3://bucket/prefix target and returns a
// configured S3 artifact sink. It is a convenience constructor for callers that
// only have a target string.
func NewS3ArtifactSinkFromTarget(target string) (storage.ArtifactSink, error) {
	bucket, prefix, err := ParseS3Target(target)
	if err != nil {
		return nil, err
	}
	return NewS3ArtifactSinkFromBucketPrefix(bucket, prefix)
}

// NewS3ArtifactSinkFromBucketPrefix loads default AWS credentials and creates
// an S3 artifact sink for bucket/prefix.
func NewS3ArtifactSinkFromBucketPrefix(bucket, prefix string) (storage.ArtifactSink, error) {
	cfg, err := loadAWSConfig(context.Background(), "")
	if err != nil {
		return nil, err
	}
	return NewS3ArtifactSink(s3.NewFromConfig(cfg), bucket, prefix), nil
}

// Upload writes body to the S3 key formed by joining prefix and key.
func (s *S3ArtifactSink) Upload(ctx context.Context, key string, body io.Reader) error {
	fullKey := filepath.Join(s.prefix, key)
	// Ensure forward slashes for S3 keys even on Windows.
	fullKey = strings.ReplaceAll(fullKey, "\\", "/")

	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(fullKey),
		Body:   body,
	})
	return err
}

// Close is a no-op for the S3 sink.
func (s *S3ArtifactSink) Close() error {
	return nil
}
