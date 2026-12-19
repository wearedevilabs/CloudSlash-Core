// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package aws

import (
	"context"
	"math"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

type fakeENIClient struct{ enis []types.NetworkInterface }

func (f fakeENIClient) DescribeNetworkInterfaces(context.Context, *ec2.DescribeNetworkInterfacesInput, ...func(*ec2.Options)) (*ec2.DescribeNetworkInterfacesOutput, error) {
	return &ec2.DescribeNetworkInterfacesOutput{NetworkInterfaces: f.enis}, nil
}

func TestENIScannerFlagsOnlyPlainDetachedInterfaces(t *testing.T) {
	yes := true
	c := NewCollector()
	s := &ENIScanner{Region: "us-east-1", Graph: c, Client: fakeENIClient{enis: []types.NetworkInterface{
		{NetworkInterfaceId: aws.String("eni-orphan"), Status: types.NetworkInterfaceStatusAvailable, InterfaceType: types.NetworkInterfaceTypeInterface},
		{NetworkInterfaceId: aws.String("eni-used"), Status: types.NetworkInterfaceStatusInUse, InterfaceType: types.NetworkInterfaceTypeInterface, Attachment: &types.NetworkInterfaceAttachment{}},
		{NetworkInterfaceId: aws.String("eni-nat"), Status: types.NetworkInterfaceStatusAvailable, InterfaceType: types.NetworkInterfaceTypeNatGateway},
		{NetworkInterfaceId: aws.String("eni-managed"), Status: types.NetworkInterfaceStatusAvailable, InterfaceType: types.NetworkInterfaceTypeInterface, RequesterManaged: &yes},
	}}}
	if err := s.ScanInterfaces(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"eni-orphan": true, "eni-used": false, "eni-nat": false, "eni-managed": false}
	for id, orphaned := range want {
		n := c.GetNode(toCRN("us-east-1", "current", "ec2", "eni", id))
		if n == nil || n.Properties["Orphaned"] != orphaned {
			t.Fatalf("%s: want Orphaned=%v, got %+v", id, orphaned, n)
		}
	}
}

func near(a, b float64) bool { return math.Abs(a-b) < 0.001 }

func TestFinalizeWasteEstimatesCostsAndDependencies(t *testing.T) {
	c := NewCollector()
	c.AddNode("nat", map[string]interface{}{"Service": "NATGateway"})
	c.AddNode("eip-free", map[string]interface{}{"Service": "EIP"})
	c.AddNode("eip-used", map[string]interface{}{"Service": "EIP", "AssociationId": "eipassoc-1"})
	c.AddNode("alb", map[string]interface{}{"Service": "ALB"})
	c.AddNode("vol", map[string]interface{}{"VolumeType": "gp3", "Size": int32(100), "State": "in-use"})
	c.AddNode("inst", map[string]interface{}{"State": "stopped"})
	c.AddTypedEdge("vol", "inst", EdgeTypeAttachedTo, 100)
	c.AddNode("snap-used", map[string]interface{}{"VolumeSize": int32(200), "VolumeId": "v", "State": "completed"})
	c.AddNode("snap-free", map[string]interface{}{"VolumeSize": int32(100), "VolumeId": "v", "State": "completed"})
	c.AddNode("ami", map[string]interface{}{"State": "available", "Name": "golden"})
	c.AddTypedEdge("ami", "snap-used", EdgeTypeContains, 100)

	FinalizeWaste(c)

	checks := []struct {
		crn  string
		cost float64
	}{
		{"nat", 32.85}, {"eip-free", 3.65}, {"eip-used", 0}, {"alb", 16.425},
		{"vol", 8.0}, {"inst", 8.0}, {"snap-used", 10.0}, {"snap-free", 5.0},
	}
	for _, ck := range checks {
		if got := c.GetNode(ck.crn).Cost; !near(got, ck.cost) {
			t.Errorf("%s cost = %v, want %v", ck.crn, got, ck.cost)
		}
	}
	if c.GetNode("snap-used").Properties["UsedByAMI"] != true || c.GetNode("snap-free").Properties["UsedByAMI"] != false {
		t.Error("UsedByAMI not derived from AMI edges")
	}
}
