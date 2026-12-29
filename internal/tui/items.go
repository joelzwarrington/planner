package tui

import (
	"fmt"
	"slices"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/todotxt"
)

// itemRef is a task or an occurrence of an event as the user saw it, to find it
// again once the files have changed.
type itemRef struct {
	task  *todotxt.Task
	event *calendartxt.Event // that it's an occurrence of
	start time.Time          // of the occurrence
}

// refAt returns a reference to one of items, or a zero one if there's no such item.
func (m model) refAt(items []planner.DayItem, i int) itemRef {
	switch {
	case i < 0 || i >= len(items):
		return itemRef{}
	case items[i].Task != nil:
		return itemRef{task: items[i].Task}
	}
	o := items[i].Event
	e := m.calendar[o.Index]
	return itemRef{event: &e, start: o.Start}
}

// find returns the index in items of what ref is to, or -1. Of an event that
// repeats, that's the closest occurrence.
func (m model) find(items []planner.DayItem, ref itemRef) int {
	found := -1
	switch {
	case ref.task != nil:
		if i := planner.FindTask(m.tasks, *ref.task); i >= 0 {
			found = slices.IndexFunc(items, func(item planner.DayItem) bool { return item.Task == &m.tasks[i] })
		}
	case ref.event != nil:
		index := planner.FindEvent(m.calendar, *ref.event)
		var closest time.Duration
		for i, item := range items {
			if item.Event == nil || item.Event.Index != index {
				continue
			}
			if away := item.Event.Start.Sub(ref.start).Abs(); found < 0 || away < closest {
				found, closest = i, away
			}
		}
	}
	return found
}

// dayItems returns what's on the selected day of the calendar.
func (m model) dayItems() []planner.DayItem {
	if m.day.IsZero() {
		return nil
	}
	y, month, d := m.day.Date()
	return planner.Days(m.calendar, m.tasks, time.Date(y, month, d, 0, 0, 0, 0, time.Local), 1)[0].Items
}

// selectedItem returns the item that keys are for. In the calendar there may be
// none, as it's the day that's selected first.
func (m model) selectedItem() (planner.DayItem, bool) {
	items, i := m.items, m.selected
	if m.mode == modeCalendar {
		items, i = m.dayItems(), m.dayItem
	}
	if i < 0 || i >= len(items) {
		return planner.DayItem{}, false
	}
	return items[i], true
}

// setItems replaces what's in the files. It selects what was just saved, or else the
// same items as before.
func (m *model) setItems(tasks []todotxt.Task, calendar []calendartxt.Event, events []calendartxt.Occurrence) {
	inList, onDay := m.refAt(m.items, m.selected), m.refAt(m.dayItems(), m.dayItem)
	m.tasks, m.calendar, m.events = tasks, calendar, events
	m.agenda = planner.Agenda(tasks, events, m.today, time.Local)
	m.items = nil
	for _, g := range m.agenda {
		m.items = append(m.items, g.Items...)
	}

	if m.saved != nil && m.isLoaded(*m.saved) {
		// Of the event that was selected, it's still the same occurrence.
		savedRef := func(before itemRef) itemRef {
			ref := itemRef{task: m.saved.task, event: m.saved.event}
			if ref.event != nil {
				ref.start = ref.event.Start
				if before.event != nil && planner.FindEvent(calendar, *before.event) == planner.FindEvent(calendar, *ref.event) {
					ref.start = before.start
				}
			}
			return ref
		}
		if ref := savedRef(inList); m.find(m.items, ref) >= 0 {
			inList = ref
		} else if m.mode == modeList {
			m.message.text = "" // the notice says more
			m.notice = fmt.Sprintf("Saved, but it isn't in the next %d days: %s", eventDays, planner.EventSummary(*ref.event))
		}
		if ref := savedRef(onDay); m.find(m.dayItems(), ref) >= 0 {
			onDay = ref
		}
		m.saved = nil
	}

	if i := m.find(m.items, inList); i >= 0 {
		m.selected = i
	} else { // it's gone, so select what took its place
		m.selected = max(0, min(m.selected, len(m.items)-1))
	}
	m.dayItem = m.find(m.dayItems(), onDay)
	m.form.names = m.itemNames()
}

// isLoaded reports whether the files that were loaded have what was saved.
func (m model) isLoaded(saved savedMsg) bool {
	if saved.task != nil {
		return planner.FindTask(m.tasks, *saved.task) >= 0
	}
	return planner.FindEvent(m.calendar, *saved.event) >= 0
}

