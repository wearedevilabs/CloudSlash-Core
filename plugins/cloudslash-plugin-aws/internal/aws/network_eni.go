// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package aws

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

// ENIClient is the part of the EC2 API the ENI scanner needs.
type ENIClient interface {
	DescribeNetworkInterfaces(ctx context.Context, params *ec2.DescribeNetworkInterfacesInput, optFns ...func(*ec2.Options)) (*ec2.DescribeNetworkInterfacesOutput, error)
}

// ENIScanner discovers elastic network interfaces so detached, orphaned ones
// can be flagged.
type ENIScanner struct {
	Client ENIClient
	Graph  *Collector
	Region string
}

func NewENIScanner(cfg aws.Config, g *Collector) *ENIScanner {
	return &ENIScanner{Client: ec2.NewFromConfig(cfg), Graph: g, Region: cfg.Region}
}

// ScanInterfaces records every ENI. An interface is Orphaned when it is
// available (not attached) and is a plain interface rather than one owned by
// an AWS service such as a NAT gateway, endpoint, Lambda or load balancer.
func (s *ENIScanner) ScanInterfaces(ctx context.Context) error {
	p := ec2.NewDescribeNetworkInterfacesPaginator(s.Client, &ec2.DescribeNetworkInterfacesInput{})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return fmt.Errorf("failed to describe network interfaces: %w", err)
		}
		for _, eni := range page.NetworkInterfaces {
			id := aws.ToString(eni.NetworkInterfaceId)
			managed := eni.RequesterManaged != nil && *eni.RequesterManaged
			plain := eni.InterfaceType == types.NetworkInterfaceTypeInterface && !managed
			orphaned := plain && eni.Status == types.NetworkInterfaceStatusAvailable && eni.Attachment == nil

			props := map[string]interface{}{
				"Service":        "ENI",
				"State":          string(eni.Status),
				"InterfaceType":  string(eni.InterfaceType),
				"VpcId":          aws.ToString(eni.VpcId),
				"SubnetId":       aws.ToString(eni.SubnetId),
				"PrivateIp":      aws.ToString(eni.PrivateIpAddress),
				"Description":    aws.ToString(eni.Description),
				"Attached":       eni.Attachment != nil,
				"ServiceManaged": !plain,
				"Orphaned":       orphaned,
				"Tags":           parseTags(eni.TagSet),
			}
			s.Graph.AddNode(toCRN(s.Region, "current", "ec2", "eni", id), props)
		}
	}
	return nil
}
