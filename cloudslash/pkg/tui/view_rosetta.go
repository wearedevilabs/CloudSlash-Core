// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tui

import (
	"fmt"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/provenance"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type RosettaView struct {
	viewport viewport.Model
	crn      string
	blame    *provenance.BlameInfo
	isActive bool
}

func NewRosettaView() *RosettaView {
	return &RosettaView{
		viewport: viewport.New(0, 0),
	}
}

func (m *RosettaView) SetSize(width, height int) {
	m.viewport.Width = width
	m.viewport.Height = height
	m.renderContent()
}

func (m *RosettaView) LoadProvenance(crn string) tea.Cmd {
	return func() tea.Msg {
		return rosettaLoadedMsg{
			CRN: crn,
			Err: fmt.Errorf("source location is unavailable for %s", crn),
		}
	}
}

type rosettaLoadedMsg struct {
	CRN   string
	Blame *provenance.BlameInfo
	Err   error
}

func (m *RosettaView) Update(msg tea.Msg) (*RosettaView, tea.Cmd) {
	switch msg := msg.(type) {
	case rosettaLoadedMsg:
		m.crn = msg.CRN
		m.blame = msg.Blame
		m.renderContent()
		return m, nil
	}

	if m.isActive {
		var cmd tea.Cmd
		m.viewport, cmd = m.viewport.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m *RosettaView) renderContent() {
	if m.blame == nil {
		if m.crn != "" {
			m.viewport.SetContent(fmt.Sprintf("Provenance unavailable for %s.\nThe selected resource did not expose a source location.", m.crn))
			return
		}
		m.viewport.SetContent("Loading Git Blame Analysis...")
		return
	}

	var b strings.Builder

	titleStyle := lipgloss.NewStyle().Bold(true).Foreground(ColorTextPrimary).MarginBottom(1)
	authorStyle := lipgloss.NewStyle().Foreground(ColorOchre).Bold(true)
	hashStyle := lipgloss.NewStyle().Foreground(ColorTextCaption)

	b.WriteString(titleStyle.Render("Rosetta Engine: AST-to-Git Resolution\n\n"))
	b.WriteString(fmt.Sprintf("CRN:      %s\n", m.crn))
	b.WriteString("Source:   resolved from resource metadata\n")
	b.WriteString("\n--- GIT BLAME ---\n")
	b.WriteString(fmt.Sprintf("Author:   %s\n", authorStyle.Render(m.blame.Author)))
	b.WriteString(fmt.Sprintf("Commit:   %s\n", hashStyle.Render(m.blame.Hash)))
	b.WriteString(fmt.Sprintf("Message:  %s\n", m.blame.Message))

	m.viewport.SetContent(b.String())
}

func (m *RosettaView) View() string {
	if !m.isActive {
		return ""
	}
	border := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(ColorDivider).Padding(1, 2)
	return border.Width(m.viewport.Width).Height(m.viewport.Height).Render(m.viewport.View())
}
