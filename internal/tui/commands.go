package tui

import (
	"cmp"
	"context"
	"os"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/todotxt"
)

// eventDays is how many days of events to show.
const eventDays = 30

// fileStamps tell whether the files changed.
type fileStamps struct{ tasks, events fileStamp }

// fileStamp is zero if the file can't be read.
type fileStamp struct {
	modified int64 // in Unix nanoseconds
	size     int64
}

func stampFiles() fileStamps {
	return fileStamps{stampFile(planner.TasksFile), stampFile(planner.EventsFile)}
}

func stampFile(name string) fileStamp {
	info, err := os.Stat(name)
	if err != nil {
		return fileStamp{}
	}
	return fileStamp{info.ModTime().UnixNano(), info.Size()}
}

type tickMsg struct {
	now   time.Time
	files fileStamps
}

// tick checks the time and the files in a second.
func tick() tea.Cmd {
	return tea.Tick(time.Second, func(now time.Time) tea.Msg {
		return tickMsg{now, stampFiles()}
	})
}

type loadedMsg struct {
	files fileStamps
	today time.Time

	tasks     []todotxt.Task // those to show, in order
	tasksErr  error
	events    []calendartxt.Occurrence
	eventsErr error
}

// load is a command that reads the files.
func load() tea.Msg {
	// Changes made while reading have to look new to the next tick, so this comes
	// first.
	msg := loadedMsg{files: stampFiles(), today: planner.Today()}

	msg.tasks, msg.tasksErr = planner.LoadTasks()
	msg.tasks = slices.DeleteFunc(msg.tasks, func(t todotxt.Task) bool { return t.Done })
	slices.SortStableFunc(msg.tasks, compareTasks)

	var events []calendartxt.Event
	events, msg.eventsErr = planner.LoadEvents()
	msg.events = planner.Occurrences(events, msg.today, msg.today.AddDate(0, 0, eventDays-1))
	return msg
}

// compareTasks orders tasks by priority and then by due date, with those that
// don't have one last.
func compareTasks(a, b todotxt.Task) int {
	if a.Priority != b.Priority {
		if a.Priority == todotxt.NoPriority || b.Priority == todotxt.NoPriority {
			return cmp.Compare(b.Priority, a.Priority)
		}
		return cmp.Compare(a.Priority, b.Priority)
	}
	dueA, okA := planner.Due(a)
	dueB, okB := planner.Due(b)
	switch {
	case okA && okB:
		return dueA.Compare(dueB)
	case okA:
		return -1
	case okB:
		return 1
	}
	return 0
}

type syncedMsg struct {
	changes []planner.SyncedChange
	err     error
}

// syncFiles returns a command that syncs the files.
func syncFiles(ctx context.Context) tea.Cmd {
	return func() tea.Msg {
		_, changes, err := planner.Sync(ctx, false)
		return syncedMsg{changes, err}
	}
}
