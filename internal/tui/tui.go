// Package tui is planner's interactive terminal interface. It shows the tasks and
// upcoming events in the current directory, lets the user add, edit and complete tasks, and
// keeps them synced.
package tui

import (
	"context"
	"errors"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/syncer"
	"joelw.dev/planner/todotxt"
)

const (
	// syncInterval is how often to sync when nothing changes here.
	syncInterval = time.Minute
	// syncDelay is how long to wait after a file changes, as more changes may
	// follow.
	syncDelay = 2 * time.Second
)

// Run shows the interface until the user quits.
func Run(ctx context.Context) error {
	// Quitting cancels a sync that's in progress.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	_, err := tea.NewProgram(newModel(ctx, time.Now()), tea.WithContext(ctx)).Run()
	return err
}

type pane int

const (
	paneTasks pane = iota
	paneEvents
	paneCount
)

// model is the state of the interface. Update never blocks: anything slow, such as
// using files or the network, is done by the commands in commands.go.
type model struct {
	ctx context.Context // for syncing, as Update isn't given one
	now time.Time       // as of the last tick

	tasks   []todotxt.Task
	events  []calendartxt.Occurrence
	files   fileStamps // when they were last loaded
	today   time.Time  // the date they were last loaded on
	loading bool
	loadErr error

	missing   []string // files to ask about creating
	dir       string   // that they're missing from
	createErr error

	selected  int            // index of a task
	taskLines []int          // the line that each task starts on, and where they end
	saved     *todotxt.Task  // to select once it's loaded
	form      *taskForm      // nil unless it's shown
	done      []todotxt.Task // marked as done here, which can be undone
	doneErr   error

	syncing   bool
	nextSync  time.Time
	lastSync  time.Time // zero if there wasn't one
	syncErr   error
	conflicts int // items that both sides changed, since starting

	focus         pane
	panes         [paneCount]viewport.Model
	width, height int
	keys          keyMap
	formKeys      formKeyMap
	createKeys    createKeyMap
	help          help.Model
	styles        styles
}

// newModel returns a model that is waiting for the commands from Init.
func newModel(ctx context.Context, now time.Time) model {
	m := model{
		ctx:        ctx,
		now:        now,
		loading:    true,
		keys:       newKeyMap(),
		formKeys:   newFormKeyMap(),
		createKeys: newCreateKeyMap(),
		help:       help.New(),
		styles:     newStyles(true),
	}
	for i := range m.panes {
		m.panes[i] = viewport.New()
	}
	return m
}

func (m model) Init() tea.Cmd {
	// Loading tells whether to sync.
	return tea.Batch(load, tick(), tea.RequestBackgroundColor)
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.layout()

	case tea.BackgroundColorMsg:
		m.styles = newStyles(msg.IsDark())
		m.help.Styles = help.DefaultStyles(msg.IsDark())
		m.layout()

	case tea.KeyPressMsg:
		return m.handleKey(msg)

	case tickMsg:
		m.now = msg.now
		cmds := []tea.Cmd{tick()}
		if msg.files != m.files || planner.DaysBetween(m.today, m.now) != 0 {
			cmds = append(cmds, m.startLoad())
		}
		if !m.now.Before(m.nextSync) {
			cmds = append(cmds, m.startSync())
		}
		return m, tea.Batch(cmds...)

	case loadedMsg:
		first, couldSync := m.today.IsZero(), m.canSync()
		m.loading = false
		if !first && msg.files != m.files {
			// This may be from our own sync, in which case the next one finds
			// nothing to do. Assuming so could miss a change by the user.
			m.nextSync = m.now.Add(syncDelay)
		}
		m.files, m.today = msg.files, msg.today
		m.missing, m.dir = msg.missing, msg.dir
		if len(m.missing) > 0 {
			m.loadErr = nil
			m.layout()
			return m, nil
		}
		m.createErr = nil
		// Keep what was there if a file is invalid, as it may be half edited.
		if msg.tasksErr == nil {
			m.setTasks(msg.tasks)
		}
		if msg.eventsErr == nil {
			m.events = msg.events
		}
		m.loadErr = errors.Join(msg.tasksErr, msg.eventsErr)
		m.layout()
		if !couldSync {
			return m, m.startSync()
		}

	case createdMsg:
		m.createErr = msg.err
		return m, m.startLoad()

	case savedMsg:
		return m.handleSaved(msg)

	case doneMsg:
		return m.handleDone(msg)

	case syncedMsg:
		m.syncing = false
		m.syncErr = msg.err
		for _, c := range msg.changes {
			if c.Op == syncer.Copy {
				m.conflicts++
			}
		}
		switch {
		case msg.err == nil:
			m.lastSync = m.now
		case errors.Is(msg.err, planner.ErrFileChanged):
			m.nextSync = m.now.Add(syncDelay)
		}
		return m, m.startLoad()

	default: // such as pasted text
		if m.form != nil {
			return m, m.form.updateInput(msg)
		}
	}
	return m, nil
}

// asksToCreate reports whether the user is asked to create the missing files. A
// form stays open, so that what they wrote isn't lost.
func (m model) asksToCreate() bool { return len(m.missing) > 0 && m.form == nil }

