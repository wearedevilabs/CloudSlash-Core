// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"context"
	"sync"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
	"github.com/stretchr/testify/assert"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// MockRenderer is a mock implementation of DetailRenderer for testing.
type MockRenderer struct {
	renderFunc func(ctx context.Context, resourceID, resourceType string) (ViewModel, []Action, error)
}

func (m *MockRenderer) RenderDetail(ctx context.Context, resourceID, resourceType string) (ViewModel, []Action, error) {
	if m.renderFunc != nil {
		return m.renderFunc(ctx, resourceID, resourceType)
	}
	return nil, nil, nil
}

func (m *MockRenderer) GetActions(ctx context.Context, resourceID, resourceType string) ([]Action, error) {
	return nil, nil
}

// MockProviderClient is a mock implementation of pb.ProviderClient for testing.
type MockProviderClient struct {
	renderDetailFunc func(ctx context.Context, in *proto.RenderDetailRequest, opts ...grpc.CallOption) (*proto.RenderDetailResponse, error)
}

func (m *MockProviderClient) RenderDetail(ctx context.Context, in *proto.RenderDetailRequest, opts ...grpc.CallOption) (*proto.RenderDetailResponse, error) {
	if m.renderDetailFunc != nil {
		return m.renderDetailFunc(ctx, in, opts...)
	}
	return nil, nil
}

// Implement other required methods with panic - they're not used in tests
func (m *MockProviderClient) Handshake(ctx context.Context, in *proto.HandshakeRequest, opts ...grpc.CallOption) (*proto.HandshakeResponse, error) {
	return nil, nil
}
func (m *MockProviderClient) Scan(ctx context.Context, in *proto.ScanRequest, opts ...grpc.CallOption) (proto.Provider_ScanClient, error) {
	return nil, nil
}
func (m *MockProviderClient) ApplyQuarantine(ctx context.Context, in *proto.QuarantineRequest, opts ...grpc.CallOption) (*proto.QuarantineResponse, error) {
	return nil, nil
}
func (m *MockProviderClient) CheckReversibility(ctx context.Context, in *proto.ReversibilityRequest, opts ...grpc.CallOption) (*proto.ReversibilityProof, error) {
	return nil, nil
}
func (m *MockProviderClient) PreflightCheck(ctx context.Context, in *proto.PreflightRequest, opts ...grpc.CallOption) (*proto.PreflightResponse, error) {
	return nil, nil
}
func (m *MockProviderClient) GetMetadata(ctx context.Context, in *proto.GetMetadataRequest, opts ...grpc.CallOption) (*proto.GetMetadataResponse, error) {
	return nil, nil
}
func (m *MockProviderClient) GetPricing(ctx context.Context, in *proto.GetPricingRequest, opts ...grpc.CallOption) (*proto.PricingResponse, error) {
	return nil, nil
}
func (m *MockProviderClient) GetLadders(ctx context.Context, in *proto.GetLaddersRequest, opts ...grpc.CallOption) (*proto.GetLaddersResponse, error) {
	return nil, nil
}

var _ proto.ProviderClient = (*MockProviderClient)(nil)

// TestPaneRouter_Register_GetRenderer tests basic registration and lookup.
func TestPaneRouter_Register_GetRenderer(t *testing.T) {
	router := NewPaneRouter()

	// Register a mock renderer
	mockRenderer := &MockRenderer{}
	router.Register("aws/ec2", mockRenderer)

	// Get the renderer
	renderer, ok := router.GetRenderer("aws/ec2")
	assert.True(t, ok)
	assert.NotNil(t, renderer)
}

// TestPaneRouter_GetRenderer_NotFound tests that GetRenderer returns false for unknown types.
func TestPaneRouter_GetRenderer_NotFound(t *testing.T) {
	router := NewPaneRouter()

	// Try to get a non-existent renderer
	renderer, ok := router.GetRenderer("unknown/type")
	assert.False(t, ok)
	assert.Nil(t, renderer)
}

