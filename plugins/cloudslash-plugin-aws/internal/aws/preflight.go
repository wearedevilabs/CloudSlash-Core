// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package aws

import (
	"context"
	"fmt"
	"os"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sts"
)

type identityAPI interface {
	GetCallerIdentity(ctx context.Context, in *sts.GetCallerIdentityInput, opts ...func(*sts.Options)) (*sts.GetCallerIdentityOutput, error)
}

// Preflight verifies that credentials resolve to an account. It only calls
// sts:GetCallerIdentity, which is read-only and needs no IAM permission. The
// profile, if any, comes from the process environment (AWS_PROFILE), which Core
// sets from the user's --set aws.profile value.
func Preflight(ctx context.Context) (account string, err error) {
	region := os.Getenv("AWS_REGION")
	if region == "" {
		region = os.Getenv("AWS_DEFAULT_REGION")
	}
	if region == "" {
		region = "us-east-1" // STS only needs a region to sign the request.
	}
	client, err := NewClient(ctx, region, "", false, nil)
	if err != nil {
		return "", err
	}
	return checkIdentity(ctx, client.STS)
}

func checkIdentity(ctx context.Context, api identityAPI) (string, error) {
	out, err := api.GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil {
		return "", fmt.Errorf("cannot verify AWS credentials: %w. Sign in with `aws sso login` or set AWS credentials, or choose a profile with --set aws.profile=<name>", err)
	}
	if out == nil || awssdk.ToString(out.Account) == "" {
		return "", fmt.Errorf("AWS returned no account for these credentials")
	}
	return awssdk.ToString(out.Account), nil
}
