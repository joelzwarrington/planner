package tui

import (
	"fmt"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/todotxt"
)

// deletion is of a task or an event, as the user saw it, that they're asked to
// confirm.
type deletion struct {
	task  *todotxt.Task
	event *calendartxt.Event
	yes   bool // is the selected answer, which it isn't at first as this can't be undone
}

type deletedMsg struct {
	deletion
	err error
}

// question asks to confirm it.
func (d deletion) question() string {
	if d.task != nil {
		title, _ := planner.TaskTitle(*d.task)
		return fmt.Sprintf("Delete “%s”?", shorten(title))
	}
	title, _ := planner.EventTitle(*d.event)
	title = shorten(title)
	if d.event.Repeat != nil || len(d.event.Also) > 0 {
		return fmt.Sprintf("Delete all repeats of “%s”?", title)
	}
	return fmt.Sprintf("Delete “%s”?", title)
}

// shorten cuts off a title that would leave no room for the buttons.
func shorten(title string) string { return ansi.Truncate(clean(title), 80, "…") }

// log returns what to log about it, given what was done.
func (d deletion) log(verb string) string {
	if d.task != nil {
		return planner.TaskLog(verb, *d.task)
	}
	return planner.EventLog(verb, *d.event)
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
	item, _ := m.selectedItem()
	if item.Task != nil {
		t := *item.Task
		m.deleting = &deletion{task: &t}
	} else {
		e := m.calendar[item.Event.Index]
		m.deleting = &deletion{event: &e}
	}
	m.layout()
}

func (m model) handleDeleteKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch {
	case key.Matches(msg, m.deleteKeys.Yes),
		key.Matches(msg, m.deleteKeys.Confirm) && m.deleting.yes:
		cmd = m.deleting.run
	case key.Matches(msg, m.deleteKeys.Switch):
		d := *m.deleting
		d.yes = !d.yes
		m.deleting = &d
		return m, nil
	case !key.Matches(msg, m.deleteKeys.No, m.deleteKeys.Confirm):
		return m, nil
	}
	m.deleting = nil
	m.layout()
	return m, cmd
}

func (m model) handleDeleted(msg deletedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		return m, tea.Batch(m.showMessageAs(msg.log("Couldn't remove")+": "+msg.err.Error(), "Couldn't delete it: "+msg.err.Error(), true), m.startLoad())
	}
	text := "Event deleted"
	if msg.task != nil {
		text = "Task deleted"
		if i := planner.FindTask(m.done, *msg.task); i >= 0 {
			m.done = planner.Remove(m.done, []int{i}) // it can't be reopened anymore
			m.layout()
		}
	}
	return m, tea.Batch(m.showMessageAs(msg.log("Removed"), text, false), m.loadAndSync())
}
