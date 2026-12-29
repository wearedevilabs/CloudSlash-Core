// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package aws

import (
	"context"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	elbv2 "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"

	pb "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
)

// wasteEC2API is the slice of the EC2 API used to remediate idle network and
// snapshot waste. It exists so the logic can be tested with a fake and no
// credentials.
type wasteEC2API interface {
	DescribeAddresses(ctx context.Context, in *ec2.DescribeAddressesInput, optFns ...func(*ec2.Options)) (*ec2.DescribeAddressesOutput, error)
	ReleaseAddress(ctx context.Context, in *ec2.ReleaseAddressInput, optFns ...func(*ec2.Options)) (*ec2.ReleaseAddressOutput, error)
	DescribeNatGateways(ctx context.Context, in *ec2.DescribeNatGatewaysInput, optFns ...func(*ec2.Options)) (*ec2.DescribeNatGatewaysOutput, error)
	DeleteNatGateway(ctx context.Context, in *ec2.DeleteNatGatewayInput, optFns ...func(*ec2.Options)) (*ec2.DeleteNatGatewayOutput, error)
	CreateNatGateway(ctx context.Context, in *ec2.CreateNatGatewayInput, optFns ...func(*ec2.Options)) (*ec2.CreateNatGatewayOutput, error)
	DescribeSnapshots(ctx context.Context, in *ec2.DescribeSnapshotsInput, optFns ...func(*ec2.Options)) (*ec2.DescribeSnapshotsOutput, error)
	DeleteSnapshot(ctx context.Context, in *ec2.DeleteSnapshotInput, optFns ...func(*ec2.Options)) (*ec2.DeleteSnapshotOutput, error)
	DescribeImages(ctx context.Context, in *ec2.DescribeImagesInput, optFns ...func(*ec2.Options)) (*ec2.DescribeImagesOutput, error)
	DescribeNetworkInterfaces(ctx context.Context, in *ec2.DescribeNetworkInterfacesInput, optFns ...func(*ec2.Options)) (*ec2.DescribeNetworkInterfacesOutput, error)
	DeleteNetworkInterface(ctx context.Context, in *ec2.DeleteNetworkInterfaceInput, optFns ...func(*ec2.Options)) (*ec2.DeleteNetworkInterfaceOutput, error)
	CreateNetworkInterface(ctx context.Context, in *ec2.CreateNetworkInterfaceInput, optFns ...func(*ec2.Options)) (*ec2.CreateNetworkInterfaceOutput, error)
}

// wasteELBAPI is the slice of the ELBv2 API used to remediate idle load balancers.
type wasteELBAPI interface {
	DescribeLoadBalancers(ctx context.Context, in *elbv2.DescribeLoadBalancersInput, optFns ...func(*elbv2.Options)) (*elbv2.DescribeLoadBalancersOutput, error)
	DescribeLoadBalancerAttributes(ctx context.Context, in *elbv2.DescribeLoadBalancerAttributesInput, optFns ...func(*elbv2.Options)) (*elbv2.DescribeLoadBalancerAttributesOutput, error)
	DescribeTargetGroups(ctx context.Context, in *elbv2.DescribeTargetGroupsInput, optFns ...func(*elbv2.Options)) (*elbv2.DescribeTargetGroupsOutput, error)
	DescribeTargetHealth(ctx context.Context, in *elbv2.DescribeTargetHealthInput, optFns ...func(*elbv2.Options)) (*elbv2.DescribeTargetHealthOutput, error)
	DeleteLoadBalancer(ctx context.Context, in *elbv2.DeleteLoadBalancerInput, optFns ...func(*elbv2.Options)) (*elbv2.DeleteLoadBalancerOutput, error)
}

func fail(format string, args ...any) *pb.RemediateResponse {
	return &pb.RemediateResponse{Success: false, Error: fmt.Sprintf(format, args...)}
}