// TestPaneRouter_GetRenderer_EmptyType tests that empty resource type returns false.
func TestPaneRouter_GetRenderer_EmptyType(t *testing.T) {
	router := NewPaneRouter()

	renderer, ok := router.GetRenderer("")
	assert.False(t, ok)
	assert.Nil(t, renderer)
}

// TestPaneRouter_Unregister tests removing a renderer.
func TestPaneRouter_Unregister(t *testing.T) {
	router := NewPaneRouter()

	// Register a mock renderer
	mockRenderer := &MockRenderer{}
	router.Register("gcp/storage", mockRenderer)

	// Verify it's registered
	_, ok := router.GetRenderer("gcp/storage")
	assert.True(t, ok)

	// Unregister
	router.Unregister("gcp/storage")

	// Verify it's gone
	_, ok = router.GetRenderer("gcp/storage")
	assert.False(t, ok)
}

// TestPaneRouter_Register_EmptyType tests that registering empty type is ignored.
func TestPaneRouter_Register_EmptyType(t *testing.T) {
	router := NewPaneRouter()

	mockRenderer := &MockRenderer{}
	router.Register("", mockRenderer)

	// Verify nothing was registered
	_, ok := router.GetRenderer("")
	assert.False(t, ok)
}

// TestPaneRouter_Register_NilRenderer tests that registering nil is ignored.
func TestPaneRouter_Register_NilRenderer(t *testing.T) {
	router := NewPaneRouter()

	router.Register("test/type", nil)

	// Verify nothing was registered
	_, ok := router.GetRenderer("test/type")
	assert.False(t, ok)
}

// TestPaneRouter_ConcurrentAccess tests thread safety of the router.
func TestPaneRouter_ConcurrentAccess(t *testing.T) {
	router := NewPaneRouter()

	// Number of concurrent goroutines
	const numGoroutines = 100
	const numOperations = 100

	// Create a mock renderer
	mockRenderer := &MockRenderer{
		renderFunc: func(ctx context.Context, resourceID, resourceType string) (ViewModel, []Action, error) {
			return &TableView{
				Headers: []string{"ID", "Name"},
				Rows:    [][]string{{resourceID, resourceType}},
			}, nil, nil
		},
	}

	// Register some renderers first
	for i := 0; i < 10; i++ {
		router.Register("type/"+string(rune('a'+i)), mockRenderer)
	}

	var wg sync.WaitGroup

	// Concurrent reads
	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < numOperations; j++ {
				resourceType := "type/" + string(rune('a'+(id%10)))
				router.GetRenderer(resourceType)
			}
		}(i)
	}

	// Concurrent writes (registration/unregistration)
	for i := 0; i < numGoroutines/2; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < numOperations; j++ {
				resourceType := "newtype/" + string(rune('a'+(id%10)))
				router.Register(resourceType, mockRenderer)
				router.GetRenderer(resourceType)
				router.Unregister(resourceType)
			}
		}(i)
	}

	wg.Wait()

	// Verify original renderers are still accessible
	_, ok := router.GetRenderer("type/a")
	assert.True(t, ok)
}

