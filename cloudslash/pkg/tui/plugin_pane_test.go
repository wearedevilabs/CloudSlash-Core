// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// propRenderer is a plugin-side renderer that builds its pane from the scan
// properties it is given.
type propRenderer struct{ got map[string]string }

func (p *propRenderer) RenderDetail(ctx context.Context, id, typ string) (ViewModel, []Action, error) {
	return p.RenderDetailWithProperties(ctx, id, typ, nil)
}

func (p *propRenderer) RenderDetailWithProperties(_ context.Context, id, typ string, props map[string]string) (ViewModel, []Action, error) {
	p.got = props
	return &FormView{Fields: []FormField{{Label: "Idle for", Value: props["IdleDays"] + " days", ReadOnly: true}}},
		[]Action{{ID: "snapshot-then-delete", Label: "Snapshot, then delete", Description: "reversible", Dangerous: true}, {ID: "rightsize", Label: "Rightsize"}}, nil
}

func nodeWithProps() *NodeRow {
	return &NodeRow{ID: "crn:devi:alpha:r1:svc:thing:acct:t1", Name: "t1", Prov: "alpha", Service: "svc", Rtype: "thing",
		Props: map[string]interface{}{"IdleDays": 42, "Name": "t1", "nested": map[string]interface{}{"x": 1}, "flag": true}}
}

func TestPaneRouterResolvesOwningPluginWhenTypeUnregistered(t *testing.T) {
	r := NewPaneRouter()
	pr := &propRenderer{}
	var asked *NodeRow
	r.SetResolver(func(_ context.Context, n *NodeRow) (DetailRenderer, bool) { asked = n; return pr, true })

	msg := loadDetailCmd(r, nodeWithProps(), 80)().(detailLoadedMsg)
	if msg.err != nil {
		t.Fatal(msg.err)
	}
	if asked == nil || !strings.Contains(msg.content, "42 days") {
		t.Fatalf("pane not built from properties: %q", msg.content)
	}
	if pr.got["IdleDays"] != "42" || pr.got["flag"] != "true" {
		t.Fatalf("properties not passed to the plugin: %v", pr.got)
	}
	if _, nested := pr.got["nested"]; nested {
		t.Fatal("nested values must not be sent")
	}
	if len(msg.actions) != 2 || msg.actions[0].ID != "snapshot-then-delete" {
		t.Fatalf("plugin actions lost: %+v", msg.actions)
	}
}

func TestPaneRouterPrefersRegisteredRenderer(t *testing.T) {
	r := NewPaneRouter()
	registered := &MockDetailRenderer{MockViewModel: &TextView{Content: "registered"}}
	r.Register("svc/thing", registered)
	r.SetResolver(func(context.Context, *NodeRow) (DetailRenderer, bool) {
		t.Fatal("resolver must not run")
		return nil, false
	})
	msg := loadDetailCmd(r, nodeWithProps(), 80)().(detailLoadedMsg)
	if msg.err != nil || !strings.Contains(msg.content, "registered") {
		t.Fatalf("msg=%+v", msg)
	}
}

func TestPaneWithoutPluginReportsClearError(t *testing.T) {
	msg := loadDetailCmd(NewPaneRouter(), nodeWithProps(), 80)().(detailLoadedMsg)
	if msg.err == nil || !strings.Contains(msg.err.Error(), "no plugin renders svc/thing") {
		t.Fatalf("err = %v", msg.err)
	}
}

func TestActionMenuUsesPluginDeclaredActions(t *testing.T) {
	d := *NewDashboard()
	d.w, d.h = 120, 40
	d.selected = nodeWithProps()
	d.detailActions = []Action{{ID: "snapshot-then-delete", Label: "Snapshot, then delete", Dangerous: true}, {ID: "rightsize", Label: "Rightsize"}}
	d.subView = "chooseAction"
	out := d.renderSAUModal()
	if !strings.Contains(out, "SNAPSHOT-THEN-DELETE") || !strings.Contains(out, "RIGHTSIZE") || strings.Contains(out, "[3]") {
		t.Fatalf("menu does not show the plugin's actions:\n%s", out)
	}
	m, _ := d.Update(tea.KeyPressMsg{Code: '2', Text: "2"})
	got := m.(Dashboard)
	if got.pendingAction == nil || got.pendingAction.ID != "rightsize" || got.subView != "confirmAction" {
		t.Fatalf("pressing 2 chose %+v in %q", got.pendingAction, got.subView)
	}
	// Out of range does nothing.
	d.subView = "chooseAction"
	m, _ = d.Update(tea.KeyPressMsg{Code: '3', Text: "3"})
	if got := m.(Dashboard); got.pendingAction != nil {
		t.Fatalf("key 3 must be ignored with two actions, got %+v", got.pendingAction)
	}
}

func TestActionMenuFallsBackToGenericVerbs(t *testing.T) {
	d := *NewDashboard()
	d.w, d.h = 120, 40
	d.selected = nodeWithProps()
	d.subView = "chooseAction"
	if out := d.renderSAUModal(); !strings.Contains(out, "STOP") || !strings.Contains(out, "DELETE") {
		t.Fatalf("generic menu missing:\n%s", out)
	}
}
