// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

// ViewModel represents a UI information model for TUI views.
// It defines the contract for all view types.
type ViewModel interface {
	Type() string // "table", "form", "text"
}

// ── Table View ───────────────────────────────────────────────────────────────

// TableView presents data in a tabular format.
type TableView struct {
	Headers []string
	Rows    [][]string
	Footer  string
}

// TypeName returns the type name for this view model.
func (t *TableView) Type() string {
	return "table"
}

// Validate ensures the table is within allowed size limits.
func (t *TableView) Validate() error {
	const maxRows = 1000
	const maxCellsPerRow = 20
	const maxCellChars = 500

	if len(t.Rows) > maxRows {
		return &ValidationError{
			Name:  "TableView",
			Field: "Rows",
			Limit: maxRows,
			Value: len(t.Rows),
		}
	}

	for i, row := range t.Rows {
		if len(row) > maxCellsPerRow {
			return &ValidationError{
				Name:  "TableView",
				Field: fmt.Sprintf("Row[%d]", i),
				Limit: maxCellsPerRow,
				Value: len(row),
			}
		}

		for j, cell := range row {
			if len(cell) > maxCellChars {
				return &ValidationError{
					Name:  "TableView",
					Field: fmt.Sprintf("Cell[%d][%d]", i, j),
					Limit: maxCellChars,
					Value: len(cell),
				}
			}
		}
	}

	return nil
}

// ── Rendering Functions for Table View ───────────────────────────────────────

// RenderTable renders a TableView using lipgloss with automatic column width calculation.
func RenderTable(t TableView, width int) (string, error) {
	if len(t.Headers) == 0 {
		return "", &RenderError{Position: "RenderTable", Message: "empty headers"}
	}

	// Calculate column widths
	colWidths := make([]int, len(t.Headers))
	for i, header := range t.Headers {
		w := lipgloss.Width(header)
		if w > colWidths[i] {
			colWidths[i] = w
		}
	}

	for _, row := range t.Rows {
		for i, cell := range row {
			if i >= len(colWidths) {
				continue
			}
			w := lipgloss.Width(cell)
			if w > colWidths[i] {
				colWidths[i] = w
			}
		}
	}

	// Calculate total width needed
	totalWidth := 2 // padding
	for _, w := range colWidths {
		totalWidth += w + 2 // cell padding
	}

	// Cap at requested width - 10 for margins
	if totalWidth > width-10 {
		scale := float64(width-10) / float64(totalWidth)
		for i, w := range colWidths {
			colWidths[i] = int(float64(w) * scale)
			if colWidths[i] < 10 {
				colWidths[i] = 10
			}
		}
		totalWidth = 0
		for _, w := range colWidths {
			totalWidth += w + 2
		}
	}

	var sb strings.Builder

	headerRow := strings.Repeat("─", totalWidth)
	sb.WriteString(headerRow + "\n")

	sep := "|"
	for i, w := range colWidths {
		sep += " " + sViolet.Render(lipgloss.NewStyle().MaxWidth(w).Render(t.Headers[i])) + " "
	}
	sb.WriteString(sGray.Render(lipgloss.NewStyle().MaxWidth(totalWidth).Render(strings.TrimSuffix(sep, " "))) + "\n")

	headerRow2 := strings.Repeat("─", totalWidth)
	sb.WriteString(headerRow2 + "\n")

	for _, row := range t.Rows {
		sep = "|"
		for i, cell := range row {
			if i >= len(colWidths) {
				break
			}
			sep += " " + sGray.Render(lipgloss.NewStyle().MaxWidth(colWidths[i]).Render(cell)) + " "
		}
		sb.WriteString(sGray.Render(lipgloss.NewStyle().MaxWidth(totalWidth).Render(strings.TrimRight(sep, " "))) + "\n")
	}

	if t.Footer != "" {
		footerRow := strings.Repeat("─", totalWidth)
		sb.WriteString(footerRow + "\n")
		sb.WriteString(sGray.Render(lipgloss.NewStyle().MaxWidth(totalWidth).Render("  "+t.Footer+"  ")) + "\n")
	}

	return sb.String(), nil
}

