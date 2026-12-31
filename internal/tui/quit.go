package tui

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
)

// quitKey asks to confirm quitting, and then quits. It works everywhere.
var quitKey = key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl+c", "quit"))

// quitting asks to confirm that the user wants to quit.
type quitting struct {
	yes bool // is the selected answer
}

func (m model) handleQuitKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, quitKey, m.quitKeys.Yes),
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
	var warning string
	if m.form.isDraft() {
		warning = "What you're writing isn't saved."
	}
	return m.viewQuestion("Are you sure you want to quit?", warning, "To quit without confirmation press ctrl+c twice.", m.quitting.yes)
}
