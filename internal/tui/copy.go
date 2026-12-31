package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/atotto/clipboard"

	"joelw.dev/planner/internal/planner"
)

// selectedLine returns the selected item as it's written in its file, without its
// ID, and what kind of item it is. Of an event that repeats, that's all of it.
func (m model) selectedLine() (line, kind string) {
	item, _ := m.selectedItem()
	if item.Task != nil {
		return planner.TaskText(*item.Task), "Task"
	}
	return planner.EventText(m.calendar[item.Event.Index]), "Event"
}

// copySelected copies the selected item to the clipboard.
func (m *model) copySelected() tea.Cmd {
	line, kind := m.selectedLine()
	return tea.Batch(copyText(line), m.showMessage(kind+" copied", false))
}

// copyText returns a command that copies text through the terminal, which also works
// over SSH, and with the system's own tools, as not all terminals support that.
func copyText(text string) tea.Cmd {
	return tea.Batch(tea.SetClipboard(text), func() tea.Msg {
		_ = clipboard.WriteAll(text) // there may be no such tool, such as over SSH
		return nil
	})
}
