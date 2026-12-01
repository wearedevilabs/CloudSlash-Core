package tui

import (
	"testing"
)

// MockNodeRow for testing
type MockNodeRow struct {
	ID      string
	Name    string
	Rtype   string
	Prov    string
	Region  string
	Cost    float64
	Verdict string
	Props   interface{}
}

func TestIsWasteStatus(t *testing.T) {
	tests := []struct {
		name string
		node *NodeRow
		want string
	}{
		{
			name: "is waste",
			node: &NodeRow{
				ID:      "test-id",
				Name:    "test-resource",
				Verdict: "DELETE",
				Props: map[string]interface{}{
					"is_waste":            true,
					"data_classification": "PII",
				},
			},
			want: "Waste",
		},
		{
			name: "is PII",
			node: &NodeRow{
				ID:      "test-id",
				Name:    "test-resource",
				Verdict: "BLOCK",
				Props: map[string]interface{}{
					"data_classification": "PII",
				},
			},
			want: "PII",
		},
		{
			name: "compliance",
			node: &NodeRow{
				ID:      "test-id",
				Name:    "test-resource",
				Verdict: "FLAG",
				Props: map[string]interface{}{
					"is_waste": false,
				},
			},
			want: "Compliance",
		},
		{
			name: "nil node",
			node: nil,
			want: "Unknown",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := isWasteStatus(tt.node)
			if got != tt.want {
				t.Errorf("isWasteStatus() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDashboardModesRenderCleanly(t *testing.T) {
	d := NewDashboard()
	d.w = 112
	d.h = 30
	d.parseNodes([]map[string]interface{}{
		{
			"id":                  "crn:devi:aws:us-east-1:123456789012:ec2/vol-09a8b7c6d5e4f3210",
			"provider_type":       "aws",
			"region":              "us-east-1",
			"service":             "ec2",
			"resource_type":       "ec2/volume",
			"cost":                284.50,
			"is_waste":            true,
			"State":               "available",
			"cidr_block":          "10.24.0.0/16",
		},
		{
			"id":                  "crn:devi:k8s:us-east-1:prod-cluster:node/ip-10-24-12-90",
			"provider_type":       "k8s",
			"region":              "us-east-1",
			"service":             "core",
			"resource_type":       "core/node",
			"cost":                640.00,
			"is_waste":            true,
			"lifecycle":           "spot",
			"api_error_rate":      0.22,
			"cidr_block":          "10.24.0.0/16",
		},
		{
			"id":                  "crn:devi:postgres:us-east-1:prod-db:index/idx_events_stale_gin",
			"provider_type":       "postgres",
			"region":              "us-east-1",
			"service":             "btree",
			"resource_type":       "postgres/index",
			"cost":                145.00,
			"is_waste":            true,
		},
		{
			"id":                  "crn:devi:aws:us-east-1:123456789012:rds/prod-customer-ledger",
			"provider_type":       "aws",
			"region":              "us-east-1",
			"service":             "rds",
			"resource_type":       "rds/instance",
			"cost":                920.00,
			"data_classification": "PII",
		},
	})
	// Drain drip buffer into display
	d.display = append(d.display, d.buf...)
	d.buf = nil
	if len(d.display) > 0 {
		d.selected = &d.display[0]
	}
	d.pluginLoaded = true
	d.pluginRows = []PluginRow{
		{Name: "aws", Version: "2.4.0", Type: "provider", Source: "registry.cloudslash.dev", Status: "loaded"},
		{Name: "k8s-vectorizer", Version: "2.2.1", Type: "provider", Source: "registry.cloudslash.dev", Status: "loaded"},
		{Name: "git-hygiene", Version: "1.5.0", Type: "analyzer", Source: "registry.cloudslash.dev", Status: "loaded"},
		{Name: "postgres-vacuum", Version: "1.3.2", Type: "analyzer", Source: "registry.cloudslash.dev", Status: "loaded"},
	}

	modes := []struct {
		mode int
		name string
	}{
		{ModeOverview, "Mode 1: Overview"},
		{ModeDetail, "Mode 2: Detail"},
		{ModeMultiCloud, "Mode 3: Multi-Cloud"},
		{Modesau, "Mode 4: S.A.U."},
		{ModeConfig, "Mode 5: Config"},
		{ModePlugins, "Mode 6: Plugins"},
	}

	for _, m := range modes {
		d.mode = m.mode
		out := d.View().Content
		if out == "" {
			t.Fatalf("%s rendered empty view", m.name)
		}
		t.Logf("\n=== %s ===\n%s\n", m.name, out)
	}
}