// itemNames returns the projects and contexts to choose from, by their prefix.
func (m model) itemNames() map[string][]planner.NameCount {
	var projects, contexts [][]string
	for _, t := range m.tasks {
		projects, contexts = append(projects, t.Projects), append(contexts, t.Contexts)
	}
	for _, e := range m.calendar {
		projects, contexts = append(projects, e.Projects), append(contexts, e.Contexts)
	}
	return map[string][]planner.NameCount{
		planner.KeyProject: planner.CountNames(projects),
		planner.KeyContext: planner.CountNames(contexts),
	}
}

// goTo selects an item in the list, unless it's gone.
func (m *model) goTo(ref itemRef) {
	i := m.find(m.items, ref)
	if i < 0 {
		m.notice = "That was changed or deleted"
		return
	}
	m.saved = nil // the user chose another
	m.mode, m.selected = modeList, i
	m.layout()
}

// moveSelection selects another item in the list if the key is for that.
func (m *model) moveSelection(msg tea.KeyPressMsg) {
	count := len(m.items)
	if count == 0 {
		return
	}
	height := m.main.Height()
	to := m.selected
	switch {
	case key.Matches(msg, m.keys.Up):
		to--
	case key.Matches(msg, m.keys.Down):
		to++
	case key.Matches(msg, m.keys.PageUp):
		to = m.itemAway(-height)
	case key.Matches(msg, m.keys.PageDown):
		to = m.itemAway(height)
	case key.Matches(msg, m.keys.HalfPageUp):
		to = m.itemAway(-height / 2)
	case key.Matches(msg, m.keys.HalfPageDown):
		to = m.itemAway(height / 2)
	default:
		return
	}
	m.saved = nil // the user chose another
	m.selected = max(0, min(to, count-1))
	m.layout() // as the keys depend on it
}

// itemAway returns the index of the item that is a number of lines from the
// selected one, and at least the next or previous one. It may be out of range.
func (m *model) itemAway(lines int) int {
	starts, selected := m.lines, m.selected
	line := starts[selected] + lines
	if lines < 0 {
		i := selected - 1
		for i > 0 && starts[i-1] >= line {
			i--
		}
		return i
	}
	i := selected + 1
	for i+2 < len(starts) && starts[i+1] <= line {
		i++
	}
	return i
}

// moveDay selects another day in the calendar, or another item on the day, if the
// key is for that.
func (m *model) moveDay(msg tea.KeyPressMsg) {
	day, item := m.day, -1
	switch {
	case key.Matches(msg, m.keys.PreviousItem):
		item = max(-1, m.dayItem-1)
	case key.Matches(msg, m.keys.NextItem):
		item = min(m.dayItem+1, len(m.dayItems())-1)
	case key.Matches(msg, m.keys.Left):
		day = day.AddDate(0, 0, -1)
	case key.Matches(msg, m.keys.Right):
		day = day.AddDate(0, 0, 1)
	case key.Matches(msg, m.keys.Up):
		day = day.AddDate(0, 0, -7)
	case key.Matches(msg, m.keys.Down):
		day = day.AddDate(0, 0, 7)
	case key.Matches(msg, m.keys.PageUp):
		day = addMonths(day, -1)
	case key.Matches(msg, m.keys.PageDown):
		day = addMonths(day, 1)
	case key.Matches(msg, m.keys.Today):
		day = m.today
	default:
		return
	}
	m.saved = nil // the user chose another
	m.day, m.dayItem = day, item
	m.layout()
}

// toggleDone marks the selected task as done, or as not done if it was.
func (m *model) toggleDone() tea.Cmd {
	item, _ := m.selectedItem()
	seen := *item.Task
	changed := seen
	planner.SetDone(&changed, !seen.Done, m.today)

	// Don't wait for the file, so that the key can be pressed again for the next
	// task.
	m.saved = nil
	rest := planner.Remove(m.tasks, []int{planner.FindTask(m.tasks, seen)})
	if !changed.Done {
		m.saved = &savedMsg{task: &changed}
		if undo := planner.FindTask(m.done, seen); undo >= 0 {
			m.done = planner.Remove(m.done, []int{undo})
		}
	} else if m.mode == modeList {
		// The selected item is the next one, unless that's already completed.
		m.setItems(rest, m.calendar, m.events)
		for m.selected > 0 && isDone(m.items[m.selected]) {
			m.selected--
		}
	}
	tasks := append(slices.Clone(rest), changed)
	slices.SortStableFunc(tasks, planner.CompareTasks)
	m.setItems(tasks, m.calendar, m.events)
	if m.mode == modeCalendar { // where it stays in its place
		m.dayItem = m.find(m.dayItems(), itemRef{task: &changed})
	}
	m.layout()
	return setDone(seen, changed.Done)
}

func isDone(item planner.DayItem) bool { return item.Task != nil && item.Task.Done }
