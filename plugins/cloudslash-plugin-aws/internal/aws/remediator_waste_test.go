// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package aws

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	elbv2 "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbtypes "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
)

type fakeEC2 struct {
	addrs   []ec2types.Address
	nats    []ec2types.NatGateway
	snaps   []ec2types.Snapshot
	images  []ec2types.Image
	enis    []ec2types.NetworkInterface
	calls   []string
	created *ec2.CreateNetworkInterfaceInput
}

func (f *fakeEC2) DescribeAddresses(context.Context, *ec2.DescribeAddressesInput, ...func(*ec2.Options)) (*ec2.DescribeAddressesOutput, error) {
	return &ec2.DescribeAddressesOutput{Addresses: f.addrs}, nil
}
func (f *fakeEC2) ReleaseAddress(context.Context, *ec2.ReleaseAddressInput, ...func(*ec2.Options)) (*ec2.ReleaseAddressOutput, error) {
	f.calls = append(f.calls, "ReleaseAddress")
	return &ec2.ReleaseAddressOutput{}, nil
}
func (f *fakeEC2) DescribeNatGateways(context.Context, *ec2.DescribeNatGatewaysInput, ...func(*ec2.Options)) (*ec2.DescribeNatGatewaysOutput, error) {
	return &ec2.DescribeNatGatewaysOutput{NatGateways: f.nats}, nil
}
func (f *fakeEC2) DeleteNatGateway(context.Context, *ec2.DeleteNatGatewayInput, ...func(*ec2.Options)) (*ec2.DeleteNatGatewayOutput, error) {
	f.calls = append(f.calls, "DeleteNatGateway")
	return &ec2.DeleteNatGatewayOutput{}, nil
}
func (f *fakeEC2) CreateNatGateway(context.Context, *ec2.CreateNatGatewayInput, ...func(*ec2.Options)) (*ec2.CreateNatGatewayOutput, error) {
	f.calls = append(f.calls, "CreateNatGateway")
	return &ec2.CreateNatGatewayOutput{NatGateway: &ec2types.NatGateway{NatGatewayId: aws.String("nat-new")}}, nil
}
func (f *fakeEC2) DescribeSnapshots(context.Context, *ec2.DescribeSnapshotsInput, ...func(*ec2.Options)) (*ec2.DescribeSnapshotsOutput, error) {
	return &ec2.DescribeSnapshotsOutput{Snapshots: f.snaps}, nil
}
func (f *fakeEC2) DeleteSnapshot(context.Context, *ec2.DeleteSnapshotInput, ...func(*ec2.Options)) (*ec2.DeleteSnapshotOutput, error) {
	f.calls = append(f.calls, "DeleteSnapshot")
	return &ec2.DeleteSnapshotOutput{}, nil
}
func (f *fakeEC2) DescribeImages(context.Context, *ec2.DescribeImagesInput, ...func(*ec2.Options)) (*ec2.DescribeImagesOutput, error) {
	return &ec2.DescribeImagesOutput{Images: f.images}, nil
}
func (f *fakeEC2) DescribeNetworkInterfaces(context.Context, *ec2.DescribeNetworkInterfacesInput, ...func(*ec2.Options)) (*ec2.DescribeNetworkInterfacesOutput, error) {
	return &ec2.DescribeNetworkInterfacesOutput{NetworkInterfaces: f.enis}, nil
}
func (f *fakeEC2) DeleteNetworkInterface(context.Context, *ec2.DeleteNetworkInterfaceInput, ...func(*ec2.Options)) (*ec2.DeleteNetworkInterfaceOutput, error) {
	f.calls = append(f.calls, "DeleteNetworkInterface")
	return &ec2.DeleteNetworkInterfaceOutput{}, nil
}
func (f *fakeEC2) CreateNetworkInterface(_ context.Context, in *ec2.CreateNetworkInterfaceInput, _ ...func(*ec2.Options)) (*ec2.CreateNetworkInterfaceOutput, error) {
	f.calls = append(f.calls, "CreateNetworkInterface")
	f.created = in
	return &ec2.CreateNetworkInterfaceOutput{NetworkInterface: &ec2types.NetworkInterface{NetworkInterfaceId: aws.String("eni-new")}}, nil
}

func (f *fakeEC2) called(name string) bool {
	for _, c := range f.calls {
		if c == name {
			return true
		}
	}
	return false
}

func TestElasticIPRelease(t *testing.T) {
	ctx := context.Background()
	free := ec2types.Address{AllocationId: aws.String("eipalloc-1"), PublicIp: aws.String("203.0.113.9")}
	attached := free
	attached.AssociationId = aws.String("eipassoc-1")

	f := &fakeEC2{addrs: []ec2types.Address{attached}}
	if r, _ := remediateElasticIP(ctx, f, "eipalloc-1", "delete", false); r.Success || f.called("ReleaseAddress") {
		t.Fatal("associated EIP must not be released")
	}
	f = &fakeEC2{addrs: []ec2types.Address{free}}
	if r, _ := remediateElasticIP(ctx, f, "eipalloc-1", "delete", true); !r.Success || f.called("ReleaseAddress") {
		t.Fatal("dry run must succeed without releasing")
	}
	r, _ := remediateElasticIP(ctx, f, "eipalloc-1", "delete", false)
	if !r.Success || !f.called("ReleaseAddress") || r.Snapshot["public_ip"] != "203.0.113.9" || r.Snapshot["reversible"] != "false" {
		t.Fatalf("unexpected release result: %+v", r)
	}
	if r, _ := remediateElasticIP(ctx, f, "eipalloc-1", "restore", false); r.Success {
		t.Fatal("restore is not a valid EIP action")
	}
}

