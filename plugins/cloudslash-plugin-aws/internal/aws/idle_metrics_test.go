// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package aws

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	cwtypes "github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
)

type fakeMetrics struct {
	values []float64
	err    error
	last   *cloudwatch.GetMetricDataInput
}

func (f *fakeMetrics) GetMetricData(_ context.Context, in *cloudwatch.GetMetricDataInput, _ ...func(*cloudwatch.Options)) (*cloudwatch.GetMetricDataOutput, error) {
	f.last = in
	if f.err != nil {
		return nil, f.err
	}
	return &cloudwatch.GetMetricDataOutput{MetricDataResults: []cwtypes.MetricDataResult{{Values: f.values}}}, nil
}

func TestNATTrafficMetric(t *testing.T) {
	cases := []struct {
		name   string
		m      *fakeMetrics
		want   float64
		hasKey bool
	}{
		{"idle gateway has no datapoints", &fakeMetrics{}, 0, true},
		{"busy gateway sums days", &fakeMetrics{values: []float64{100, 250, 50}}, 400, true},
		{"api error leaves property unset so the idle rule cannot fire", &fakeMetrics{err: errors.New("denied")}, 0, false},
	}
	for _, tc := range cases {
		c := NewCollector()
		crn := toCRN("us-east-1", "current", "ec2", "natgateway", "nat-1")
		c.AddNode(crn, map[string]interface{}{"Service": "NATGateway"})
		s := &NATScanner{CWClient: tc.m, Graph: c, Region: "us-east-1"}
		s.checkTraffic(context.Background(), "nat-1", nil)
		got, ok := c.GetNode(crn).Properties["SumConnections7d"]
		if ok != tc.hasKey || (ok && got.(float64) != tc.want) {
			t.Errorf("%s: got %v (set=%v), want %v (set=%v)", tc.name, got, ok, tc.want, tc.hasKey)
		}
		if tc.m.last != nil {
			d := tc.m.last.MetricDataQueries[0].MetricStat.Metric
			if *d.Namespace != "AWS/NATGateway" || *d.Dimensions[0].Value != "nat-1" {
				t.Errorf("%s: wrong metric query %+v", tc.name, d)
			}
		}
	}
}

func TestALBRequestMetric(t *testing.T) {
	arn := "arn:aws:elasticloadbalancing:us-east-1:123456789012:loadbalancer/app/web/50dc6c495c0c9188"
	cases := []struct {
		name   string
		m      *fakeMetrics
		want   float64
		hasKey bool
	}{
		{"idle", &fakeMetrics{}, 0, true},
		{"busy", &fakeMetrics{values: []float64{10, 20}}, 30, true},
		{"api error", &fakeMetrics{err: errors.New("denied")}, 0, false},
	}
	for _, tc := range cases {
		c := NewCollector()
		crn := toCRN("us-east-1", "current", "elbv2", "loadbalancer", "web")
		c.AddNode(crn, map[string]interface{}{"Service": "ALB"})
		s := &ALBScanner{CWClient: tc.m, Graph: c, Region: "us-east-1"}
		s.checkRequests(context.Background(), arn, crn, nil)
		got, ok := c.GetNode(crn).Properties["SumRequests7d"]
		if ok != tc.hasKey || (ok && got.(float64) != tc.want) {
			t.Errorf("%s: got %v (set=%v), want %v (set=%v)", tc.name, got, ok, tc.want, tc.hasKey)
		}
		if tc.m.last != nil {
			dim := tc.m.last.MetricDataQueries[0].MetricStat.Metric.Dimensions[0]
			if *dim.Value != "app/web/50dc6c495c0c9188" {
				t.Errorf("%s: LoadBalancer dimension = %s", tc.name, *dim.Value)
			}
		}
	}
}
