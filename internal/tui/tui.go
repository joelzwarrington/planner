// Package tui is planner's interactive terminal interface. Like the website, it
// shows a calendar of the events and due tasks in the current directory, the
// tasks and the upcoming events, with their projects and contexts on the left and
// details of what's selected on the right. It lets the user add and edit both and complete
// tasks, and keeps them synced.
package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/datepicker"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/theme"
	"joelw.dev/planner/palette"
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

// The panes are views that are shown one at a time, in this order.
const (
	paneCalendar pane = iota
	paneTasks
	paneEvents
	paneCount
)

// model is the state of the interface. Update never blocks: anything slow, such as
// using files or the network, is done by the commands in commands.go.
type model struct {
	ctx context.Context // for syncing, as Update isn't given one
	now time.Time       // as of the last tick

	tasks    []todotxt.Task // the completed ones are last
	calendar []calendartxt.Event
	events   []calendartxt.Occurrence // of those in calendar
	files    fileStamps               // when they were last loaded
	today    time.Time                // the date they were last loaded on
	loading  bool
	loadErr  error

	day time.Time // selected in the calendar, as midnight UTC like today

	missing   []string // files to ask about creating
	dir       string   // that they're missing from
	createErr error

	selected [paneCount]int   // index of an item
	lines    [paneCount][]int // the line that each item starts on, and where they end
	saved    *savedMsg        // to select once it's loaded
	form     *form            // nil unless it's shown
	deleting *deletion        // nil unless it has to be confirmed
	palette  *palette.Model   // nil unless it's shown
	about    *about           // nil unless it's shown
	notice   string           // until the next key press
	message  message
	done     []todotxt.Task // marked as done here, which can be undone

	syncing   bool
	syncAsked bool // by the user, who is told once it's done
	nextSync  time.Time
	lastSync  time.Time // zero if there wasn't one
	syncErr   error
	conflicts int // items that both sides changed, since starting

	connection *connection // nil unless syncing is being set up

	focus         pane
	panes         [paneCount]viewport.Model
	width, height int
	keys          keyMap
	formKeys      formKeyMap
	createKeys    createKeyMap
	deleteKeys    deleteKeyMap
	connectKeys   connectKeyMap
	aboutKeys     aboutKeyMap
	help          help.Model
	theme         theme.Theme
	styles        styles // of the theme, for the background of the terminal
}

// newModel returns a model that is waiting for the commands from Init.
func newModel(ctx context.Context, now time.Time) model {
	m := model{
		ctx:         ctx,
		now:         now,
		loading:     true,
		keys:        newKeyMap(),
		formKeys:    newFormKeyMap(),
		createKeys:  newCreateKeyMap(),
		deleteKeys:  newDeleteKeyMap(),
		connectKeys: newConnectKeyMap(),
		aboutKeys:   newAboutKeyMap(),
		help:        help.New(),
		theme:       theme.Default(),
	}
	m.styles = newStyles(m.theme.Tokens(true))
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
		m.styles = newStyles(m.theme.Tokens(msg.IsDark()))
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
		if m.day.IsZero() || m.day.Equal(m.today) {
			m.day = msg.today // stay on today if it was selected
		}
		m.files, m.today = msg.files, msg.today
		m.missing, m.dir = msg.missing, msg.dir
		if len(m.missing) > 0 {
			m.loadErr, m.deleting, m.palette, m.about = nil, nil, nil, nil
			// A linked directory has a space already, with items in it.
			m.createKeys.Examples.SetEnabled(!m.files.linked)
			m.createKeys.Create.SetHelp("n", "new space")
			if m.files.linked {
				m.createKeys.Create.SetHelp("n", "create")
			}
			m.layout()
			return m, nil
		}
		m.createErr = nil
		// Keep what was there if a file is invalid, as it may be half edited.
		if msg.tasksErr == nil {
			m.setTasks(msg.tasks)
		}
		if msg.eventsErr == nil {
			m.setEvents(msg.calendar, msg.events)
		}
		m.loadErr = errors.Join(msg.tasksErr, msg.eventsErr)
		m.layout()
		if !couldSync {
			return m, m.startSync()
		}

	case createdMsg:
		m.createErr = msg.err
		if msg.err != nil {
			return m, m.startLoad()
		}
		return m, tea.Batch(m.showMessage("Created "+strings.Join(msg.names, " and "), false), m.startLoad())

	case clearMessageMsg:
		if msg.seq == m.message.seq {
			m.message.text = ""
		}

	case aboutMsg:
		if m.about != nil { // it may be closed already
			loaded := about(msg)
			m.about = &loaded
		}

	case savedMsg:
		return m.handleSaved(msg)

	case deletedMsg:
		return m.handleDeleted(msg)

	case doneMsg:
		return m.handleDone(msg)

	case syncedMsg:
		m.syncing = false
		m.syncErr = msg.err
		before := m.conflicts
		for _, c := range msg.changes {
			if c.Op == syncer.Copy {
				m.conflicts++
			}
		}
		var cmd tea.Cmd
		switch {
		case msg.err == nil:
			m.lastSync = m.now
			if m.syncAsked && m.conflicts == before { // the status has those
				cmd = m.showMessage("Synced", false)
			}
			m.syncAsked = false
		case errors.Is(msg.err, planner.ErrFileChanged): // still tell them after the retry
			m.nextSync = m.now.Add(syncDelay)
		default: // the status has the error
			m.syncAsked = false
		}
		if m.connection != nil && m.connection.step == stepSync {
			m.closeConnection()
		}
		return m, tea.Batch(cmd, m.startLoad())

	default: // such as pasted text
		if m.form != nil {
			return m.updateForm(msg)
		}
		if m.connection != nil {
			return m.updateConnection(msg)
		}
		if m.palette != nil {
			return m.updatePalette(msg)
		}
	}
	return m, nil
}

