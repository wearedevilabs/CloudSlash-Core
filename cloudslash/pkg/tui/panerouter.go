// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"context"
	"sync"
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
	"google.golang.org/grpc"
)

// DetailRenderer defines the interface for plugin detail renderers.
// Plugins implement this to provide custom detail views for resource types.
type DetailRenderer interface {
	// RenderDetail returns a ViewModel, available Actions, and any error.
	// This is a synchronous call - the implementation should be fast or
	// run in a goroutine and return immediately.
	RenderDetail(ctx context.Context, resourceID, resourceType string) (ViewModel, []Action, error)
}

// PropertyDetailRenderer is an optional extension of DetailRenderer. When a
// renderer implements it, the pane is given the resource's scan properties.
type PropertyDetailRenderer interface {
	RenderDetailWithProperties(ctx context.Context, resourceID, resourceType string, properties map[string]string) (ViewModel, []Action, error)
}

// DetailResolver finds a renderer for a node when no renderer is registered for
// its resource type, for example by starting the plugin that owns the node.
type DetailResolver func(ctx context.Context, node *NodeRow) (DetailRenderer, bool)

// PaneRouter maintains a registry of detail renderers keyed by resource type.
// It's thread-safe for concurrent TUI queries and plugin registration.
type PaneRouter struct {
	mu        sync.RWMutex
	renderers map[string]DetailRenderer
	resolver  DetailResolver
}

// SetResolver installs the fallback used when a type has no registered renderer.
func (r *PaneRouter) SetResolver(fn DetailResolver) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.resolver = fn
}

// RendererForNode returns the renderer registered for the node's type or, failing
// that, whatever the resolver provides.
func (r *PaneRouter) RendererForNode(ctx context.Context, node *NodeRow) (DetailRenderer, bool) {
	if renderer, ok := r.GetRenderer(GetResourceType(node)); ok {
		return renderer, true
	}
	r.mu.RLock()
	resolve := r.resolver
	r.mu.RUnlock()
	if resolve == nil || node == nil {
		return nil, false
	}
	return resolve(ctx, node)
}

// NewPaneRouter creates a new PaneRouter.
func NewPaneRouter() *PaneRouter {
	return &PaneRouter{
		renderers: make(map[string]DetailRenderer),
	}
}

// Register registers a DetailRenderer for a resource type.
// This is called during plugin load after capability negotiation succeeds.
func (r *PaneRouter) Register(resourceType string, renderer DetailRenderer) {
	if resourceType == "" || renderer == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.renderers[resourceType] = renderer
}

// Unregister removes a renderer for a resource type.
// This is called when a plugin is unloaded.
func (r *PaneRouter) Unregister(resourceType string) {
	if resourceType == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.renderers, resourceType)
}

// GetRenderer returns the renderer for a specific resource type.
// Returns nil and false if no renderer is registered for the type.
// Thread-safe for concurrent reads.
func (r *PaneRouter) GetRenderer(resourceType string) (DetailRenderer, bool) {
	if resourceType == "" {
		return nil, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	renderer, exists := r.renderers[resourceType]
	return renderer, exists
}

// GetResourceType extracts the resource type from a NodeRow.
// It constructs a type string like "ec2/instance" from the node's properties.
func GetResourceType(n *NodeRow) string {
	if n == nil {
		return ""
	}
	// Try to get resource_type from props first
	if rtype, ok := n.Props["resource_type"].(string); ok && rtype != "" {
		return rtype
	}
	// Fall back to constructing from service/type
	if n.Service != "" && n.Rtype != "" {
		return n.Service + "/" + n.Rtype
	}
	if n.Rtype != "" {
		return n.Rtype
	}
	return ""
}

// renderViewModel renders a ViewModel to a string using lipgloss.
func renderViewModel(vm ViewModel, width int) (string, error) {
	if vm == nil {
		return "", &RenderError{Position: "renderViewModel", Message: "nil view model"}
	}

	switch v := vm.(type) {
	case *TableView:
		return RenderTable(*v, width)
	case *FormView:
		return RenderForm(*v, width)
	case *TextView:
		return RenderText(*v, width)
	default:
		return "", &RenderError{Position: "renderViewModel", Message: "unknown view model type"}
	}
}

// Action represents an available action a user can perform on a resource.
type Action struct {
	ID          string // Unique action identifier (e.g., "stop", "delete", "resize")
	Label       string // User-facing label (e.g., "Stop Instance")
	Description string // Brief description of what the action does
	Dangerous   bool   // True if action is destructive/irreversible
}

// PluginDetailRenderer wraps a plugin client to implement DetailRenderer.
// It calls the plugin's RenderDetail RPC and converts the proto response.
type PluginDetailRenderer struct {
	client     proto.ProviderClient
	pluginName string
}

// RenderDetail calls the plugin's RenderDetail RPC to get the view model and actions.
func (r *PluginDetailRenderer) RenderDetail(ctx context.Context, resourceID, resourceType string) (ViewModel, []Action, error) {
	// Add timeout for RenderDetail calls
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	pbResp, err := r.client.RenderDetail(ctx, &proto.RenderDetailRequest{
		ResourceId:   resourceID,
		ResourceType: resourceType,
		PaneContext:  "detail",
	}, grpc.WaitForReady(true))
	if err != nil {
		return nil, nil, err
	}

	// Convert proto ViewModel to tui ViewModel
	vm, err := convertProtoViewModel(pbResp.GetView())
	if err != nil {
		return nil, nil, err
	}

	// Convert proto Actions to tui Actions
	actions := convertProtoActions(pbResp.GetActions())

	return vm, actions, nil
}

// convertProtoViewModel converts a protobuf ViewModel to a tui ViewModel.
func convertProtoViewModel(pbVM *proto.ViewModel) (ViewModel, error) {
	if pbVM == nil {
		return nil, nil
	}

	switch {
	case pbVM.GetTableView() != nil:
		pbTable := pbVM.GetTableView()
		rows := make([][]string, len(pbTable.Rows))
		for i, row := range pbTable.Rows {
			rows[i] = row.Cells
		}
		tv := &TableView{
			Headers: pbTable.Headers,
			Rows:    rows,
			Footer:  pbTable.Footer,
		}
		return tv, nil

	case pbVM.GetFormView() != nil:
		pbForm := pbVM.GetFormView()
		fields := make([]FormField, len(pbForm.Fields))
		for i, field := range pbForm.Fields {
			fields[i] = FormField{
				Label:    field.Label,
				Value:    field.Value,
				Type:     field.Type,
				ReadOnly: field.ReadOnly,
			}
		}
		fv := &FormView{
			Fields: fields,
		}
		return fv, nil

	case pbVM.GetTextView() != nil:
		pbText := pbVM.GetTextView()
		tv := &TextView{
			Content:           pbText.Content,
			HighlightLanguage: pbText.HighlightLanguage,
		}
		return tv, nil

	default:
		return nil, &RenderError{
			Position: "convertProtoViewModel",
			Message:  "unknown view model type",
		}
	}
}

// convertProtoActions converts protobuf Actions to tui Actions.
func convertProtoActions(pbActions []*proto.Action) []Action {
	if len(pbActions) == 0 {
		return nil
	}

	actions := make([]Action, len(pbActions))
	for i, pbAction := range pbActions {
		actions[i] = Action{
			ID:          pbAction.Id,
			Label:       pbAction.Label,
			Description: pbAction.Description,
			Dangerous:   pbAction.Dangerous,
		}
	}
	return actions
}
