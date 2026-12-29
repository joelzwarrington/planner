package tui

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// quitKey asks to confirm quitting, and then quits. It works everywhere.
var quitKey = key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl+c", "quit"))

// quitting asks to confirm that the user wants to quit.
type quitting struct {
	yes bool // is the selected answer
}

func (m model) handleQuitKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.quitKeys.Quit, m.quitKeys.Yes),
		key.Matches(msg, m.quitKeys.Confirm) && m.quitting.yes:
		return m, tea.Quit
	case key.Matches(msg, m.quitKeys.Switch):
		m.quitting = &quitting{yes: !m.quitting.yes}
	case key.Matches(msg, m.quitKeys.No, m.quitKeys.Confirm):
		m.quitting = nil
		m.layout()
	}
	return m, nil
}

func (m model) viewQuit() string {
	button := func(text string, selected bool) string {
		style := m.styles.button
		if selected {
			style = m.styles.selectedDay
		}
		// The first letter is the key for it.
		return style.Render("   ") + style.Underline(true).Render(text[:1]) + style.Render(text[1:]+"   ")
	}
	box := m.styles.focusedPane.Padding(1, 2)
	text := lipgloss.NewStyle().Align(lipgloss.Center).Width(max(1, min(m.width-box.GetHorizontalFrameSize(), 32)))
	rows := []string{text.Render("Are you sure you want to quit?")}
	if m.form.isDraft() {
		rows = append(rows, text.Inherit(m.styles.alert).Render("What you're writing isn't saved."))
	}
	rows = append(rows,
		text.Render(button("Yep!", m.quitting.yes)+" "+button("Nope", !m.quitting.yes)),
		text.Inherit(m.styles.muted).Render("To quit without confirmation press ctrl+c twice."))
	return box.Render(strings.Join(rows, "\n\n"))
}
