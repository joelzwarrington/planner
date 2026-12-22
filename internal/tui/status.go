package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

// messageTimeout is how long the status bar shows a message.
const messageTimeout = 2 * time.Second

// message says what came of something the user did. The status bar shows it for a
// moment, in place of the status.
type message struct {
	text   string // empty if there's none
	failed bool
	seq    int // of the last one, so that only its own timer clears it
}

// clearMessageMsg clears the message with the same seq, if it's still shown.
type clearMessageMsg struct{ seq int }

// showMessage replaces the message, and returns a command that clears it later.
func (m *model) showMessage(text string, failed bool) tea.Cmd {
	m.message = message{text, failed, m.message.seq + 1}
	seq := m.message.seq
	return tea.Tick(messageTimeout, func(time.Time) tea.Msg { return clearMessageMsg{seq} })
}
