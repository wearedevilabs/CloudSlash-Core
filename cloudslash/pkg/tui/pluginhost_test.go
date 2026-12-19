// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"os"
	"strings"
	"testing"

	engineplugin "github.com/DrSkyle/cloudslash/v2/pkg/engine/plugin"
)

func TestPluginHostReportsMissingPlugin(t *testing.T) {
	h := NewPluginHost(false)
	h.discover = func() []engineplugin.DiscoveredPlugin { return nil }
	r, ok := h.Resolve(t.Context(), &NodeRow{ID: "crn:devi:ghost:r:s:t:a:1", Prov: "ghost"})
	if !ok {
		t.Fatal("a missing plugin must still produce a renderer that explains itself")
	}
	if _, _, err := r.RenderDetail(t.Context(), "x", "s/t"); err == nil || !strings.Contains(err.Error(), `no installed plugin provides "ghost"`) {
		t.Fatalf("err = %v", err)
	}
}

// TestPluginHostRendersPaneFromRealPlugin starts a real plugin binary and
// renders a pane through it. Set CLOUDSLASH_TEST_PLUGIN_BINARY and
// CLOUDSLASH_TEST_PLUGIN_PROVIDER to enable it.
func TestPluginHostRendersPaneFromRealPlugin(t *testing.T) {
	bin, provider := os.Getenv("CLOUDSLASH_TEST_PLUGIN_BINARY"), os.Getenv("CLOUDSLASH_TEST_PLUGIN_PROVIDER")
	if bin == "" || provider == "" {
		t.Skip("CLOUDSLASH_TEST_PLUGIN_BINARY / _PROVIDER not set")
	}
	h := NewPluginHost(true)
	defer h.Close()
	h.discover = func() []engineplugin.DiscoveredPlugin {
		return []engineplugin.DiscoveredPlugin{{Name: provider, ProviderName: provider, BinaryPath: bin}}
	}
	router := NewPaneRouter()
	router.SetResolver(h.Resolve)
	node := &NodeRow{ID: "crn:devi:" + provider + ":scope:image:image:acct:abc123", Prov: provider, Service: "image", Rtype: "image",
		Props: map[string]interface{}{"kind": "image", "tags": "node:22", "size_gb": 1.1, "containers": 0, "dangling": false}}
	msg := loadDetailCmd(router, node, 100)().(detailLoadedMsg)
	if msg.err != nil {
		t.Fatal(msg.err)
	}
	if !strings.Contains(msg.content, "node:22") || !strings.Contains(msg.content, "What to do") {
		t.Fatalf("pane built from scan properties is missing content:\n%s", msg.content)
	}
	t.Log("\n" + msg.content)
}