func (m model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case m.form != nil:
		return m.handleFormKey(msg)
	case m.asksToCreate():
		switch {
		case key.Matches(msg, m.createKeys.Quit):
			return m, tea.Quit
		case key.Matches(msg, m.createKeys.Create):
			return m, createFiles(m.missing)
		}
		return m, nil
	case key.Matches(msg, m.keys.Quit):
		return m, tea.Quit
	case key.Matches(msg, m.keys.Switch):
		m.focus = (m.focus + 1) % paneCount
		m.layout()
		return m, nil
	case key.Matches(msg, m.keys.Add):
		return m, m.openForm(nil)
	case key.Matches(msg, m.keys.Edit):
		t := m.tasks[m.selected]
		return m, m.openForm(&t)
	case key.Matches(msg, m.keys.Done):
		t := m.tasks[m.selected]
		// Don't wait for the file, so that the key can be pressed again for the next
		// task.
		m.saved = nil
		m.setTasks(planner.Remove(m.tasks, []int{m.selected}))
		m.layout()
		return m, setDone(t, true)
	case key.Matches(msg, m.keys.Undo):
		last := len(m.done) - 1
		t := m.done[last]
		m.done = m.done[:last]
		m.layout()
		return m, setDone(t, false)
	case key.Matches(msg, m.keys.Sync):
		return m, m.startSync()
	case key.Matches(msg, m.keys.Help):
		m.help.ShowAll = !m.help.ShowAll
		m.layout()
		return m, nil
	}
	if m.focus == paneTasks {
		m.moveSelection(msg)
		return m, nil
	}
	var cmd tea.Cmd
	m.panes[m.focus], cmd = m.panes[m.focus].Update(msg)
	return m, cmd
}

func (m model) handleDone(msg doneMsg) (tea.Model, tea.Cmd) {
	m.doneErr = msg.err
	if msg.err != nil {
		return m, m.startLoad() // it may have been removed from the list
	}
	if msg.done {
		m.done = append(m.done, msg.task)
	} else {
		m.saved = &msg.task
	}
	m.layout()
	return m, m.loadAndSync()
}

// loadAndSync returns a command to do both after a task was saved here.
func (m *model) loadAndSync() tea.Cmd {
	// A sync that's in progress may not include it, so follow it with another.
	m.nextSync = m.now
	return tea.Batch(m.startLoad(), m.startSync())
}

// setTasks replaces the tasks, and selects the one that was just saved or the same
// one as before.
func (m *model) setTasks(tasks []todotxt.Task) {
	found := -1
	if m.saved != nil {
		if found = planner.FindTask(tasks, *m.saved); found >= 0 {
			m.saved = nil
		}
	}
	if found < 0 && m.selected < len(m.tasks) {
		found = planner.FindTask(tasks, m.tasks[m.selected])
	}
	if found < 0 { // it's gone, so select what took its place
		found = max(0, min(m.selected, len(tasks)-1))
	}
	m.tasks, m.selected = tasks, found
}

// moveSelection selects another task if the key is for that.
func (m *model) moveSelection(msg tea.KeyPressMsg) {
	if len(m.tasks) == 0 {
		return
	}
	height := m.panes[paneTasks].Height()
	to := m.selected
	switch {
	case key.Matches(msg, m.keys.Up):
		to--
	case key.Matches(msg, m.keys.Down):
		to++
	case key.Matches(msg, m.keys.PageUp):
		to = m.taskAway(-height)
	case key.Matches(msg, m.keys.PageDown):
		to = m.taskAway(height)
	case key.Matches(msg, m.keys.HalfPageUp):
		to = m.taskAway(-height / 2)
	case key.Matches(msg, m.keys.HalfPageDown):
		to = m.taskAway(height / 2)
	default:
		return
	}
	m.saved = nil // the user chose another
	m.selected = max(0, min(to, len(m.tasks)-1))
	m.renderPanes()
}

// taskAway returns the index of the task that is a number of lines from the
// selected one, and at least the next or previous one. It may be out of range.
func (m *model) taskAway(lines int) int {
	line := m.taskLines[m.selected] + lines
	if lines < 0 {
		i := m.selected - 1
		for i > 0 && m.taskLines[i-1] >= line {
			i--
		}
		return i
	}
	i := m.selected + 1
	for i+1 < len(m.tasks) && m.taskLines[i+1] <= line {
		i++
	}
	return i
}

// startLoad returns a command to load the files, or nil if they're already being
// loaded. In that case, the next tick finds any changes that it missed.
func (m *model) startLoad() tea.Cmd {
	if m.loading {
		return nil
	}
	m.loading = true
	return load
}

// canSync reports whether there is something to sync, and a space to sync it with.
func (m model) canSync() bool {
	return !m.today.IsZero() && m.files.linked && len(m.missing) == 0
}

// startSync returns a command to sync, or nil if that's not possible or already
// happening.
func (m *model) startSync() tea.Cmd {
	if m.syncing || !m.canSync() {
		return nil
	}
	m.syncing = true
	m.nextSync = m.now.Add(syncInterval)
	return syncFiles(m.ctx)
}