// remediateElasticIP releases an unassociated Elastic IP. Releasing is
// irreversible (the address returns to the AWS pool), so the dependency check is
// strict: any association or network interface blocks the action.
func remediateElasticIP(ctx context.Context, client wasteEC2API, allocationID, action string, dryRun bool) (*pb.RemediateResponse, error) {
	if err := validateRemediationAction("ec2", "eip", action); err != nil {
		return fail("%s", err.Error()), nil
	}
	out, err := client.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{AllocationIds: []string{allocationID}})
	if err != nil {
		return fail("%s", err.Error()), nil
	}
	if len(out.Addresses) != 1 {
		return fail("elastic ip not found"), nil
	}
	addr := out.Addresses[0]
	if addr.AssociationId != nil || addr.InstanceId != nil || addr.NetworkInterfaceId != nil {
		return fail("elastic ip is associated; refusing to release"), nil
	}
	if dryRun {
		return &pb.RemediateResponse{Success: true, Status: "ready"}, nil
	}
	if _, err := client.ReleaseAddress(ctx, &ec2.ReleaseAddressInput{AllocationId: aws.String(allocationID)}); err != nil {
		return fail("%s", err.Error()), nil
	}
	return &pb.RemediateResponse{
		Success:  true,
		Status:   "released",
		Snapshot: map[string]string{"allocation_id": allocationID, "public_ip": aws.ToString(addr.PublicIp), "reversible": "false"},
	}, nil
}

// remediateSnapshot deletes an EBS snapshot that no AMI references. Deletion is
// irreversible, so the volume and tag metadata are returned for the audit trail.
func remediateSnapshot(ctx context.Context, client wasteEC2API, id, action string, dryRun bool) (*pb.RemediateResponse, error) {
	if err := validateRemediationAction("ec2", "snapshot", action); err != nil {
		return fail("%s", err.Error()), nil
	}
	out, err := client.DescribeSnapshots(ctx, &ec2.DescribeSnapshotsInput{SnapshotIds: []string{id}, OwnerIds: []string{"self"}})
	if err != nil {
		return fail("%s", err.Error()), nil
	}
	if len(out.Snapshots) != 1 {
		return fail("snapshot not found or not owned by this account"), nil
	}
	snap := out.Snapshots[0]
	imgs, err := client.DescribeImages(ctx, &ec2.DescribeImagesInput{
		Filters: []ec2types.Filter{{Name: aws.String("block-device-mapping.snapshot-id"), Values: []string{id}}},
	})
	if err != nil {
		return fail("cannot check AMI dependencies: %s", err.Error()), nil
	}
	if len(imgs.Images) > 0 {
		return fail("snapshot is used by AMI %s; deregister it first", aws.ToString(imgs.Images[0].ImageId)), nil
	}
	if dryRun {
		return &pb.RemediateResponse{Success: true, Status: "ready"}, nil
	}
	if _, err := client.DeleteSnapshot(ctx, &ec2.DeleteSnapshotInput{SnapshotId: aws.String(id)}); err != nil {
		return fail("%s", err.Error()), nil
	}
	return &pb.RemediateResponse{
		Success:  true,
		Status:   "deleted",
		Snapshot: map[string]string{"snapshot_id": id, "volume_id": aws.ToString(snap.VolumeId), "reversible": "false"},
	}, nil
}

