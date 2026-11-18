// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package resource

import (
	"testing"
)

func TestCanonicalType_AWS(t *testing.T) {
	cases := []struct {
		typ    string
		want   string
		wantOK bool
	}{
		{"AWS::EC2::Instance", ComputeInstance, true},
		{"AWS::EC2::Volume", BlockStorageVolume, true},
		{"AWS::S3::Bucket", ObjectStorageBucket, true},
		{"AWS::RDS::DBInstance", ManagedDatabase, true},
		{"AWS::Lambda::Function", ServerlessFunction, true},
		{"AWS::ElasticLoadBalancingV2::LoadBalancer", LoadBalancer, true},
		{"AWS::EC2::NatGateway", NetworkGateway, true},
		{"AWS::EC2::EIP", NetworkAddress, true},
		{"AWS::ECS::Cluster", ContainerCluster, true},
		{"AWS::ECS::Service", ContainerService, true},
		{"AWS::EC2::AMI", Image, true},
		{"AWS::EC2::Snapshot", Snapshot, true},
		{"AWS::IAM::Role", IdentityRole, true},
		{"AWS::IAM::User", IdentityUser, true},
		{"AWS::DynamoDB::Table", NoSQLTable, true},
		{"AWS::ECR::Repository", Repository, true},
		{"AWS::Logs::LogGroup", LogGroup, true},
		{"AWS::EC2::VPC", VirtualNetwork, true},
		{"AWS::EC2::SecurityGroup", SecurityGroup, true},
		{"AWS::EC2::Subnet", Subnet, true},
		{"AWS::EC2::RouteTable", RouteTable, true},
		{"AWS::EC2::InternetGateway", InternetGateway, true},
		{"AWS::MadeUp::Thing", "", false},
	}

	for _, tc := range cases {
		got, ok := CanonicalType("aws", tc.typ)
		if ok != tc.wantOK {
			t.Errorf("CanonicalType(aws, %q) ok=%v, want %v", tc.typ, ok, tc.wantOK)
			continue
		}
		if got != tc.want {
			t.Errorf("CanonicalType(aws, %q)=%q, want %q", tc.typ, got, tc.want)
		}
	}
}

func TestCanonicalType_UnknownProvider(t *testing.T) {
	got, ok := CanonicalType("gcp", "AWS::EC2::Instance")
	if ok {
		t.Errorf("CanonicalType(gcp, ...) ok=%v, want false; got %q", ok, got)
	}
}

func TestRender_AWS(t *testing.T) {
	if got, want := Render("aws", ComputeInstance), "AWS::EC2::Instance"; got != want {
		t.Errorf("Render(aws, ComputeInstance)=%q, want %q", got, want)
	}
}

func TestRender_Fallback(t *testing.T) {
	const fake = "resource:unknown/thing"
	if got := Render("aws", fake); got != fake {
		t.Errorf("Render fallback=%q, want %q", got, fake)
	}
	if got := Render("gcp", ComputeInstance); got != ComputeInstance {
		t.Errorf("Render unknown provider=%q, want %q", got, ComputeInstance)
	}
}

func TestMustRender_Known(t *testing.T) {
	if got, want := MustRender("aws", BlockStorageVolume), "AWS::EC2::Volume"; got != want {
		t.Errorf("MustRender(aws, BlockStorageVolume)=%q, want %q", got, want)
	}
}

func TestMustRender_UnknownPanics(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("MustRender with unknown provider did not panic")
		}
	}()
	MustRender("gcp", ComputeInstance)
}