func TestSnapshotDeleteChecksAMIs(t *testing.T) {
	ctx := context.Background()
	snap := ec2types.Snapshot{SnapshotId: aws.String("snap-1"), VolumeId: aws.String("vol-1")}

	f := &fakeEC2{snaps: []ec2types.Snapshot{snap}, images: []ec2types.Image{{ImageId: aws.String("ami-1")}}}
	if r, _ := remediateSnapshot(ctx, f, "snap-1", "delete", false); r.Success || f.called("DeleteSnapshot") {
		t.Fatal("snapshot backing an AMI must not be deleted")
	}
	f = &fakeEC2{snaps: []ec2types.Snapshot{snap}}
	if r, _ := remediateSnapshot(ctx, f, "snap-1", "delete", true); !r.Success || f.called("DeleteSnapshot") {
		t.Fatal("dry run must not delete")
	}
	r, _ := remediateSnapshot(ctx, f, "snap-1", "delete", false)
	if !r.Success || !f.called("DeleteSnapshot") || r.Snapshot["volume_id"] != "vol-1" {
		t.Fatalf("unexpected delete result: %+v", r)
	}
	if r, _ := remediateSnapshot(ctx, &fakeEC2{}, "snap-x", "delete", false); r.Success {
		t.Fatal("missing snapshot must fail")
	}
}

func TestNATGatewayDeleteAndRestore(t *testing.T) {
	ctx := context.Background()
	nat := ec2types.NatGateway{
		NatGatewayId: aws.String("nat-1"), SubnetId: aws.String("subnet-1"),
		State:               ec2types.NatGatewayStateAvailable,
		ConnectivityType:    ec2types.ConnectivityTypePublic,
		NatGatewayAddresses: []ec2types.NatGatewayAddress{{AllocationId: aws.String("eipalloc-9")}},
	}
	f := &fakeEC2{nats: []ec2types.NatGateway{nat}}
	if r, _ := remediateNATGateway(ctx, f, "nat-1", "delete", true); !r.Success || f.called("DeleteNatGateway") {
		t.Fatal("dry run must not delete")
	}
	r, _ := remediateNATGateway(ctx, f, "nat-1", "delete", false)
	if !r.Success || r.Snapshot["allocation_id"] != "eipalloc-9" || r.Snapshot["reversible"] != "true" || f.called("ReleaseAddress") {
		t.Fatalf("delete must keep the EIP allocation: %+v", r)
	}

	nat.State = ec2types.NatGatewayStatePending
	if r, _ := remediateNATGateway(ctx, &fakeEC2{nats: []ec2types.NatGateway{nat}}, "nat-1", "delete", false); r.Success {
		t.Fatal("non-available gateway must be refused")
	}

	nat.State = ec2types.NatGatewayStateDeleted
	f = &fakeEC2{nats: []ec2types.NatGateway{nat}}
	r, _ = remediateNATGateway(ctx, f, "nat-1", "restore", false)
	if !r.Success || !f.called("CreateNatGateway") || r.Snapshot["nat_gateway_id"] != "nat-new" {
		t.Fatalf("restore failed: %+v", r)
	}
	nat.State = ec2types.NatGatewayStateAvailable
	f = &fakeEC2{nats: []ec2types.NatGateway{nat}}
	if r, _ := remediateNATGateway(ctx, f, "nat-1", "restore", false); r.Success || f.called("CreateNatGateway") {
		t.Fatal("must not restore a live gateway")
	}
}

