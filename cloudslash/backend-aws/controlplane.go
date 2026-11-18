// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package awsbackend

import (
	"context"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/storage"
	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// ControlPlane bundles the durable state store and distributed lock provider
// used by the s.a.u reconciliation engine. It is constructed from the ambient
// AWS credential chain (environment, shared config/credentials files, IMDS),
// so AWS_PROFILE and friends are honored exactly as the AWS plugin's own
// credential discovery would honor them.
type ControlPlane struct {
	StateStore   storage.StateStore
	LockProvider storage.LockProvider
}

// NewControlPlane loads the default AWS configuration (optionally scoped to
// region when non-empty) and returns an S3 state store plus a DynamoDB lock
// provider bound to the given lock table. The table must already exist.
func NewControlPlane(ctx context.Context, region, lockTable string) (*ControlPlane, error) {
	cfg, err := loadAWSConfig(ctx, region)
	if err != nil {
		return nil, err
	}
	return &ControlPlane{
		StateStore:   NewS3StateStore(s3.NewFromConfig(cfg)),
		LockProvider: NewDynamoDBLockProvider(dynamodb.NewFromConfig(cfg), lockTable),
	}, nil
}

// loadAWSConfig loads the default AWS SDK configuration, optionally pinned to
// a region.
func loadAWSConfig(ctx context.Context, region string) (aws.Config, error) {
	if region != "" {
		return awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion(region))
	}
	return awsconfig.LoadDefaultConfig(ctx)
}
