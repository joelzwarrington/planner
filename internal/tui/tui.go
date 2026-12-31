// Package tui is planner's interactive terminal interface. It shows the tasks and
// events in the current directory together, as a list or as a calendar. Below that is
// an editor to add and change them, and on the right are details of what's focused.
// It keeps them synced.
package tui

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/syncer"
	"joelw.dev/planner/internal/theme"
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
	slog.Info("Opened the terminal UI", "version", planner.Version())
	m := newModel(ctx, time.Now())
	m.theme, _ = theme.Load() // main tells about the error
	m.applyTheme()
	_, err := tea.NewProgram(m, tea.WithContext(ctx)).Run()
	return err
}

// logNew logs an error unless it's the same as the previous one, as loading and
// syncing are repeated.
func logNew(message string, err, previous error) {
	if err != nil && (previous == nil || err.Error() != previous.Error()) {
		slog.Error(message + ": " + err.Error())
	}
}

// mode is how the main view shows the tasks and events.
type mode int

const (
	modeList mode = iota
	modeCalendar
)

func (m mode) String() string {
	if m == modeCalendar {
		return "calendar"
	}
	return "list"
}

// other returns the mode to switch to.
func (m mode) other() mode { return modeCalendar - m }

// focus is what keys are for.
type focus int

const (
	focusMain focus = iota
	focusEditor
)

// model is the state of the interface. Update never blocks: anything slow, such as
// using files or the network, is done by the commands in commands.go.
type model struct {
	ctx context.Context // for syncing, as Update isn't given one
	now time.Time       // as of the last tick

	tasks    []todotxt.Task // the completed ones are last
	calendar []calendartxt.Event
	events   []calendartxt.Occurrence // of those in calendar
	agenda   []planner.AgendaGroup    // of the tasks and events
	items    []planner.DayItem        // of the agenda
	files    fileStamps               // when they were last loaded
	today    time.Time                // the date they were last loaded on
	loading  bool
	loadErr  error

	mode     mode
	focus    focus
	selected int       // index of an item in the list
	day      time.Time // selected in the calendar, as midnight UTC like today
	dayItem  int       // index of the selected item on that day, or -1

	dir       string   // that the files are in, to show to the user
	missing   []string // files to ask about creating
	createErr error

	lines    []int         // the line that each item in the main view starts on, and where they end
	saved    *savedMsg     // to select once it's loaded
	form     *form         // the editor, which always has one
	deleting *deletion     // nil unless it has to be confirmed
	palette  *paletteModel // nil unless it's shown
	about    *about        // nil unless it's shown
	quitting *quitting     // nil unless it has to be confirmed
	notice   string        // until the next key press
	message  message
	done     []todotxt.Task // marked as done here, which can be undone

	syncing   bool
	syncAsked bool // by the user, who is told once it's done
	nextSync  time.Time
	lastSync  time.Time // zero if there wasn't one
	syncErr   error
	conflicts int // items that both sides changed, since starting

	connection *connection // nil unless syncing is being set up

	main          viewport.Model
	width, height int
	keys          keyMap
	formKeys      formKeyMap
	createKeys    createKeyMap
	deleteKeys    confirmKeyMap
	connectKeys   connectKeyMap
	aboutKeys     aboutKeyMap
	quitKeys      confirmKeyMap
	help          help.Model
	theme         theme.Theme
	isDark        bool   // the background of the terminal
	styles        styles // of the theme, for the background of the terminal
}

