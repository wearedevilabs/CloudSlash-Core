// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// ── Validation Tests ─────────────────────────────────────────────────────────

func TestTableView_Validate(t *testing.T) {
	tests := []struct {
		name      string
		table     TableView
		wantErr   bool
		expectMsg string
	}{
		{
			name: "valid table",
			table: TableView{
				Headers: []string{"ID", "Name", "Region"},
				Rows: [][]string{
					{"1", "instance-1", "us-east-1"},
					{"2", "instance-2", "us-west-2"},
				},
				Footer: "Total: 2 instances",
			},
			wantErr: false,
		},
		{
			name: "exceeds max rows (1000)",
			table: TableView{
				Headers: []string{"ID"},
				Rows: func() [][]string {
					rows := make([][]string, 1001)
					for i := range rows {
						rows[i] = []string{string(rune(i))}
					}
					return rows
				}(),
			},
			wantErr:   true,
			expectMsg: "exceeds limit",
		},
		{
			name: "exceeds max cells per row",
			table: TableView{
				Headers: []string{"C1", "C2", "C3"},
				Rows: [][]string{
					make([]string, 21), // 21 cells > max 20
				},
			},
			wantErr:   true,
			expectMsg: "exceeds limit",
		},
		{
			name: "exceeds max cells in content",
			table: TableView{
				Headers: []string{"ID"},
				Rows: [][]string{
					{strings.Repeat("X", 501)}, // 501 chars > max 500
				},
			},
			wantErr:   true,
			expectMsg: "exceeds limit",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.table.Validate()
			if tt.wantErr {
				assert.Error(t, err)
				if tt.expectMsg != "" {
					assert.Contains(t, err.Error(), tt.expectMsg)
				}
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestFormView_Validate(t *testing.T) {
	tests := []struct {
		name      string
		form      FormView
		wantErr   bool
		expectMsg string
	}{
		{
			name: "valid form",
			form: FormView{
				Fields: []FormField{
					{Label: "Name", Value: "test", Type: "text"},
					{Label: "Enabled", Value: "true", Type: "boolean"},
				},
			},
			wantErr: false,
		},
		{
			name: "exceeds max fields (100)",
			form: FormView{
				Fields: func() []FormField {
					fields := make([]FormField, 101)
					for i := range fields {
						fields[i] = FormField{Label: "Field " + string(rune(i))}
					}
					return fields
				}(),
			},
			wantErr:   true,
			expectMsg: "exceeds limit",
		},
		{
			name: "empty label",
			form: FormView{
				Fields: []FormField{
					{Label: "", Value: "test"},
				},
			},
			wantErr:   true,
			expectMsg: "exceeds limit", // value is "<empty>"
		},
		{
			name: "label too long (100)",
			form: FormView{
				Fields: []FormField{
					{Label: strings.Repeat("X", 101), Value: "test"},
				},
			},
			wantErr:   true,
			expectMsg: "exceeds limit",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.form.Validate()
			if tt.wantErr {
				assert.Error(t, err)
				if tt.expectMsg != "" {
					assert.Contains(t, err.Error(), tt.expectMsg)
				}
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestTextView_Validate(t *testing.T) {
	tests := []struct {
		name      string
		text      TextView
		wantErr   bool
		expectMsg string
	}{
		{
			name: "valid text (small)",
			text: TextView{
				Content: strings.Repeat("Line 1\nLine 2\nLine 3\n", 10),
			},
			wantErr: false,
		},
		{
			name: "exceeds max content size (100KB)",
			text: TextView{
				Content: strings.Repeat("X", 100001), // 100001 chars > max 100000
			},
			wantErr:   true,
			expectMsg: "exceeds limit",
		},
		{
			name: "valid text with code highlighting",
			text: TextView{
				Content:           "function test() { return 42; }",
				HighlightLanguage: "go",
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.text.Validate()
			if tt.wantErr {
				assert.Error(t, err)
				if tt.expectMsg != "" {
					assert.Contains(t, err.Error(), tt.expectMsg)
				}
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

// ── Render Tests ───────────────────────────────────────────────────────────

func TestRenderTable(t *testing.T) {
	table := TableView{
		Headers: []string{"ID", "Name", "Type"},
		Rows: [][]string{
			{"1", "instance-1", "EC2"},
			{"2", "bucket-1", "S3"},
			{"3", "cluster-1", "EKS"},
		},
		Footer: "Total: 3 resources",
	}

	output, err := RenderTable(table, 60)
	assert.NoError(t, err)
	assert.NotEmpty(t, output)
	assert.Contains(t, output, "ID")
	assert.Contains(t, output, "instance-1")
	assert.Contains(t, output, "Total: 3 resources")
}

func TestRenderForm(t *testing.T) {
	form := FormView{
		Fields: []FormField{
			{Label: "Name", Value: "MyResource", Type: "text"},
			{Label: "Enabled", Value: "true", Type: "boolean", ReadOnly: true},
			{Label: "Config", Value: "{ \"key\": \"value\" }", Type: "code"},
		},
	}

	output, err := RenderForm(form, 50)
	assert.NoError(t, err)
	assert.NotEmpty(t, output)
	assert.Contains(t, output, "MyResource") // value from field 0
	assert.Contains(t, output, "Name")
	assert.Contains(t, output, "Enabled")
	assert.Contains(t, output, "true") // read-only values are shown, not hidden
	assert.Contains(t, output, "Config")
	assert.Contains(t, output, `{ "key": "value" }`) // code is shown on one line

	long := FormView{Fields: []FormField{{Label: "Properties", Value: strings.Repeat("x", 500), Type: "code", ReadOnly: true}, {Label: "After", Value: "visible", Type: "text"}}}
	out, err := RenderForm(long, 40)
	assert.NoError(t, err)
	assert.Equal(t, 2, strings.Count(out, "\n"), "a long value must stay on one line")
	assert.Contains(t, out, "visible")
}

func TestRenderText(t *testing.T) {
	text := TextView{
		Content:           "This is a multi-line\ntext content\nthat should be wrapped\naccording to the column width.",
		HighlightLanguage: "json",
	}

	output, err := RenderText(text, 40)
	assert.NoError(t, err)
	assert.NotEmpty(t, output)
	assert.Contains(t, output, "multi-line")
	assert.Contains(t, output, "wrapped")
}

func Test_RenderText_EmptyContent(t *testing.T) {
	text := TextView{Content: ""}
	_, err := RenderText(text, 50)
	assert.Error(t, err)
}

func Test_RenderTable_EmptyHeaders(t *testing.T) {
	table := TableView{Headers: []string{}}
	_, err := RenderTable(table, 50)
	assert.Error(t, err)
}

// ── Builder Tests ───────────────────────────────────────────────────────────

func TestViewModelBuilder_BuildTableView(t *testing.T) {
	builder := NewViewModelBuilder()

	table, err := builder.BuildTableView(
		[]string{"ID", "Name", "Region"},
		[][]string{{"1", "test", "us-east-1"}},
		"Total: 1",
	)

	assert.NoError(t, err)
	assert.NotNil(t, table)
	assert.Equal(t, "table", table.Type())
	assert.Equal(t, []string{"ID", "Name", "Region"}, table.Headers)
}

func TestViewModelBuilder_BuildFormView(t *testing.T) {
	builder := NewViewModelBuilder()

	fields := []FormField{
		{Label: "Config", Value: "enabled=true", Type: "boolean"},
	}

	form, err := builder.BuildFormView(fields)
	assert.NoError(t, err)
	assert.NotNil(t, form)
	assert.Equal(t, "form", form.Type())
	assert.Len(t, form.Fields, 1)
}

func TestViewModelBuilder_BuildTextView(t *testing.T) {
	builder := NewViewModelBuilder()

	text, err := builder.BuildTextView("Hello World", "go")
	assert.NoError(t, err)
	assert.NotNil(t, text)
	assert.Equal(t, "text", text.Type())
	assert.Equal(t, "Hello World", text.Content)
}

func TestViewModelBuilder_BuildInvalidTable(t *testing.T) {
	builder := NewViewModelBuilder()

	// Should fail with 1001 rows
	table, err := builder.BuildTableView(
		[]string{"ID"},
		func() [][]string {
			rows := make([][]string, 1001)
			for i := range rows {
				rows[i] = []string{string(rune(i))}
			}
			return rows
		}(),
		"",
	)

	assert.Error(t, err)
	assert.Nil(t, table)
}

func TestViewModelBuilder_BuildInvalidForm(t *testing.T) {
	builder := NewViewModelBuilder()

	// Should fail with empty label
	fields := []FormField{{Label: ""}}
	form, err := builder.BuildFormView(fields)
	assert.Error(t, err)
	assert.Nil(t, form)
}

func TestRenderFormWrapsProseButNotCode(t *testing.T) {
	prose := strings.Repeat("reclaim disk space ", 12)
	out, err := RenderForm(FormView{Fields: []FormField{{Label: "What to do", Value: prose, Type: "text", ReadOnly: true}}}, 50)
	assert.NoError(t, err)
	assert.Greater(t, strings.Count(out, "\n"), 1, "prose should wrap onto more lines")
	assert.LessOrEqual(t, strings.Count(out, "\n"), 4, "prose is capped at four lines")
	assert.Contains(t, out, "…")
}