// asksToCreate reports whether the user is asked to create the missing files. A
// form stays open, so that what they wrote isn't lost.
func (m model) asksToCreate() bool { return len(m.missing) > 0 && m.form == nil }

func (m model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	m.notice = ""
	switch {
	case m.form != nil:
		return m.handleFormKey(msg)
	case m.asksToCreate():
		switch {
		case key.Matches(msg, m.createKeys.Quit):
			return m, tea.Quit
		case key.Matches(msg, m.createKeys.Create):
			return m, createFiles(m.missing, false)
		case key.Matches(msg, m.createKeys.Examples):
			return m, createFiles(m.missing, true)
		}
		return m, nil
	case m.connection != nil:
		return m.handleConnectionKey(msg)
	case m.deleting != nil:
		return m.handleDeleteKey(msg)
	case m.palette != nil:
		return m.handlePaletteKey(msg)
	case m.about != nil:
		return m.handleAboutKey(msg)
	case key.Matches(msg, m.keys.Search):
		return m, m.openPalette()
	case key.Matches(msg, m.keys.Commands):
		focus := m.openPalette()
		next, cmd := m.updatePalette(msg) // types the prefix
		return next, tea.Batch(focus, cmd)
	case key.Matches(msg, m.keys.Quit):
		return m, tea.Quit
	case key.Matches(msg, m.keys.Switch):
		m.focus = (m.focus + 1) % paneCount
		m.layout()
		return m, nil
	case key.Matches(msg, m.keys.Back):
		m.focus = (m.focus + paneCount - 1) % paneCount
		m.layout()
		return m, nil
	case key.Matches(msg, m.keys.New):
		if m.focus == paneTasks {
			return m, m.newTask()
		}
		return m, m.newEvent()
	case key.Matches(msg, m.keys.Edit):
		if m.focus == paneEvents {
			e := m.calendar[m.events[m.selected[paneEvents]].Index]
			return m, m.openForm(paneEvents, newEventForm(&e))
		}
		t := m.tasks[m.selected[paneTasks]]
		return m, m.openForm(paneTasks, newTaskForm(&t))
	case key.Matches(msg, m.keys.Done):
		return m, m.toggleDone()
	case key.Matches(msg, m.keys.Undo):
		last := len(m.done) - 1
		t := m.done[last]
		m.done = m.done[:last]
		m.layout()
		return m, setDone(t, false)
	case key.Matches(msg, m.keys.Delete):
		m.askToDelete()
		return m, nil
	case key.Matches(msg, m.keys.Sync):
		if !m.files.linked || errors.Is(m.syncErr, planner.ErrNotLoggedIn) {
			m.openConnection()
			return m, nil
		}
		m.syncAsked = m.canSync()
		return m, m.startSync()
	case key.Matches(msg, m.keys.Help):
		m.help.ShowAll = !m.help.ShowAll
		m.layout()
		return m, nil
	}
	if m.focus == paneCalendar {
		m.moveDay(msg)
	} else {
		m.moveSelection(msg)
	}
	return m, nil
}

func (m *model) newTask() tea.Cmd { return m.openForm(paneTasks, newTaskForm(nil)) }

// newEvent asks for an event, on the selected day if that's in the calendar or else
// today.
func (m *model) newEvent() tea.Cmd {
	if m.focus == paneCalendar {
		return m.openForm(paneCalendar, newEventFormOn(m.day))
	}
	return m.openForm(paneEvents, newEventFormOn(m.today))
}

// moveDay selects another day in the calendar if the key is for that.
func (m *model) moveDay(msg tea.KeyPressMsg) {
	day := m.day
	switch {
	case key.Matches(msg, m.keys.Left):
		day = day.AddDate(0, 0, -1)
	case key.Matches(msg, m.keys.Right):
		day = day.AddDate(0, 0, 1)
	case key.Matches(msg, m.keys.Up):
		day = day.AddDate(0, 0, -7)
	case key.Matches(msg, m.keys.Down):
		day = day.AddDate(0, 0, 7)
	case key.Matches(msg, m.keys.PageUp):
		day = datepicker.AddMonths(day, -1)
	case key.Matches(msg, m.keys.PageDown):
		day = datepicker.AddMonths(day, 1)
	case key.Matches(msg, m.keys.Today):
		day = m.today
	default:
		return
	}
	m.day = day
	m.renderPanes()
}