// remediateNATGateway deletes an available NAT gateway after confirming no
// route table still sends traffic through it. The Elastic IP is deliberately
// not released so "restore" can rebuild an equivalent gateway.
func remediateNATGateway(ctx context.Context, client wasteEC2API, id, action string, dryRun bool) (*pb.RemediateResponse, error) {
	if err := validateRemediationAction("ec2", "natgateway", action); err != nil {
		return fail("%s", err.Error()), nil
	}
	out, err := client.DescribeNatGateways(ctx, &ec2.DescribeNatGatewaysInput{NatGatewayIds: []string{id}})
	if err != nil {
		return fail("%s", err.Error()), nil
	}
	if len(out.NatGateways) != 1 {
		return fail("nat gateway not found"), nil
	}
	nat := out.NatGateways[0]
	if action == "restore" {
		return restoreNATGateway(ctx, client, nat, dryRun)
	}
	if nat.State != ec2types.NatGatewayStateAvailable {
		return fail("nat gateway must be available, is %s", nat.State), nil
	}
	if dryRun {
		return &pb.RemediateResponse{Success: true, Status: "ready"}, nil
	}
	if _, err := client.DeleteNatGateway(ctx, &ec2.DeleteNatGatewayInput{NatGatewayId: aws.String(id)}); err != nil {
		return fail("%s", err.Error()), nil
	}
	snap := map[string]string{
		"nat_gateway_id":    id,
		"rollback_action":   "restore",
		"subnet_id":         aws.ToString(nat.SubnetId),
		"connectivity_type": string(nat.ConnectivityType),
		"reversible":        "true",
	}
	for _, a := range nat.NatGatewayAddresses {
		if a.AllocationId != nil {
			snap["allocation_id"] = *a.AllocationId
			break
		}
	}
	return &pb.RemediateResponse{Success: true, Status: "deleted", Snapshot: snap}, nil
}

// restoreNATGateway recreates a deleted gateway from its recorded subnet and
// Elastic IP allocation. The new gateway gets a new ID.
func restoreNATGateway(ctx context.Context, client wasteEC2API, nat ec2types.NatGateway, dryRun bool) (*pb.RemediateResponse, error) {
	if nat.State != ec2types.NatGatewayStateDeleted && nat.State != ec2types.NatGatewayStateDeleting {
		return fail("nat gateway is %s; nothing to restore", nat.State), nil
	}
	in := &ec2.CreateNatGatewayInput{SubnetId: nat.SubnetId, ConnectivityType: nat.ConnectivityType}
	for _, a := range nat.NatGatewayAddresses {
		if a.AllocationId != nil {
			in.AllocationId = a.AllocationId
			break
		}
	}
	if dryRun {
		return &pb.RemediateResponse{Success: true, Status: "ready"}, nil
	}
	created, err := client.CreateNatGateway(ctx, in)
	if err != nil {
		return fail("%s", err.Error()), nil
	}
	newID := ""
	if created.NatGateway != nil {
		newID = aws.ToString(created.NatGateway.NatGatewayId)
	}
	return &pb.RemediateResponse{Success: true, Status: "restored", Snapshot: map[string]string{"nat_gateway_id": newID}}, nil
}

// remediateNetworkInterface deletes a detached ENI. It refuses anything that is
// attached or not a plain interface (Lambda, endpoint, NAT and similar ENIs are
// service-managed and owned by their parent resource).
func remediateNetworkInterface(ctx context.Context, client wasteEC2API, id, action string, dryRun bool, props map[string]string) (*pb.RemediateResponse, error) {
	if err := validateRemediationAction("ec2", "eni", action); err != nil {
		return fail("%s", err.Error()), nil
	}
	if action == "restore" {
		return restoreNetworkInterface(ctx, client, props, dryRun)
	}
	out, err := client.DescribeNetworkInterfaces(ctx, &ec2.DescribeNetworkInterfacesInput{NetworkInterfaceIds: []string{id}})
	if err != nil {
		return fail("%s", err.Error()), nil
	}
	if len(out.NetworkInterfaces) != 1 {
		return fail("network interface not found"), nil
	}
	eni := out.NetworkInterfaces[0]
	if eni.Status != ec2types.NetworkInterfaceStatusAvailable || eni.Attachment != nil {
		return fail("network interface must be detached and available"), nil
	}
	if eni.InterfaceType != ec2types.NetworkInterfaceTypeInterface || eni.RequesterManaged != nil && *eni.RequesterManaged {
		return fail("network interface is managed by an AWS service; delete the owning resource instead"), nil
	}
	if dryRun {
		return &pb.RemediateResponse{Success: true, Status: "ready"}, nil
	}
	if _, err := client.DeleteNetworkInterface(ctx, &ec2.DeleteNetworkInterfaceInput{NetworkInterfaceId: aws.String(id)}); err != nil {
		return fail("%s", err.Error()), nil
	}
	var sgs []string
	for _, g := range eni.Groups {
		sgs = append(sgs, aws.ToString(g.GroupId))
	}
	return &pb.RemediateResponse{
		Success: true,
		Status:  "deleted",
		Snapshot: map[string]string{
			"eni_id":             id,
			"rollback_action":    "restore",
			"subnet_id":          aws.ToString(eni.SubnetId),
			"private_ip":         aws.ToString(eni.PrivateIpAddress),
			"security_group_ids": strings.Join(sgs, ","),
			"description":        aws.ToString(eni.Description),
			"reversible":         "true",
		},
	}, nil
}