func TestNetworkInterfaceDeleteAndRestore(t *testing.T) {
	ctx := context.Background()
	eni := ec2types.NetworkInterface{
		NetworkInterfaceId: aws.String("eni-1"), SubnetId: aws.String("subnet-1"),
		PrivateIpAddress: aws.String("10.0.0.5"), Description: aws.String("orphan"),
		Status:        ec2types.NetworkInterfaceStatusAvailable,
		InterfaceType: ec2types.NetworkInterfaceTypeInterface,
		Groups:        []ec2types.GroupIdentifier{{GroupId: aws.String("sg-1")}, {GroupId: aws.String("sg-2")}},
	}
	f := &fakeEC2{enis: []ec2types.NetworkInterface{eni}}
	r, _ := remediateNetworkInterface(ctx, f, "eni-1", "delete", false, nil)
	if !r.Success || !f.called("DeleteNetworkInterface") || r.Snapshot["security_group_ids"] != "sg-1,sg-2" {
		t.Fatalf("delete failed: %+v", r)
	}

	attached := eni
	attached.Status = ec2types.NetworkInterfaceStatusInUse
	attached.Attachment = &ec2types.NetworkInterfaceAttachment{}
	f = &fakeEC2{enis: []ec2types.NetworkInterface{attached}}
	if r, _ := remediateNetworkInterface(ctx, f, "eni-1", "delete", false, nil); r.Success || f.called("DeleteNetworkInterface") {
		t.Fatal("attached ENI must be refused")
	}
	managed := eni
	managed.InterfaceType = ec2types.NetworkInterfaceTypeNatGateway
	f = &fakeEC2{enis: []ec2types.NetworkInterface{managed}}
	if r, _ := remediateNetworkInterface(ctx, f, "eni-1", "delete", false, nil); r.Success || f.called("DeleteNetworkInterface") {
		t.Fatal("service-managed ENI must be refused")
	}

	f = &fakeEC2{}
	r, _ = remediateNetworkInterface(ctx, f, "eni-1", "restore", false, map[string]string{
		"subnet_id": "subnet-1", "private_ip": "10.0.0.5", "security_group_ids": "sg-1,sg-2", "description": "orphan",
	})
	if !r.Success || f.created == nil || len(f.created.Groups) != 2 || r.Snapshot["eni_id"] != "eni-new" {
		t.Fatalf("restore failed: %+v", r)
	}
	if r, _ := remediateNetworkInterface(ctx, &fakeEC2{}, "eni-1", "restore", false, nil); r.Success {
		t.Fatal("restore without snapshot must fail")
	}
}

type fakeELB struct {
	lb         elbtypes.LoadBalancer
	protected  bool
	targets    int
	deleteCall bool
}

func (f *fakeELB) DescribeLoadBalancers(context.Context, *elbv2.DescribeLoadBalancersInput, ...func(*elbv2.Options)) (*elbv2.DescribeLoadBalancersOutput, error) {
	return &elbv2.DescribeLoadBalancersOutput{LoadBalancers: []elbtypes.LoadBalancer{f.lb}}, nil
}
func (f *fakeELB) DescribeLoadBalancerAttributes(context.Context, *elbv2.DescribeLoadBalancerAttributesInput, ...func(*elbv2.Options)) (*elbv2.DescribeLoadBalancerAttributesOutput, error) {
	v := "false"
	if f.protected {
		v = "true"
	}
	return &elbv2.DescribeLoadBalancerAttributesOutput{Attributes: []elbtypes.LoadBalancerAttribute{{Key: aws.String("deletion_protection.enabled"), Value: aws.String(v)}}}, nil
}
func (f *fakeELB) DescribeTargetGroups(context.Context, *elbv2.DescribeTargetGroupsInput, ...func(*elbv2.Options)) (*elbv2.DescribeTargetGroupsOutput, error) {
	return &elbv2.DescribeTargetGroupsOutput{TargetGroups: []elbtypes.TargetGroup{{TargetGroupArn: aws.String("tg-arn"), TargetGroupName: aws.String("tg")}}}, nil
}
func (f *fakeELB) DescribeTargetHealth(context.Context, *elbv2.DescribeTargetHealthInput, ...func(*elbv2.Options)) (*elbv2.DescribeTargetHealthOutput, error) {
	return &elbv2.DescribeTargetHealthOutput{TargetHealthDescriptions: make([]elbtypes.TargetHealthDescription, f.targets)}, nil
}
func (f *fakeELB) DeleteLoadBalancer(context.Context, *elbv2.DeleteLoadBalancerInput, ...func(*elbv2.Options)) (*elbv2.DeleteLoadBalancerOutput, error) {
	f.deleteCall = true
	return &elbv2.DeleteLoadBalancerOutput{}, nil
}

func TestLoadBalancerDeleteGuards(t *testing.T) {
	ctx := context.Background()
	lb := elbtypes.LoadBalancer{LoadBalancerArn: aws.String("lb-arn"), Scheme: elbtypes.LoadBalancerSchemeEnumInternetFacing, Type: elbtypes.LoadBalancerTypeEnumApplication}

	f := &fakeELB{lb: lb, protected: true}
	if r, _ := remediateLoadBalancer(ctx, f, "web", "delete", false); r.Success || f.deleteCall {
		t.Fatal("delete-protected LB must be refused")
	}
	f = &fakeELB{lb: lb, targets: 2}
	if r, _ := remediateLoadBalancer(ctx, f, "web", "delete", false); r.Success || f.deleteCall {
		t.Fatal("LB with registered targets must be refused")
	}
	f = &fakeELB{lb: lb}
	if r, _ := remediateLoadBalancer(ctx, f, "web", "delete", true); !r.Success || f.deleteCall {
		t.Fatal("dry run must not delete")
	}
	r, _ := remediateLoadBalancer(ctx, f, "web", "delete", false)
	if !r.Success || !f.deleteCall || r.Snapshot["load_balancer_arn"] != "lb-arn" || r.Snapshot["reversible"] != "false" {
		t.Fatalf("delete failed: %+v", r)
	}
	if r, _ := remediateLoadBalancer(ctx, f, "web", "stop", false); r.Success {
		t.Fatal("unknown action must be refused")
	}
}
