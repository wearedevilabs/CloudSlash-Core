// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package aws

import (
	"context"
	"errors"
	"strings"
	"testing"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sts"
)

type fakeIdentity struct {
	out *sts.GetCallerIdentityOutput
	err error
}

func (f fakeIdentity) GetCallerIdentity(context.Context, *sts.GetCallerIdentityInput, ...func(*sts.Options)) (*sts.GetCallerIdentityOutput, error) {
	return f.out, f.err
}

func TestCheckIdentity(t *testing.T) {
	acct, err := checkIdentity(context.Background(), fakeIdentity{out: &sts.GetCallerIdentityOutput{Account: awssdk.String("123456789012")}})
	if err != nil || acct != "123456789012" {
		t.Fatalf("acct=%q err=%v", acct, err)
	}
	_, err = checkIdentity(context.Background(), fakeIdentity{err: errors.New("expired token")})
	if err == nil || !strings.Contains(err.Error(), "--set aws.profile") {
		t.Fatalf("error must tell the user how to fix it, got %v", err)
	}
	if _, err = checkIdentity(context.Background(), fakeIdentity{out: &sts.GetCallerIdentityOutput{}}); err == nil {
		t.Fatal("empty account must fail")
	}
}
