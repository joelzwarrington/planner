package tui

import (
	"errors"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"joelw.dev/planner/internal/planner"
)

const aboutWidth = 72 // at most

// about describes planner and the current directory. What the model doesn't already
// have is empty until it's loaded.
type about struct {
	dir     string
	link    *planner.Link // nil if there isn't one
	linkErr error
}

type aboutMsg about

// loadAbout is a command that reads what the about page needs.
func loadAbout() tea.Msg {
	msg := aboutMsg{dir: currentDir()}
	link, err := planner.LoadLink()
	switch {
	case err == nil:
		msg.link = link
	case !errors.Is(err, planner.ErrNotLinked):
		msg.linkErr = err
	}
	return msg
}

func (m *model) openAbout() tea.Cmd {
	m.about = &about{}
	m.layout()
	return loadAbout
}

func (m model) handleAboutKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.aboutKeys.Quit):
		return m, tea.Quit
	case key.Matches(msg, m.aboutKeys.Close):
		m.about = nil
		m.layout()
	}
	return m, nil
}

func (m model) viewAbout() string {
	frame := m.styles.focusedPane
	width := max(1, min(m.width, aboutWidth)-frame.GetHorizontalFrameSize())

	const labelWidth, gap = len("Directory"), 2
	room := max(1, width-labelWidth-gap)
	var rows []string
	add := func(label, value string) {
		rows = append(rows, m.styles.label.Width(labelWidth).Align(lipgloss.Right).Render(label)+strings.Repeat(" ", gap)+value)
	}
	truncate := func(s string) string { return ansi.Truncate(clean(s), room, "…") }

	add("Version", truncate(planner.Version()))
	dir := clean(m.about.dir)
	if extra := ansi.StringWidth(dir) - room; extra > 0 {
		dir = ansi.TruncateLeft(dir, extra+1, "…") // its end says the most
	}
	add("Directory", dir)

	switch {
	case m.about.linkErr != nil:
		add("Syncing", m.styles.alert.Render(truncate(m.about.linkErr.Error())))
	case m.about.link != nil:
		add("Syncing", ansi.Truncate(m.viewSyncing(m.about.link), room, "…"))
	case m.about.dir != "": // it's loaded
		add("Syncing", m.styles.muted.Render(truncate("not configured")))
	}

	return frame.Width(width + frame.GetHorizontalFrameSize()).
		Render(m.styles.title.Render("☑ planner") + "\n\n" + strings.Join(rows, "\n"))
}

// viewSyncing says when the directory was last synced and with which space. The
// server is at the end, as it matters least if there's no room.
func (m model) viewSyncing(link *planner.Link) string {
	state := "not synced yet at "
	switch {
	case errors.Is(m.syncErr, planner.ErrNotLoggedIn):
		state = "logged out of "
	case !m.lastSync.IsZero():
		state = "last synced " + m.styles.line[planner.LineDate].Bold(true).Render(m.lastSync.Format("15:04")) + " at "
	}
	// Without https it's worth noticing, so only that is left out.
	server := strings.TrimPrefix(clean(link.Server), "https://")
	return state + m.styles.day.Render(clean(link.Space.Name)) + m.styles.muted.Render("@"+server)
}