// newModel returns a model that is waiting for the commands from Init.
func newModel(ctx context.Context, now time.Time) model {
	m := model{
		ctx:         ctx,
		now:         now,
		loading:     true,
		dayItem:     -1,
		form:        newForm(&newItem{}, nil),
		main:        viewport.New(),
		keys:        newKeyMap(),
		formKeys:    newFormKeyMap(),
		createKeys:  newCreateKeyMap(),
		deleteKeys:  newConfirmKeyMap("delete"),
		connectKeys: newConnectKeyMap(),
		aboutKeys:   newAboutKeyMap(),
		quitKeys:    newConfirmKeyMap("quit"),
		help:        help.New(),
		theme:       theme.Default(),
		isDark:      true,
	}
	m.applyTheme()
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
		m.isDark = msg.IsDark()
		m.applyTheme()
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
		tasks, calendar, events := m.tasks, m.calendar, m.events
		if msg.tasksErr == nil {
			tasks = msg.tasks
		}
		if msg.eventsErr == nil {
			calendar, events = msg.calendar, msg.events
		}
		m.setItems(tasks, calendar, events)
		loadErr := errors.Join(msg.tasksErr, msg.eventsErr)
		logNew("Couldn't load", loadErr, m.loadErr)
		m.loadErr = loadErr
		m.layout()
		if !couldSync {
			return m, m.startSync()
		}

	case createdMsg:
		m.createErr = msg.err
		if msg.err != nil {
			slog.Error("Couldn't create the files: " + msg.err.Error())
			return m, m.startLoad()
		}
		return m, tea.Batch(m.showMessage("Created "+strings.Join(msg.names, " and "), false), m.startLoad())

	case themeSavedMsg:
		if msg.err != nil {
			return m, m.showMessage("Couldn't save the theme: "+msg.err.Error(), true)
		}
		return m, m.showMessage("Theme set to "+msg.name, false)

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
		logNew("Couldn't sync", msg.err, m.syncErr)
		m.syncErr = msg.err
		before := m.conflicts
		for _, c := range msg.changes {
			if c.Op == syncer.Copy {
				m.conflicts++
				slog.Warn(c.String())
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
		m.layout() // as an error needs room
		return m, tea.Batch(cmd, m.startLoad())

	default: // such as pasted text
		if _, ok := msg.(tea.PasteMsg); ok && m.quitting != nil {
			return m, nil
		}
		if m.connection != nil {
			return m.updateConnection(msg)
		}
		if m.palette != nil {
			return m.updatePalette(msg)
		}
		if m.focus == focusEditor && !m.asksToCreate() {
			return m.updateForm(msg)
		}
	}
	return m, nil
}

// asksToCreate reports whether the user is asked to create the missing files. That
// waits for what they're writing, so that it isn't lost.
func (m model) asksToCreate() bool { return len(m.missing) > 0 && !m.form.isDraft() }

func (m model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.quitting != nil {
		return m.handleQuitKey(msg)
	}
	if key.Matches(msg, quitKey) {
		m.quitting = &quitting{yes: true}
		m.layout()
		return m, nil
	}
	if key.Matches(msg, helpKey) && m.hasMoreKeys() {
		m.help.ShowAll = !m.help.ShowAll
		m.layout()
		return m, nil
	}
	m.notice = ""
	switch {
	case m.asksToCreate():
		switch {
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
	case m.focus == focusEditor:
		return m.handleFormKey(msg)
	case key.Matches(msg, m.keys.Search):
		return m, m.openPalette()
	case key.Matches(msg, m.keys.Commands):
		focus := m.openPalette()
		next, cmd := m.updatePalette(msg) // types the prefix
		return next, tea.Batch(focus, cmd)
	case key.Matches(msg, m.keys.Switch):
		return m, m.focusForm()
	case key.Matches(msg, m.keys.Mode):
		m.switchMode()
		return m, nil
	case key.Matches(msg, m.keys.New):
		if m.mode == modeCalendar {
			return m, m.newEvent()
		}
		return m, m.newTask()
	case key.Matches(msg, m.keys.Edit):
		return m, m.editSelected()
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
	case key.Matches(msg, m.keys.Copy):
		return m, m.copySelected()
	case key.Matches(msg, m.keys.Sync):
		if !m.files.linked || errors.Is(m.syncErr, planner.ErrNotLoggedIn) {
			m.openConnection()
			return m, nil
		}
		m.syncAsked = m.canSync()
		return m, m.startSync()
	}
	if m.mode == modeCalendar {
		m.moveDay(msg)
	} else {
		m.moveSelection(msg)
	}
	return m, nil
}

func (m *model) switchMode() {
	m.mode = m.mode.other()
	m.main.SetYOffset(0)
	m.layout()
}

func (m model) handleDone(msg doneMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		// It may have been removed from the list.
		return m, tea.Batch(m.showMessageAs(planner.TaskLog("Couldn't mark", msg.task)+": "+msg.err.Error(), "Couldn't mark the task: "+msg.err.Error(), true), m.startLoad())
	}
	verb, text := "Reopened", "Task reopened"
	if msg.done {
		verb, text = "Completed", "Task completed"
		m.done = append(m.done, msg.task)
	} else {
		m.saved = &savedMsg{task: &msg.task}
	}
	m.layout()
	return m, tea.Batch(m.showMessageAs(planner.TaskLog(verb, msg.task), text, false), m.loadAndSync())
}

// loadAndSync returns a command to do both after a task was saved here.
func (m *model) loadAndSync() tea.Cmd {
	// A sync that's in progress may not include it, so follow it with another.
	m.nextSync = m.now
	return tea.Batch(m.startLoad(), m.startSync())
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