// TestPluginDetailRenderer_RenderDetail tests the PluginDetailRenderer with a mock client.
func TestPluginDetailRenderer_RenderDetail(t *testing.T) {
	mockClient := &MockProviderClient{
		renderDetailFunc: func(ctx context.Context, in *proto.RenderDetailRequest, opts ...grpc.CallOption) (*proto.RenderDetailResponse, error) {
			// Verify request parameters
			assert.Equal(t, "i-12345", in.ResourceId)
			assert.Equal(t, "ec2", in.ResourceType)
			assert.Equal(t, "detail", in.PaneContext)

			// Return a mock response with table view
			return &proto.RenderDetailResponse{
				View: &proto.ViewModel{
					Content: &proto.ViewModel_TableView{
						TableView: &proto.TableView{
							Headers: []string{"Key", "Value"},
							Rows: []*proto.Row{
								{Cells: []string{"InstanceId", "i-12345"}},
								{Cells: []string{"State", "running"}},
							},
							Footer: "2 properties",
						},
					},
				},
				Actions: []*proto.Action{
					{Id: "stop", Label: "Stop Instance", Description: "Stop the EC2 instance", Dangerous: true},
					{Id: "resize", Label: "Resize Instance", Description: "Change instance type", Dangerous: false},
				},
			}, nil
		},
	}

	renderer := &PluginDetailRenderer{
		client:     mockClient,
		pluginName: "aws",
	}

	vm, actions, err := renderer.RenderDetail(context.Background(), "i-12345", "ec2")
	assert.NoError(t, err)
	assert.NotNil(t, vm)

	// Check the view model type
	tableVM, ok := vm.(*TableView)
	assert.True(t, ok, "Expected TableView")
	assert.Equal(t, []string{"Key", "Value"}, tableVM.Headers)
	assert.Equal(t, 2, len(tableVM.Rows))

	// Check actions
	assert.Len(t, actions, 2)
	assert.Equal(t, "stop", actions[0].ID)
	assert.Equal(t, "Stop Instance", actions[0].Label)
	assert.True(t, actions[0].Dangerous)
	assert.Equal(t, "resize", actions[1].ID)
	assert.False(t, actions[1].Dangerous)
}

// TestPluginDetailRenderer_RenderDetail_TextView tests text view conversion.
func TestPluginDetailRenderer_RenderDetail_TextView(t *testing.T) {
	mockClient := &MockProviderClient{
		renderDetailFunc: func(ctx context.Context, in *proto.RenderDetailRequest, opts ...grpc.CallOption) (*proto.RenderDetailResponse, error) {
			return &proto.RenderDetailResponse{
				View: &proto.ViewModel{
					Content: &proto.ViewModel_TextView{
						TextView: &proto.TextView{
							Content:           "JSON output here",
							HighlightLanguage: "json",
						},
					},
				},
				Actions: nil,
			}, nil
		},
	}

	renderer := &PluginDetailRenderer{
		client:     mockClient,
		pluginName: "gcp",
	}

	vm, actions, err := renderer.RenderDetail(context.Background(), "bucket-1", "storage")
	assert.NoError(t, err)
	assert.NotNil(t, vm)

	textVM, ok := vm.(*TextView)
	assert.True(t, ok, "Expected TextView")
	assert.Equal(t, "JSON output here", textVM.Content)
	assert.Equal(t, "json", textVM.HighlightLanguage)
	assert.Nil(t, actions)
}

// TestPluginDetailRenderer_RenderDetail_FormView tests form view conversion.
func TestPluginDetailRenderer_RenderDetail_FormView(t *testing.T) {
	mockClient := &MockProviderClient{
		renderDetailFunc: func(ctx context.Context, in *proto.RenderDetailRequest, opts ...grpc.CallOption) (*proto.RenderDetailResponse, error) {
			return &proto.RenderDetailResponse{
				View: &proto.ViewModel{
					Content: &proto.ViewModel_FormView{
						FormView: &proto.FormView{
							Fields: []*proto.FormField{
								{Label: "Name", Value: "test-bucket", Type: "text", ReadOnly: true},
								{Label: "Public Access", Value: "false", Type: "boolean", ReadOnly: true},
							},
						},
					},
				},
				Actions: nil,
			}, nil
		},
	}

	renderer := &PluginDetailRenderer{
		client:     mockClient,
		pluginName: "azure",
	}

	vm, actions, err := renderer.RenderDetail(context.Background(), "storageaccount", "blob")
	assert.NoError(t, err)
	assert.NotNil(t, vm)

	formVM, ok := vm.(*FormView)
	assert.True(t, ok, "Expected FormView")
	assert.Len(t, formVM.Fields, 2)
	assert.Equal(t, "Name", formVM.Fields[0].Label)
	assert.True(t, formVM.Fields[0].ReadOnly)
	assert.Nil(t, actions)
}

