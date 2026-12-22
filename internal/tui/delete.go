package tui

import (
	"fmt"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/todotxt"
)

// deletion is of a task or an event, as the user saw it, that they're asked to
// confirm.
type deletion struct {
	task  *todotxt.Task
	event *calendartxt.Event
}

type deletedMsg struct {
	deletion
	err error
}

// question asks to confirm it in the status bar.
func (d deletion) question() string {
	if d.task != nil {
		title, _ := planner.TaskTitle(*d.task)
		return fmt.Sprintf("Delete “%s”?", title)
	}
	title, _ := planner.EventTitle(*d.event)
	if d.event.Repeat != nil || len(d.event.Also) > 0 {
		return fmt.Sprintf("Delete all repeats of “%s”?", title)
	}
	return fmt.Sprintf("Delete “%s”?", title)
}

// run is a command that deletes it.
func (d deletion) run() tea.Msg {
	if d.task != nil {
		return deletedMsg{d, planner.DeleteTask(*d.task)}
	}
	return deletedMsg{d, planner.DeleteEvent(*d.event)}
}

// askToDelete asks to confirm deleting the selected item.
func (m *model) askToDelete() {
	if m.focus == paneEvents {
		e := m.calendar[m.events[m.selected[paneEvents]].Index]
		m.deleting = &deletion{event: &e}
	} else {
		t := m.tasks[m.selected[paneTasks]]
		m.deleting = &deletion{task: &t}
	}
	m.layout()
}

func (m model) handleDeleteKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch {
	case key.Matches(msg, m.deleteKeys.Quit):
		return m, tea.Quit
	case key.Matches(msg, m.deleteKeys.Confirm):
		cmd = m.deleting.run
	case !key.Matches(msg, m.deleteKeys.Cancel):
		return m, nil
	}
	m.deleting = nil
	m.layout()
	return m, cmd
}

func (m model) handleDeleted(msg deletedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		return m, tea.Batch(m.showMessage("Couldn't delete it: "+msg.err.Error(), true), m.startLoad())
	}
	text := "Event deleted"
	if msg.task != nil {
		text = "Task deleted"
		if i := planner.FindTask(m.done, *msg.task); i >= 0 {
			m.done = planner.Remove(m.done, []int{i}) // it can't be reopened anymore
			m.layout()
		}
	}
	return m, tea.Batch(m.showMessage(text, false), m.loadAndSync())
}
