package tui

import (
	"log/slog"
	"time"

	tea "charm.land/bubbletea/v2"
)

// messageTimeout is how long the help bar shows a message.
const messageTimeout = 2 * time.Second

// message says what came of something the user did. It takes the place of the
// help bar for a moment.
type message struct {
	text   string // empty if there's none
	failed bool
	seq    int // of the last one, so that only its own timer clears it
}

// clearMessageMsg clears the message with the same seq, if it's still shown.
type clearMessageMsg struct{ seq int }

// showMessage replaces the message, and returns a command that clears it later. It
// also logs it.
func (m *model) showMessage(text string, failed bool) tea.Cmd {
	return m.showMessageAs(text, text, failed)
}

// showMessageAs is like showMessage, but logs something else, such as with the name
// of an item.
func (m *model) showMessageAs(logged, text string, failed bool) tea.Cmd {
	level := slog.LevelInfo
	if failed {
		level = slog.LevelError
	}
	slog.Log(m.ctx, level, logged)
	m.message = message{text, failed, m.message.seq + 1}
	seq := m.message.seq
	return tea.Tick(messageTimeout, func(time.Time) tea.Msg { return clearMessageMsg{seq} })
}
