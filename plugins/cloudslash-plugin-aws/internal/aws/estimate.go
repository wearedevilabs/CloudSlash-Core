// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package aws

import "fmt"

// Fallback list prices (USD, us-east-1) used to estimate monthly waste when the
// engine has no live price. They are estimates, not a bill.
const (
	hoursPerMonth     = 730.0
	natHourly         = 0.045
	eipIdleHourly     = 0.005
	albHourly         = 0.0225
	snapshotGBMonth   = 0.05
	defaultEBSGBMonth = 0.10
)

var ebsGBMonth = map[string]float64{
	"gp2": 0.10, "gp3": 0.08, "io1": 0.125, "io2": 0.125,
	"st1": 0.045, "sc1": 0.015, "standard": 0.05,
}

func toFloat(v interface{}) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case float32:
		return float64(n)
	case int:
		return float64(n)
	case int32:
		return float64(n)
	case int64:
		return float64(n)
	}
	return 0
}

func volumeMonthlyCost(props map[string]interface{}) float64 {
	price, ok := ebsGBMonth[fmt.Sprint(props["VolumeType"])]
	if !ok {
		price = defaultEBSGBMonth
	}
	return toFloat(props["Size"]) * price
}

// FinalizeWaste derives cross-resource facts and cost estimates after all
// scanners ran. It sets Node.Cost where a scanner did not, marks snapshots that
// back an AMI, and costs stopped instances by the EBS volumes they still hold.
func FinalizeWaste(c *Collector) {
	usedSnapshots := map[string]bool{}
	stoppedEBS := map[string]float64{}

	for _, e := range c.edges {
		if e.Type == EdgeTypeContains {
			if src := c.byCRN[e.Source]; src != nil && src.Properties["State"] != nil {
				if _, isImage := src.Properties["Name"]; isImage {
					usedSnapshots[e.Target] = true
				}
			}
		}
		if e.Type == EdgeTypeAttachedTo {
			if vol, inst := c.byCRN[e.Source], c.byCRN[e.Target]; vol != nil && inst != nil {
				if inst.Properties["State"] == "stopped" {
					stoppedEBS[e.Target] += volumeMonthlyCost(vol.Properties)
				}
			}
		}
	}

	for crn, n := range c.byCRN {
		if n.Cost != 0 {
			continue
		}
		switch {
		case n.Properties["Service"] == "NATGateway":
			n.Cost = natHourly * hoursPerMonth
		case n.Properties["Service"] == "EIP" && n.Properties["AssociationId"] == nil:
			n.Cost = eipIdleHourly * hoursPerMonth
		case n.Properties["Service"] == "ALB":
			n.Cost = albHourly * hoursPerMonth
		case n.Properties["VolumeType"] != nil && n.Properties["Size"] != nil:
			n.Cost = volumeMonthlyCost(n.Properties)
		case n.Properties["VolumeSize"] != nil && n.Properties["VolumeId"] != nil:
			n.Properties["UsedByAMI"] = usedSnapshots[crn]
			n.Cost = toFloat(n.Properties["VolumeSize"]) * snapshotGBMonth
		}
		if cost, ok := stoppedEBS[crn]; ok {
			n.Cost = cost
		}
	}
}