// ── Rendering Functions for Form View ─────────────────────────────────────────

// RenderForm renders a FormView using lipgloss with proper field formatting.
func RenderForm(f FormView, width int) (string, error) {
	if len(f.Fields) == 0 {
		return "", &RenderError{Position: "RenderForm", Message: "empty fields"}
	}

	labelW := 0
	for _, field := range f.Fields {
		labelW = max(labelW, lipgloss.Width(field.Label))
	}
	labelW = min(labelW, 22)

	var sb strings.Builder
	for _, field := range f.Fields {
		label := field.Label
		if lipgloss.Width(label) > labelW {
			label = label[:max(0, labelW-1)] + "…"
		}
		label += strings.Repeat(" ", max(0, labelW-lipgloss.Width(label)))

		// Code values stay on one line so a large JSON blob can never push the
		// other fields out of view. Prose wraps under the label, up to four lines.
		value := strings.Join(strings.Fields(field.Value), " ")
		room := max(8, width-labelW-3)
		lines := wrapValue(value, room, 1)
		if field.Type != "code" {
			lines = wrapValue(value, room, 4)
		}

		for i, ln := range lines {
			var styled string
			switch {
			case field.Type == "code" || field.ReadOnly:
				styled = sGray.Render(ln)
			case field.Type == "number":
				styled = sOrange.Render(ln)
			case field.Type == "boolean" && ln == "true":
				styled = sEmerald.Render(ln)
			case field.Type == "boolean":
				styled = sRose.Render(ln)
			default:
				styled = sGray.Render(ln)
			}
			lead := label
			if i > 0 {
				lead = strings.Repeat(" ", labelW)
			}
			sb.WriteString(sViolet.Render(lead) + "  " + styled + "\n")
		}
	}

	return sb.String(), nil
}

// ── Form View ───────────────────────────────────────────────────────────────

// FormView presents a collection of input fields.
type FormView struct {
	Fields []FormField
}

// TypeName returns the type name for this view model.
func (f *FormView) Type() string {
	return "form"
}

// Validate ensures the form is within allowed field limits.
func (f *FormView) Validate() error {
	const maxFields = 100

	if len(f.Fields) > maxFields {
		return &ValidationError{
			Name:  "FormView",
			Field: "Fields",
			Limit: maxFields,
			Value: len(f.Fields),
		}
	}

	for i, field := range f.Fields {
		if field.Label == "" {
			return &ValidationError{
				Name:  "FormView",
				Field: fmt.Sprintf("Field[%d].Label", i),
				Limit: 0,
				Value: "<empty>",
			}
		}

		if len(field.Label) > 100 {
			return &ValidationError{
				Name:  "FormView",
				Field: fmt.Sprintf("Field[%d].Label", i),
				Limit: 100,
				Value: len(field.Label),
			}
		}

		if field.Type == "code" && len(field.Value) > 5000 {
			return &ValidationError{
				Name:  "FormView",
				Field: fmt.Sprintf("Field[%d].Value", i),
				Limit: 5000,
				Value: len(field.Value),
			}
		}
	}

	return nil
}

// ── Text View ───────────────────────────────────────────────────────────────

// TextView presents text content, optionally with syntax highlighting.
type TextView struct {
	Content           string
	HighlightLanguage string // for code blocks (e.g., "json", "yaml", "go")
}

// TypeName returns the type name for this view model.
func (t *TextView) Type() string {
	return "text"
}

// Validate ensures the text view is within size limits.
func (t *TextView) Validate() error {
	const maxContent = 100000 // 100KB of text

	if len(t.Content) > maxContent {
		return &ValidationError{
			Name:  "TextView",
			Field: "Content",
			Limit: maxContent,
			Value: len(t.Content),
		}
	}

	return nil
}

// ── Form Field ─────────────────────────────────────────────────────────────

// FormField describes a single form input field.
type FormField struct {
	Label    string
	Value    string
	Type     string // "text", "number", "boolean", "code"
	ReadOnly bool
}