// TestPluginDetailRenderer_RenderDetail_Error tests error handling.
func TestPluginDetailRenderer_RenderDetail_Error(t *testing.T) {
	mockClient := &MockProviderClient{
		renderDetailFunc: func(ctx context.Context, in *proto.RenderDetailRequest, opts ...grpc.CallOption) (*proto.RenderDetailResponse, error) {
			return nil, status.Error(codes.Canceled, "client conn closing")
		},
	}

	renderer := &PluginDetailRenderer{
		client:     mockClient,
		pluginName: "k8s",
	}

	vm, actions, err := renderer.RenderDetail(context.Background(), "pod-1", "kubernetes")
	assert.Error(t, err)
	assert.Nil(t, vm)
	assert.Nil(t, actions)
}

// TestGetResourceType tests resource type extraction from NodeRow.
func TestGetResourceType(t *testing.T) {
	tests := []struct {
		name     string
		node     *NodeRow
		expected string
	}{
		{
			name:     "nil node",
			node:     nil,
			expected: "",
		},
		{
			name: "empty props with service/rtype",
			node: &NodeRow{
				Service: "aws",
				Rtype:   "ec2",
			},
			expected: "aws/ec2",
		},
		{
			name: "resource_type in props",
			node: &NodeRow{
				Service: "aws",
				Rtype:   "ec2",
				Props:   map[string]interface{}{"resource_type": "custom/type"},
			},
			expected: "custom/type",
		},
		{
			name: "rtype only",
			node: &NodeRow{
				Rtype: "s3",
			},
			expected: "s3",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := GetResourceType(tt.node)
			assert.Equal(t, tt.expected, result)
		})
	}
}

// TestConvertProtoActions tests action conversion.
func TestConvertProtoActions(t *testing.T) {
	pbActions := []*proto.Action{
		{Id: "delete", Label: "Delete", Description: "Delete resource", Dangerous: true},
		{Id: "tag", Label: "Tag", Description: "Add tags", Dangerous: false},
	}

	actions := convertProtoActions(pbActions)

	assert.Len(t, actions, 2)
	assert.Equal(t, "delete", actions[0].ID)
	assert.Equal(t, "Delete", actions[0].Label)
	assert.True(t, actions[0].Dangerous)
	assert.Equal(t, "tag", actions[1].ID)
	assert.False(t, actions[1].Dangerous)
}

// TestConvertProtoActions_Empty tests empty actions.
func TestConvertProtoActions_Empty(t *testing.T) {
	actions := convertProtoActions(nil)
	assert.Nil(t, actions)

	actions = convertProtoActions([]*proto.Action{})
	assert.Nil(t, actions)
}

// Test renderViewModel with different view types.
func TestRenderViewModel(t *testing.T) {
	// Test TableView
	tv := &TableView{
		Headers: []string{"Col1", "Col2"},
		Rows:    [][]string{{"a", "b"}},
	}
	content, err := renderViewModel(tv, 80)
	assert.NoError(t, err)
	assert.Contains(t, content, "Col1")

	// Test FormView
	fv := &FormView{
		Fields: []FormField{{Label: "Field1", Value: "value1", Type: "text"}},
	}
	content, err = renderViewModel(fv, 80)
	assert.NoError(t, err)
	// FormView shows each field's label next to its value
	assert.Contains(t, content, "value1")
	assert.Contains(t, content, "Field1")

	// Test TextView
	txv := &TextView{Content: "Hello World"}
	content, err = renderViewModel(txv, 80)
	assert.NoError(t, err)
	assert.Contains(t, content, "Hello World")

	// Test nil
	_, err = renderViewModel(nil, 80)
	assert.Error(t, err)

	// Test unknown type - create a type that implements ViewModel but is not one of our known types
	unknownVM := &unknownViewModel{viewType: "unknown"}
	_, err = renderViewModel(unknownVM, 80)
	assert.Error(t, err)
}

// unknownViewModel is a test type that implements ViewModel but isn't a known type
type unknownViewModel struct {
	viewType string
}

func (u *unknownViewModel) Type() string {
	return u.viewType
}

// Verify interface compliance at compile time
var (
	_ DetailRenderer       = (*MockRenderer)(nil)
	_ proto.ProviderClient = (*MockProviderClient)(nil)
)
