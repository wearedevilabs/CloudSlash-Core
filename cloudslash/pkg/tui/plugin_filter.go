// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"sort"
	"strings"
)

// pluginNames returns the sorted, lower-case names of every plugin that owns at
// least one ingested node. The names come from the nodes themselves, so any
// plugin works without the TUI knowing its name.
func (d Dashboard) pluginNames() []string {
	seen := map[string]bool{}
	for i := range d.display {
		if p := pluginKey(d.display[i].Prov); p != "" {
			seen[p] = true
		}
	}
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func pluginKey(prov string) string {
	if prov = strings.ToLower(strings.TrimSpace(prov)); prov != "" {
		return prov
	}
	return "local"
}

// inPluginScope reports whether n belongs to the plugin the user is focused on.
// With no filter every node is in scope.
func (d Dashboard) inPluginScope(n *NodeRow) bool {
	return d.pluginFilter == "" || n != nil && pluginKey(n.Prov) == d.pluginFilter
}

// scopedDisplay returns the ingested nodes limited to the focused plugin.
func (d Dashboard) scopedDisplay() []NodeRow {
	if d.pluginFilter == "" {
		return d.display
	}
	out := make([]NodeRow, 0, len(d.display))
	for i := range d.display {
		if d.inPluginScope(&d.display[i]) {
			out = append(out, d.display[i])
		}
	}
	return out
}

// cyclePluginFilter moves focus to the next plugin (all, then each in turn) and
// returns a status line. It does nothing useful with fewer than two plugins.
func (d *Dashboard) cyclePluginFilter() string {
	names := d.pluginNames()
	if len(names) < 2 {
		d.pluginFilter = ""
		return "Only one plugin has results; nothing to switch"
	}
	next := ""
	if d.pluginFilter == "" {
		next = names[0]
	} else {
		for i, n := range names {
			if n == d.pluginFilter && i+1 < len(names) {
				next = names[i+1]
				break
			}
		}
	}
	d.pluginFilter = next
	d.cursor = 0
	d.buildTree()
	if next == "" {
		return "Plugin: all"
	}
	return "Plugin: " + next + " only [P] next"
}

// pluginStatusChip summarises the plugin focus and any plugin that failed in
// the last scan, for the header. Empty when there is nothing to say.
func (d Dashboard) pluginStatusChip() string {
	var parts []string
	if d.pluginFilter != "" {
		parts = append(parts, "plugin: "+d.pluginFilter)
	}
	if n := len(d.failedPlugins); n > 0 {
		names := make([]string, 0, n)
		for _, f := range d.failedPlugins {
			names = append(names, f.Scope)
		}
		parts = append(parts, "failed: "+strings.Join(names, ","))
	}
	return strings.Join(parts, " · ")
}

// pluginOwnerLabel names the plugin that owns a node, for badges and modals.
func pluginOwnerLabel(n *NodeRow) string {
	if n == nil {
		return ""
	}
	return pluginKey(n.Prov)
}