// ── Validation Error ─────────────────────────────────────────────────────────

// ValidationError represents a validation error in a view model.
type ValidationError struct {
	Name  string
	Field string
	Limit int
	Value interface{}
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("%s.%s: value %v exceeds limit %d", e.Name, e.Field, e.Value, e.Limit)
}

// ── Rendering Errors ─────────────────────────────────────────────────────────

// RenderError represents an error during rendering.
type RenderError struct {
	Position string
	Message  string
}

func (e *RenderError) Error() string {
	return fmt.Sprintf("render error at %s: %s", e.Position, e.Message)
}

// ── View Model Builder ───────────────────────────────────────────────────────

// ViewModelBuilder creates typed view models from data.
type ViewModelBuilder struct{}

// NewViewModelBuilder creates a new builder instance.
func NewViewModelBuilder() *ViewModelBuilder {
	return &ViewModelBuilder{}
}

// BuildTableView creates a table view from headers and rows.
func (b *ViewModelBuilder) BuildTableView(headers []string, rows [][]string, footer string) (*TableView, error) {
	tv := &TableView{
		Headers: headers,
		Rows:    rows,
		Footer:  footer,
	}
	if err := tv.Validate(); err != nil {
		return nil, err
	}
	return tv, nil
}

// BuildFormView creates a form view from fields.
func (b *ViewModelBuilder) BuildFormView(fields []FormField) (*FormView, error) {
	fv := &FormView{
		Fields: fields,
	}
	if err := fv.Validate(); err != nil {
		return nil, err
	}
	return fv, nil
}

// RenderText renders a TextView using lipgloss with word wrapping.
func RenderText(tv TextView, width int) (string, error) {
	if tv.Content == "" {
		return "", &RenderError{Position: "RenderText", Message: "empty content"}
	}

	// Word wrap for display
	lines := []string{}
	currentLine := ""
	for _, word := range strings.Fields(tv.Content) {
		if currentLine == "" {
			currentLine = word
		} else if len(currentLine)+1+len(word) <= width-4 {
			currentLine += " " + word
		} else {
			lines = append(lines, currentLine)
			currentLine = word
		}
	}
	if currentLine != "" {
		lines = append(lines, currentLine)
	}

	var sb strings.Builder
	for _, line := range lines {
		if tv.HighlightLanguage == "json" || tv.HighlightLanguage == "yaml" {
			sb.WriteString(sDim.Render(lipgloss.NewStyle().MaxWidth(width).Render(line)) + "\n")
		} else {
			sb.WriteString(sGray.Render(lipgloss.NewStyle().MaxWidth(width).Render(line)) + "\n")
		}
	}

	return sb.String(), nil
}

// BuildTextView creates a text view from content and optional highlight language.
func (b *ViewModelBuilder) BuildTextView(content string, highlightLanguage string) (*TextView, error) {
	tv := &TextView{
		Content:           content,
		HighlightLanguage: highlightLanguage,
	}
	if err := tv.Validate(); err != nil {
		return nil, err
	}
	return tv, nil
}

// wrapValue breaks text at spaces into lines of at most width cells, keeping at
// most maxLines lines and ending the last with an ellipsis when text was cut.
func wrapValue(text string, width, maxLines int) []string {
	if text == "" {
		return []string{""}
	}
	var lines []string
	cur := ""
	for _, word := range strings.Fields(text) {
		for lipgloss.Width(word) > width {
			cut := []rune(word)[:width]
			if cur != "" {
				lines = append(lines, cur)
				cur = ""
			}
			lines = append(lines, string(cut))
			word = string([]rune(word)[width:])
		}
		switch {
		case cur == "":
			cur = word
		case lipgloss.Width(cur)+1+lipgloss.Width(word) <= width:
			cur += " " + word
		default:
			lines = append(lines, cur)
			cur = word
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		last := []rune(lines[maxLines-1])
		if len(last) >= width {
			last = last[:width-1]
		}
		lines[maxLines-1] = string(last) + "…"
	}
	return lines
}
