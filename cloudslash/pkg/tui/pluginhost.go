// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared"
	"github.com/hashicorp/go-plugin"

	engineplugin "github.com/DrSkyle/cloudslash/v2/pkg/engine/plugin"
)

// PluginHost starts the plugin that owns a resource on demand and renders that
// plugin's own detail pane and action list for it. Plugins stay running for the
// session and are stopped by Close. It knows no plugin by name: the owner is
// whichever installed plugin matches the node's provider.
type PluginHost struct {
	allowUnsigned bool
	discover      func() []engineplugin.DiscoveredPlugin

	mu     sync.Mutex
	live   map[string]shared.Provider
	client map[string]*plugin.Client
	failed map[string]failure
}

type failure struct {
	err error
	at  time.Time
}

// retryAfter is how long a failed plugin start is remembered.
const retryAfter = 30 * time.Second

// NewPluginHost returns a host that discovers installed plugins when needed.
func NewPluginHost(allowUnsigned bool) *PluginHost {
	return &PluginHost{
		allowUnsigned: allowUnsigned,
		discover:      engineplugin.DiscoverAll,
		live:          map[string]shared.Provider{},
		client:        map[string]*plugin.Client{},
		failed:        map[string]failure{},
	}
}

// Resolve is a DetailResolver: it returns a renderer backed by the owning plugin.
func (h *PluginHost) Resolve(_ context.Context, node *NodeRow) (DetailRenderer, bool) {
	if node == nil {
		return nil, false
	}
	provider, err := h.providerFor(pluginKey(node.Prov))
	if err != nil {
		return &failedRenderer{err: err}, true
	}
	return &providerRenderer{provider: provider, props: stringProps(node.Props)}, true
}

func (h *PluginHost) providerFor(key string) (shared.Provider, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if p, ok := h.live[key]; ok {
		return p, nil
	}
	if f, ok := h.failed[key]; ok && time.Since(f.at) < retryAfter {
		return nil, f.err
	}
	var path string
	for _, dp := range h.discover() {
		if strings.EqualFold(dp.ProviderName, key) || strings.EqualFold(dp.Name, key) {
			path = dp.BinaryPath
			break
		}
	}
	if path == "" {
		err := fmt.Errorf("no installed plugin provides %q", key)
		h.failed[key] = failure{err: err, at: time.Now()}
		return nil, err
	}
	cfg := engineplugin.DefaultPluginClientConfig()
	cfg.AllowUnsigned = h.allowUnsigned
	p, c, err := engineplugin.LoadProviderWithConfig(path, cfg)
	if err != nil {
		err = fmt.Errorf("start %s plugin: %w", key, err)
		h.failed[key] = failure{err: err, at: time.Now()}
		return nil, err
	}
	h.live[key], h.client[key] = p, c
	return p, nil
}

// Close stops every plugin the host started.
func (h *PluginHost) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for k, c := range h.client {
		c.Kill()
		delete(h.client, k)
		delete(h.live, k)
	}
}

// providerRenderer renders a pane through one running plugin.
type providerRenderer struct {
	provider shared.Provider
	props    map[string]string
}

func (r *providerRenderer) RenderDetail(ctx context.Context, resourceID, resourceType string) (ViewModel, []Action, error) {
	return r.RenderDetailWithProperties(ctx, resourceID, resourceType, r.props)
}

func (r *providerRenderer) RenderDetailWithProperties(ctx context.Context, resourceID, resourceType string, props map[string]string) (ViewModel, []Action, error) {
	var (
		vm      ViewModel
		actions []Action
	)
	call := func() error {
		if p, ok := r.provider.(shared.DetailWithProperties); ok {
			resp, err := p.RenderDetailWithProperties(ctx, resourceID, resourceType, "detail", props)
			if err != nil {
				return err
			}
			if vm, err = convertProtoViewModel(resp.GetView()); err != nil {
				return err
			}
			actions = convertProtoActions(resp.GetActions())
			return nil
		}
		resp, err := r.provider.RenderDetail(ctx, resourceID, resourceType, "detail")
		if err != nil {
			return err
		}
		if vm, err = convertProtoViewModel(resp.GetView()); err != nil {
			return err
		}
		actions = convertProtoActions(resp.GetActions())
		return nil
	}
	if err := call(); err != nil {
		return nil, nil, err
	}
	return vm, actions, nil
}

type failedRenderer struct{ err error }

func (f *failedRenderer) RenderDetail(context.Context, string, string) (ViewModel, []Action, error) {
	return nil, nil, f.err
}

// stringProps renders scalar properties as strings for the plugin. Nested values
// are skipped and the total is bounded so a pane request stays small.
func stringProps(props map[string]interface{}) map[string]string {
	const maxKeys, maxValue = 48, 240
	keys := make([]string, 0, len(props))
	for k := range props {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		if len(out) >= maxKeys {
			break
		}
		var v string
		switch t := props[k].(type) {
		case string:
			v = t
		case bool, int, int32, int64, float32, float64:
			v = fmt.Sprint(t)
		default:
			continue
		}
		if len(v) > maxValue {
			v = v[:maxValue]
		}
		out[k] = v
	}
	return out
}