// toggleDone marks the selected task as done, or as not done if it was.
func (m *model) toggleDone() tea.Cmd {
	i := m.selected[paneTasks]
	seen := m.tasks[i]
	changed := seen
	planner.SetDone(&changed, !seen.Done, m.today)

	// Don't wait for the file, so that the key can be pressed again for the next
	// task.
	m.saved = nil
	rest := planner.Remove(m.tasks, []int{i})
	m.setTasks(rest)
	if changed.Done {
		// The selected task is the next one, unless that's already completed.
		if open := m.openTasks(); open > 0 {
			m.selected[paneTasks] = min(m.selected[paneTasks], open-1)
		}
	} else {
		m.saved = &savedMsg{task: &changed}
		if undo := planner.FindTask(m.done, seen); undo >= 0 {
			m.done = planner.Remove(m.done, []int{undo})
		}
	}
	tasks := append(slices.Clone(rest), changed)
	slices.SortStableFunc(tasks, planner.CompareTasks)
	m.setTasks(tasks)
	m.layout()
	return setDone(seen, changed.Done)
}

func (m model) handleDone(msg doneMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		// It may have been removed from the list.
		return m, tea.Batch(m.showMessage("Couldn't mark the task: "+msg.err.Error(), true), m.startLoad())
	}
	text := "Task reopened"
	if msg.done {
		text = "Task completed"
		m.done = append(m.done, msg.task)
	} else {
		m.saved = &savedMsg{task: &msg.task}
	}
	m.layout()
	return m, tea.Batch(m.showMessage(text, false), m.loadAndSync())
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
	selected := &m.selected[paneTasks]
	found := -1
	if m.saved != nil && m.saved.task != nil {
		if found = planner.FindTask(tasks, *m.saved.task); found >= 0 {
			m.saved = nil
		}
	}
	if found < 0 && *selected < len(m.tasks) {
		found = planner.FindTask(tasks, m.tasks[*selected])
	}
	if found < 0 { // it's gone, so select what took its place
		found = max(0, min(*selected, len(tasks)-1))
	}
	m.tasks, *selected = tasks, found
}

// setEvents is like setTasks. Of an event that repeats, it selects the occurrence
// closest to the one from before.
func (m *model) setEvents(calendar []calendartxt.Event, events []calendartxt.Occurrence) {
	selected := &m.selected[paneEvents]
	index := -1 // in calendar
	var start time.Time
	if *selected < len(m.events) {
		o := m.events[*selected]
		index, start = planner.FindEvent(calendar, m.calendar[o.Index]), o.Start
	}
	saved := false
	if m.saved != nil && m.saved.event != nil {
		if i := planner.FindEvent(calendar, *m.saved.event); i >= 0 {
			if i != index {
				index, start = i, m.saved.event.Start
			}
			m.saved, saved = nil, true
		}
	}
	found := -1
	for i, o := range events {
		if o.Index == index && (found < 0 || o.Start.Sub(start).Abs() < events[found].Start.Sub(start).Abs()) {
			found = i
		}
	}
	if saved && found < 0 && m.focus == paneEvents {
		m.message.text = "" // the notice says more
		m.notice = fmt.Sprintf("saved, but it isn't in the next %d days: %s", eventDays, planner.EventSummary(calendar[index]))
	}
	if found < 0 {
		found = max(0, min(*selected, len(events)-1))
	}
	m.calendar, m.events, *selected = calendar, events, found
}

// moveSelection selects another item in the focused pane if the key is for that.
func (m *model) moveSelection(msg tea.KeyPressMsg) {
	count := len(m.lines[m.focus]) - 1
	if count < 1 {
		return
	}
	height := m.panes[m.focus].Height()
	to := m.selected[m.focus]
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
	m.selected[m.focus] = max(0, min(to, count-1))
	m.layout() // as the keys depend on it
}

// itemAway returns the index of the item that is a number of lines from the
// selected one, and at least the next or previous one. It may be out of range.
func (m *model) itemAway(lines int) int {
	starts, selected := m.lines[m.focus], m.selected[m.focus]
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

// startLoad returns a command to load the files, or nil if they're already being
// loaded. In that case, the next tick finds any changes that it missed.
func (m *model) startLoad() tea.Cmd {
	if m.loading {
		return nil
	}
	m.loading = true
	return load
}

// hasFiles reports whether the files have been loaded and none are missing.
func (m model) hasFiles() bool { return !m.today.IsZero() && len(m.missing) == 0 }

// canSync reports whether there is something to sync, and a space to sync it with.
func (m model) canSync() bool {
	return m.files.linked && m.hasFiles()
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
