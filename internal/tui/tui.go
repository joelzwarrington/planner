// Package tui is planner's interactive terminal interface. It shows the tasks and
// upcoming events in the current directory, and keeps them synced.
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

	syncing   bool
	nextSync  time.Time
	lastSync  time.Time // zero if there wasn't one
	syncErr   error
	conflicts int // items that both sides changed, since starting

	focus         pane
	panes         [paneCount]viewport.Model
	width, height int
	keys          keyMap
	help          help.Model
	styles        styles
}

// newModel returns a model that is waiting for the commands from Init.
func newModel(ctx context.Context, now time.Time) model {
	m := model{
		ctx:      ctx,
		now:      now,
		loading:  true,
		syncing:  true,
		nextSync: now.Add(syncInterval),
		keys:     newKeyMap(),
		help:     help.New(),
		styles:   newStyles(true),
	}
	for i := range m.panes {
		m.panes[i] = viewport.New()
	}
	return m
}

func (m model) Init() tea.Cmd {
	return tea.Batch(load, syncFiles(m.ctx), tick(), tea.RequestBackgroundColor)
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
		first := m.today.IsZero()
		m.loading = false
		if !first && msg.files != m.files {
			// This may be from our own sync, in which case the next one finds
			// nothing to do. Assuming so could miss a change by the user.
			m.nextSync = m.now.Add(syncDelay)
		}
		m.files, m.today = msg.files, msg.today
		// Keep what was there if a file is invalid, as it may be half edited.
		if msg.tasksErr == nil {
			m.tasks = msg.tasks
		}
		if msg.eventsErr == nil {
			m.events = msg.events
		}
		m.loadErr = errors.Join(msg.tasksErr, msg.eventsErr)
		m.renderPanes()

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
	}
	return m, nil
}

func (m model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.Quit):
		return m, tea.Quit
	case key.Matches(msg, m.keys.Switch):
		m.focus = (m.focus + 1) % paneCount
		return m, nil
	case key.Matches(msg, m.keys.Sync):
		return m, m.startSync()
	case key.Matches(msg, m.keys.Help):
		m.help.ShowAll = !m.help.ShowAll
		m.layout()
		return m, nil
	}
	var cmd tea.Cmd
	m.panes[m.focus], cmd = m.panes[m.focus].Update(msg)
	return m, cmd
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

// startSync returns a command to sync, or nil if that's already happening.
func (m *model) startSync() tea.Cmd {
	if m.syncing {
		return nil
	}
	m.syncing = true
	m.nextSync = m.now.Add(syncInterval)
	return syncFiles(m.ctx)
}