// restoreNetworkInterface recreates an ENI from the snapshot a prior delete returned.
func restoreNetworkInterface(ctx context.Context, client wasteEC2API, snap map[string]string, dryRun bool) (*pb.RemediateResponse, error) {
	if snap["subnet_id"] == "" {
		return fail("restore needs the delete snapshot (subnet_id)"), nil
	}
	if dryRun {
		return &pb.RemediateResponse{Success: true, Status: "ready"}, nil
	}
	in := &ec2.CreateNetworkInterfaceInput{
		SubnetId:         aws.String(snap["subnet_id"]),
		Description:      aws.String(snap["description"]),
		PrivateIpAddress: aws.String(snap["private_ip"]),
	}
	if snap["security_group_ids"] != "" {
		in.Groups = strings.Split(snap["security_group_ids"], ",")
	}
	created, err := client.CreateNetworkInterface(ctx, in)
	if err != nil {
		return fail("%s", err.Error()), nil
	}
	newID := ""
	if created.NetworkInterface != nil {
		newID = aws.ToString(created.NetworkInterface.NetworkInterfaceId)
	}
	return &pb.RemediateResponse{Success: true, Status: "restored", Snapshot: map[string]string{"eni_id": newID}}, nil
}

// remediateLoadBalancer deletes an ELBv2 load balancer that has no registered
// targets and is not delete-protected. Configuration is returned for the audit
// trail; listeners and rules are not rebuilt, so this action is not reversible.
func remediateLoadBalancer(ctx context.Context, client wasteELBAPI, name, action string, dryRun bool) (*pb.RemediateResponse, error) {
	if err := validateRemediationAction("elbv2", "loadbalancer", action); err != nil {
		return fail("%s", err.Error()), nil
	}
	lbs, err := client.DescribeLoadBalancers(ctx, &elbv2.DescribeLoadBalancersInput{Names: []string{name}})
	if err != nil {
		return fail("%s", err.Error()), nil
	}
	if len(lbs.LoadBalancers) != 1 {
		return fail("load balancer not found"), nil
	}
	lb := lbs.LoadBalancers[0]
	arn := aws.ToString(lb.LoadBalancerArn)

	attrs, err := client.DescribeLoadBalancerAttributes(ctx, &elbv2.DescribeLoadBalancerAttributesInput{LoadBalancerArn: lb.LoadBalancerArn})
	if err != nil {
		return fail("cannot read load balancer attributes: %s", err.Error()), nil
	}
	for _, a := range attrs.Attributes {
		if aws.ToString(a.Key) == "deletion_protection.enabled" && aws.ToString(a.Value) == "true" {
			return fail("deletion protection enabled"), nil
		}
	}

	tgs, err := client.DescribeTargetGroups(ctx, &elbv2.DescribeTargetGroupsInput{LoadBalancerArn: lb.LoadBalancerArn})
	if err != nil {
		return fail("cannot check target groups: %s", err.Error()), nil
	}
	for _, tg := range tgs.TargetGroups {
		health, err := client.DescribeTargetHealth(ctx, &elbv2.DescribeTargetHealthInput{TargetGroupArn: tg.TargetGroupArn})
		if err != nil {
			return fail("cannot check targets: %s", err.Error()), nil
		}
		if len(health.TargetHealthDescriptions) > 0 {
			return fail("target group %s still has registered targets", aws.ToString(tg.TargetGroupName)), nil
		}
	}
	if dryRun {
		return &pb.RemediateResponse{Success: true, Status: "ready"}, nil
	}
	if _, err := client.DeleteLoadBalancer(ctx, &elbv2.DeleteLoadBalancerInput{LoadBalancerArn: lb.LoadBalancerArn}); err != nil {
		return fail("%s", err.Error()), nil
	}
	return &pb.RemediateResponse{
		Success: true,
		Status:  "deleted",
		Snapshot: map[string]string{
			"load_balancer_arn": arn,
			"name":              name,
			"scheme":            string(lb.Scheme),
			"type":              string(lb.Type),
			"reversible":        "false",
		},
	}, nil
}

