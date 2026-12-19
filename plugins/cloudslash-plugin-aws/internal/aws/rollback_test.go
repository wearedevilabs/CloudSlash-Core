// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package aws

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

// The core's `cs revert` replays a capsule using either the snapshot's
// rollback_action or the generic verb "rollback"/"restore" plus original_action.
// Both routes must land on an action this plugin accepts, or the undo is a lie.
func TestRevertVerbsResolveToAcceptedActions(t *testing.T) {
	cases := []struct {
		service, typ, original, want string
	}{
		{"ec2", "instance", "stop", "start"},
		{"rds", "db-instance", "stop", "start"},
		{"ec2", "volume", "delete", "restore"},
		{"ec2", "natgateway", "delete", "restore"},
		{"ec2", "eni", "delete", "restore"},
		{"ec2", "instance", "terminate", "irreversible"},
		{"ec2", "eip", "delete", "irreversible"},
		{"ec2", "snapshot", "delete", "irreversible"},
		{"elbv2", "loadbalancer", "delete", "irreversible"},
	}
	for _, tc := range cases {
		for _, verb := range []string{"rollback", "restore"} {
			got := resolveRollbackAction(tc.service, tc.typ, verb, map[string]string{"original_action": tc.original})
			if got != tc.want {
				t.Errorf("%s/%s %s after %s = %q, want %q", tc.service, tc.typ, verb, tc.original, got, tc.want)
			}
			if tc.want != "irreversible" {
				if err := validateRemediationAction(tc.service, tc.typ, got); err != nil {
					t.Errorf("resolved action rejected: %v", err)
				}
			}
		}
	}
	if resolveRollbackAction("ec2", "natgateway", "delete", nil) != "delete" {
		t.Error("forward actions must pass through unchanged")
	}
}

func TestDeleteSnapshotsAdvertiseAcceptedRollbackAction(t *testing.T) {
	ctx := context.Background()
	nat := ec2types.NatGateway{NatGatewayId: aws.String("nat-1"), SubnetId: aws.String("s"), State: ec2types.NatGatewayStateAvailable}
	r, _ := remediateNATGateway(ctx, &fakeEC2{nats: []ec2types.NatGateway{nat}}, "nat-1", "delete", false)
	if v := r.Snapshot["rollback_action"]; validateRemediationAction("ec2", "natgateway", v) != nil {
		t.Errorf("nat rollback_action %q not accepted", v)
	}
	eni := ec2types.NetworkInterface{NetworkInterfaceId: aws.String("eni-1"), Status: ec2types.NetworkInterfaceStatusAvailable, InterfaceType: ec2types.NetworkInterfaceTypeInterface}
	r, _ = remediateNetworkInterface(ctx, &fakeEC2{enis: []ec2types.NetworkInterface{eni}}, "eni-1", "delete", false, nil)
	if v := r.Snapshot["rollback_action"]; validateRemediationAction("ec2", "eni", v) != nil {
		t.Errorf("eni rollback_action %q not accepted", v)
	}
	for _, v := range []string{"start", "restore"} {
		if validateRemediationAction("ec2", "instance", "start") != nil || validateRemediationAction("ec2", "volume", "restore") != nil {
			t.Errorf("verb %s not accepted", v)
		}
	}
}

type fakeVolAPI struct {
	snaps   []ec2types.Snapshot
	created *ec2.CreateVolumeInput
}

func (f *fakeVolAPI) DescribeSnapshots(context.Context, *ec2.DescribeSnapshotsInput, ...func(*ec2.Options)) (*ec2.DescribeSnapshotsOutput, error) {
	return &ec2.DescribeSnapshotsOutput{Snapshots: f.snaps}, nil
}
func (f *fakeVolAPI) CreateVolume(_ context.Context, in *ec2.CreateVolumeInput, _ ...func(*ec2.Options)) (*ec2.CreateVolumeOutput, error) {
	f.created = in
	return &ec2.CreateVolumeOutput{VolumeId: aws.String("vol-new")}, nil
}

func TestRestoreEBSVolumeFromSafetySnapshot(t *testing.T) {
	ctx := context.Background()
	snap := map[string]string{"snapshot_id": "snap-1", "availability_zone": "us-east-1a", "volume_type": "gp3"}
	done := ec2types.Snapshot{SnapshotId: aws.String("snap-1"), State: ec2types.SnapshotStateCompleted}

	f := &fakeVolAPI{snaps: []ec2types.Snapshot{done}}
	if r, _ := restoreEBSVolume(ctx, f, snap, true); !r.Success || f.created != nil {
		t.Fatal("dry run must not create")
	}
	r, _ := restoreEBSVolume(ctx, f, snap, false)
	if !r.Success || f.created == nil || aws.ToString(f.created.AvailabilityZone) != "us-east-1a" || f.created.VolumeType != ec2types.VolumeTypeGp3 || r.Snapshot["volume_id"] != "vol-new" {
		t.Fatalf("restore failed: %+v %+v", r, f.created)
	}
	pending := done
	pending.State = ec2types.SnapshotStatePending
	if r, _ := restoreEBSVolume(ctx, &fakeVolAPI{snaps: []ec2types.Snapshot{pending}}, snap, false); r.Success {
		t.Fatal("incomplete snapshot must be refused")
	}
	if r, _ := restoreEBSVolume(ctx, f, nil, false); r.Success {
		t.Fatal("missing capsule data must be refused")
	}
}
