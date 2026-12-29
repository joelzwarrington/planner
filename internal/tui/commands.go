package tui

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/todotxt"
)

// eventDays is how many days of events to show.
const eventDays = 30

// fileStamps tell whether the files changed, and whether the directory is linked
// to a space. They don't have when the link was saved, as every sync does that.
type fileStamps struct {
	tasks, events fileStamp
	linked        bool
}

// fileStamp is zero if the file can't be read.
type fileStamp struct {
	modified int64 // in Unix nanoseconds
	size     int64
}

func stampFiles() fileStamps {
	return fileStamps{stampFile(planner.TasksFile), stampFile(planner.EventsFile), planner.Linked()}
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

	dir string // that the files are in, to show to the user

	// If any files are missing, nothing else is loaded.
	missing []string

	tasks     []todotxt.Task // those to show, in order
	tasksErr  error
	calendar  []calendartxt.Event
	events    []calendartxt.Occurrence // of those in calendar, in order
	eventsErr error
}

// load is a command that reads the files.
func load() tea.Msg {
	// Changes made while reading have to look new to the next tick, so this comes
	// first.
	msg := loadedMsg{files: stampFiles(), today: planner.Today(), dir: currentDir()}

	if msg.missing = planner.MissingFiles(); len(msg.missing) > 0 {
		return msg
	}

	msg.tasks, msg.tasksErr = planner.LoadTasks()
	slices.SortStableFunc(msg.tasks, planner.CompareTasks)

	msg.calendar, msg.eventsErr = planner.LoadEvents()
	msg.events = planner.Occurrences(msg.calendar, msg.today, msg.today.AddDate(0, 0, eventDays-1))
	return msg
}

// currentDir returns the current directory to show to the user, with ~ for their
// home directory.
func currentDir() string {
	dir, err := os.Getwd()
	if err != nil {
		return "this directory"
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return dir
	}
	if rel, err := filepath.Rel(home, dir); err == nil && filepath.IsLocal(rel) {
		return filepath.Join("~", rel)
	}
	return dir
}

type createdMsg struct {
	names []string // of the files
	err   error
}

// createFiles returns a command that creates the named files, with example items if
// examples is set.
func createFiles(names []string, examples bool) tea.Cmd {
	return func() tea.Msg {
		for _, name := range names {
			if _, err := planner.InitFile(name, examples); err != nil && !errors.Is(err, fs.ErrExist) {
				return createdMsg{err: err}
			}
		}
		return createdMsg{names: names}
	}
}

type doneMsg struct {
	task todotxt.Task // as saved
	done bool
	err  error
}

// setDone returns a command that marks a task as done, or as not done. It doesn't
// matter if the task has changed since the user saw it.
func setDone(seen todotxt.Task, done bool) tea.Cmd {
	return func() tea.Msg {
		update := func(t *todotxt.Task) error {
			planner.SetDone(t, done, planner.Today())
			return nil
		}
		t, err := planner.UpdateTask(seen, update)
		if errors.Is(err, planner.ErrItemChanged) {
			t, err = planner.UpdateTask(t, update)
		}
		return doneMsg{t, done, err}
	}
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