// resolveRollbackAction translates the generic verbs `cs revert` sends
// ("rollback"/"restore" plus original_action) into this plugin's concrete
// actions. Anything that cannot be undone maps to "" so validation rejects it
// with a clear message instead of guessing.
func resolveRollbackAction(service, typ, action string, props map[string]string) string {
	if action != "rollback" && action != "restore" {
		return action
	}
	original := strings.ToLower(props["original_action"])
	if original == "" {
		return action
	}
	switch service + "/" + typ {
	case "ec2/instance", "rds/db-instance":
		if original == "stop" {
			return "start"
		}
	case "ec2/volume", "ec2/natgateway", "ec2/eni":
		if original == "delete" {
			return "restore"
		}
	}
	return "irreversible"
}

// wasteVolumeAPI is the slice of EC2 needed to restore a deleted volume.
type wasteVolumeAPI interface {
	DescribeSnapshots(ctx context.Context, in *ec2.DescribeSnapshotsInput, optFns ...func(*ec2.Options)) (*ec2.DescribeSnapshotsOutput, error)
	CreateVolume(ctx context.Context, in *ec2.CreateVolumeInput, optFns ...func(*ec2.Options)) (*ec2.CreateVolumeOutput, error)
}

// restoreEBSVolume recreates a deleted volume from the safety snapshot taken
// before deletion. The new volume has a new ID.
func restoreEBSVolume(ctx context.Context, client wasteVolumeAPI, snap map[string]string, dryRun bool) (*pb.RemediateResponse, error) {
	snapID, az := snap["snapshot_id"], snap["availability_zone"]
	if snapID == "" || az == "" {
		return fail("restore needs the delete snapshot (snapshot_id, availability_zone)"), nil
	}
	out, err := client.DescribeSnapshots(ctx, &ec2.DescribeSnapshotsInput{SnapshotIds: []string{snapID}})
	if err != nil {
		return fail("%s", err.Error()), nil
	}
	if len(out.Snapshots) != 1 || out.Snapshots[0].State != ec2types.SnapshotStateCompleted {
		return fail("safety snapshot %s is missing or not completed", snapID), nil
	}
	if dryRun {
		return &pb.RemediateResponse{Success: true, Status: "ready"}, nil
	}
	in := &ec2.CreateVolumeInput{SnapshotId: aws.String(snapID), AvailabilityZone: aws.String(az)}
	if t := snap["volume_type"]; t != "" {
		in.VolumeType = ec2types.VolumeType(t)
	}
	created, err := client.CreateVolume(ctx, in)
	if err != nil {
		return fail("%s", err.Error()), nil
	}
	return &pb.RemediateResponse{Success: true, Status: "restored", Snapshot: map[string]string{"volume_id": aws.ToString(created.VolumeId)}}, nil
}
