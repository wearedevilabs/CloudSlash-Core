// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// rebuildVisibleNodes derives one projection for rendering and selection. Filtering
// temporarily reveals matching descendants without changing saved collapse state.
func (d *Dashboard) rebuildVisibleNodes() {
	selectedID := ""
	if d.treeCursor >= 0 && d.treeCursor < len(d.visibleNodes) {
		selectedID = d.visibleNodes[d.treeCursor].ID
	}
	var project func(*TreeNode, bool) []*TreeNode
	project = func(node *TreeNode, ancestorMatches bool) []*TreeNode {
		if node == nil {
			return nil
		}
		matches := ancestorMatches || (node.Level >= 0 && d.nodeMatchesSearch(node, d.searchQuery))
		var children []*TreeNode
		for _, child := range node.Children {
			children = append(children, project(child, matches)...)
		}
		if d.searchQuery != "" && !matches && len(children) == 0 {
			return nil
		}
		var rows []*TreeNode
		if node.Level >= 0 {
			rows = append(rows, node)
		}
		if node.Level < 0 || node.Expanded || d.searchQuery != "" {
			rows = append(rows, children...)
		}
		return rows
	}
	d.visibleNodes = project(d.treeRoot, false)
	d.treeCursor = min(max(0, d.treeCursor), max(0, len(d.visibleNodes)-1))
	for i, n := range d.visibleNodes {
		if n.ID == selectedID {
			d.treeCursor = i
			break
		}
	}
	if len(d.visibleNodes) == 0 {
		d.treeCursor, d.scrollOffset = 0, 0
	} else {
		d.ensureVisible()
	}
}

// Sorting siblings preserves ancestry, stable identity and the filter projection.
func (d *Dashboard) sortVisibleNodes() {
	var visit func(*TreeNode)
	visit = func(node *TreeNode) {
		if node == nil {
			return
		}
		sort.SliceStable(node.Children, func(i, j int) bool {
			a, b := node.Children[i], node.Children[j]
			cmp := strings.Compare(a.Label, b.Label)
			if a.Resource != nil && b.Resource != nil {
				switch d.SortMode {
				case "cost":
					cmp = 0
					if a.Resource.Cost < b.Resource.Cost {
						cmp = -1
					} else if a.Resource.Cost > b.Resource.Cost {
						cmp = 1
					}
				case "type", "resource_type":
					cmp = strings.Compare(a.Resource.Rtype, b.Resource.Rtype)
				}
			}
			if cmp == 0 {
				cmp = strings.Compare(a.ID, b.ID)
			}
			if d.SortOrder {
				return cmp < 0
			}
			return cmp > 0
		})
		for _, child := range node.Children {
			visit(child)
		}
	}
	visit(d.treeRoot)
	d.rebuildVisibleNodes()
}

func fitLine(s string, width int) string { return ansi.Truncate(s, max(0, width), "") }
func fitFrame(s string, width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	lines := strings.Split(s, "\n")
	if len(lines) > height {
		lines = lines[:height]
	}
	for i := range lines {
		lines[i] = fitLine(lines[i], width)
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

// Keep the resource identity and return affordance visible while inspecting long
// evidence. Scrolling never changes the selected resource or the overview filter.
func (d Dashboard) renderResourceDetail(h int) string {
	if d.selected == nil {
		return fitFrame("No resource selected. Enter opens a resource from Overview.", d.w, h)
	}
	body := strings.Split(d.renderMode2(max(1, h-2)), "\n")
	visible := max(1, h-2)
	offset := min(d.detailScroll, max(0, len(body)-visible))
	title := fmt.Sprintf("Resource: %s", d.selected.ID)
	footer := "j/k Scroll · Esc Back (keeps filter)"
	return fitFrame(title+"\n"+fitFrame(strings.Join(body[offset:], "\n"), d.w, visible)+"\n"+footer, d.w, h)
}
