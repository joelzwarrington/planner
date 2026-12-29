package tui

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/planner"
)

// connection sets up syncing, in place of everything else. It logs in if needed,
// links the directory to the space that the user chooses and shows the first sync.
type connection struct {
	step   connectStep
	linked bool // from the start, so it's only to log in again
	server textinput.Model
	asked  bool // for the server, as none was known
	err    error

	spaces []api.Space
	space  int             // index of the selected one, or len(spaces) for a new one
	name   textinput.Model // of a new space

	// The user approves the login by comparing the code on the page at link.
	code, link string

	spinner spinner.Model
	ctx     context.Context
	cancel  context.CancelFunc
}

type connectStep int

const (
	stepConfirm connectStep = iota
	stepServer              // asks which one to log in to
	stepConnect
	stepLogin
	stepSpace // asks which one to use
	stepName  // asks what to call a new one
	stepLink
	stepSync
)

// connectedMsg has the spaces to choose from, unless the directory is linked. If the
// error is planner.ErrNotLoggedIn, server is the one to log in to, or empty if
// there's none.
type connectedMsg struct {
	c      *connection
	server string
	spaces []api.Space
	linked bool
	err    error
}

// linkedMsg is the result of linking the directory to a space.
type linkedMsg struct {
	c    *connection
	back connectStep // to go to if there's an error
	err  error
}

// loginMsg has what the user needs to approve a login. The wait command results
// in a loggedInMsg.
type loginMsg struct {
	c          *connection
	code, link string
	wait       tea.Cmd
}

type loggedInMsg struct {
	c   *connection
	err error
}

func (c *connection) connect() tea.Msg {
	server, spaces, err := planner.DirectorySpaces(c.ctx)
	return connectedMsg{c, server, spaces, planner.Linked(), err}
}

// linkTo returns a command that links the directory to a space, given its ID or the
// name of a new one.
func (c *connection) linkTo(space string) tea.Cmd {
	back := c.step
	return func() tea.Msg {
		client, server, err := planner.Connect("")
		if err == nil {
			_, _, err = planner.LinkSpace(c.ctx, client, server, space, false)
		}
		return linkedMsg{c, back, err}
	}
}

// logIn returns a command that starts logging in to a server.
func (c *connection) logIn(server string) tea.Cmd {
	return func() tea.Msg {
		shown, done := make(chan loginMsg, 1), make(chan loggedInMsg, 1)
		go func() {
			_, err := planner.Login(c.ctx, server, func(code, link string) {
				shown <- loginMsg{c: c, code: code, link: link}
			})
			done <- loggedInMsg{c, err}
		}()
		select {
		case msg := <-shown:
			msg.wait = func() tea.Msg { return <-done }
			return msg
		case msg := <-done:
			return msg
		}
	}
}

// openConnection asks whether to sync, or to log in again if the directory is
// linked already.
func (m *model) openConnection() {
	c := &connection{linked: m.files.linked, server: textinput.New(), name: textinput.New(), spinner: spinner.New(spinner.WithSpinner(spinner.MiniDot))}
	c.server.Placeholder = "https://planner.example.com"
	c.server.SetValue(planner.DefaultServer())
	c.ctx, c.cancel = context.WithCancel(m.ctx)
	m.connection = c
	m.message.text = "" // as it hides the keys
	m.layout()
}

func (m *model) closeConnection() {
	m.connection.cancel()
	m.connection = nil
	m.layout()
}

// waiting reports whether something is in progress, instead of up to the user.
func (c *connection) waiting() bool {
	switch c.step {
	case stepConfirm, stepServer, stepSpace, stepName:
		return false
	}
	return true
}

// wait shows a spinner while a command runs.
func (c *connection) wait(step connectStep, cmd tea.Cmd) tea.Cmd {
	c.step, c.err = step, nil
	return tea.Batch(c.spinner.Tick, cmd)
}

func (c *connection) askServer(err error) tea.Cmd {
	c.step, c.asked, c.err = stepServer, true, err
	return c.server.Focus()
}

func (m model) handleConnectionKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	c := m.connection
	switch {
	case c.step == stepName && key.Matches(msg, m.connectKeys.Cancel):
		c.step, c.err = stepSpace, nil
		c.name.Blur()
		m.layout()
		return m, nil
	case key.Matches(msg, m.connectKeys.Cancel):
		m.closeConnection()
		return m, nil
	case c.step == stepConfirm && key.Matches(msg, m.connectKeys.Confirm):
		cmd := c.wait(stepConnect, c.connect)
		m.layout()
		return m, cmd
	case c.step == stepServer && key.Matches(msg, m.connectKeys.Confirm):
		server := strings.TrimSpace(c.server.Value())
		if server == "" {
			c.err = errors.New("can't be empty")
			return m, nil
		}
		c.server.Blur()
		cmd := c.wait(stepConnect, c.logIn(server))
		m.layout()
		return m, cmd
	case c.step == stepSpace:
		return m, m.chooseSpace(msg)
	case c.step == stepName && key.Matches(msg, m.connectKeys.Confirm):
		name := strings.TrimSpace(c.name.Value())
		switch {
		case name == "":
			c.err = errors.New("can't be empty")
			return m, nil
		case slices.ContainsFunc(c.spaces, func(s api.Space) bool { return s.Name == name }):
			c.err = errors.New("you already have a space with this name, go back to choose it")
			return m, nil
		}
		cmd := c.wait(stepLink, c.linkTo(name))
		m.layout()
		return m, cmd
	}
	return m.updateConnection(msg)
}

// chooseSpace handles a key in the list of spaces.
func (m *model) chooseSpace(msg tea.KeyPressMsg) tea.Cmd {
	c := m.connection
	var cmd tea.Cmd
	switch {
	case key.Matches(msg, m.keys.Up):
		c.space = max(0, c.space-1)
	case key.Matches(msg, m.keys.Down):
		c.space = min(len(c.spaces), c.space+1)
	case !key.Matches(msg, m.connectKeys.Confirm):
	case c.space < len(c.spaces):
		cmd = c.wait(stepLink, c.linkTo(c.spaces[c.space].ID))
	default:
		c.step, c.err = stepName, nil
		if c.name.Value() == "" {
			if dir, err := os.Getwd(); err == nil {
				c.name.SetValue(filepath.Base(dir))
			}
		}
		cmd = c.name.Focus()
	}
	m.layout()
	return cmd
}

// updateConnection handles the messages of a connection, except for some keys.
// Those of one that was closed are ignored.
func (m model) updateConnection(msg tea.Msg) (tea.Model, tea.Cmd) {
	c := m.connection
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case connectedMsg:
		if msg.c != c {
			return m, nil
		}
		switch {
		case msg.err == nil && msg.linked:
			cmd = m.firstSync()
		case msg.err == nil:
			c.step, c.spaces, c.space = stepSpace, msg.spaces, 0
		case errors.Is(msg.err, planner.ErrNotLoggedIn) && msg.server != "":
			cmd = c.logIn(msg.server)
		case errors.Is(msg.err, planner.ErrNotLoggedIn):
			cmd = c.askServer(nil)
		default:
			slog.Error("Couldn't connect: " + msg.err.Error())
			c.step, c.err = stepConfirm, msg.err
		}
	case linkedMsg:
		switch {
		case msg.c != c:
			return m, nil
		case msg.err == nil:
			cmd = m.firstSync()
		default:
			slog.Error("Couldn't link this directory: " + msg.err.Error())
			c.step, c.err = msg.back, msg.err
		}
	case loginMsg:
		if msg.c != c {
			return m, nil
		}
		c.step, c.code, c.link = stepLogin, msg.code, msg.link
		cmd = msg.wait
	case loggedInMsg:
		switch {
		case msg.c != c:
			return m, nil
		case msg.err == nil:
			c.step = stepConnect
			cmd = c.connect
		case c.asked:
			slog.Error("Couldn't log in: " + msg.err.Error())
			cmd = c.askServer(msg.err)
		default:
			slog.Error("Couldn't log in: " + msg.err.Error())
			c.step, c.err = stepConfirm, msg.err
		}
	case spinner.TickMsg:
		if c.waiting() {
			c.spinner, cmd = c.spinner.Update(msg)
		}
		return m, cmd
	default: // such as typed or pasted text
		if _, ok := msg.(tea.KeyPressMsg); ok && (c.step == stepServer || c.step == stepName) {
			c.err = nil
		}
		switch c.step {
		case stepServer:
			c.server, cmd = c.server.Update(msg)
		case stepName:
			c.name, cmd = c.name.Update(msg)
		}
		return m, cmd
	}
	m.layout() // as the keys depend on the step
	return m, cmd
}

// firstSync syncs once the directory is linked and the user is logged in.
func (m *model) firstSync() tea.Cmd {
	m.files.linked = true
	m.connection.step = stepSync
	m.syncAsked = true
	// A sync that's in progress may still fail, so follow it with another.
	m.nextSync = m.now
	return m.startSync()
}

// viewSpaces lists the spaces, or those around the selected one if they don't fit.
func (c *connection) viewSpaces(width, height int, s styles) string {
	const newSpace = "New space…"
	// All of them count, so that the list doesn't move sideways while scrolling.
	widest := ansi.StringWidth(newSpace)
	for _, space := range c.spaces {
		widest = max(widest, ansi.StringWidth(spaceLabel(space)))
	}
	width = min(width, widest+2)
	height = max(1, height)
	first := max(0, c.space+1-height)
	var rows []string
	for i := first; i <= len(c.spaces) && len(rows) < height; i++ {
		marker, name := "  ", newSpace
		if i < len(c.spaces) {
			name = spaceLabel(c.spaces[i])
		}
		if i == c.space {
			marker, name = "› ", s.title.Render(name)
		}
		rows = append(rows, ansi.Truncate(s.label.Render(marker)+name, width, "…"))
	}
	return lipgloss.NewStyle().Width(width).Render(strings.Join(rows, "\n"))
}

// spaceLabel returns the name of a space, and who shares it if it's not the user's.
func spaceLabel(space api.Space) string {
	if space.Owner == "" {
		return clean(space.Name)
	}
	return clean(space.Name) + " (shared by " + clean(space.Owner) + ")"
}

func (c *connection) viewWaiting(text string, s styles) string {
	return s.label.Render(c.spinner.View()) + " " + s.muted.Render(text)
}

// viewInput shows an input in the colors of the theme, instead of its own.
func viewInput(input textinput.Model, s styles) string {
	inputStyles := input.Styles()
	for _, state := range []*textinput.StyleState{&inputStyles.Focused, &inputStyles.Blurred} {
		state.Prompt, state.Placeholder = s.label, s.muted
	}
	input.SetStyles(inputStyles)
	return input.View()
}

// view shows the current step in the middle, with space between its parts if there's
// room.
func (c *connection) view(width, height int, s styles) string {
	if width < 1 || height < 1 {
		return ""
	}
	if c.step == stepConfirm {
		return c.viewOffer(width, height, s)
	}
	wrap := lipgloss.NewStyle().Width(min(width, offerWidth)).Align(lipgloss.Center)
	title := func(text string) string { return wrap.Bold(true).Render(text) }
	var failed string
	if c.err != nil {
		failed = wrap.Inherit(s.alert).Render(clean(c.err.Error()))
	}

	var parts []string
	switch c.step {
	case stepServer:
		parts = append(parts, title("Log in or sign up on your server"), viewInput(c.server, s))
	case stepConnect, stepLink:
		parts = append(parts, c.viewWaiting("Connecting…", s))
	case stepLogin:
		parts = append(parts,
			title("Log in using your browser"),
			s.day.Render(clean(c.code)),
			wrap.Inherit(s.muted).Hyperlink(c.link).Render(clean(c.link)),
			c.viewWaiting("Waiting for you to approve…", s))
	case stepSpace:
		heading := title("Which space do you want to sync with?")
		about := wrap.Inherit(s.muted).Render("What's already in it is combined with what's here.")
		room := height - lipgloss.Height(heading) - lipgloss.Height(about) - 2
		if failed != "" {
			room -= lipgloss.Height(failed) + 1
		}
		parts = append(parts, heading, c.viewSpaces(width, room, s), about)
	case stepName:
		parts = append(parts, title("What do you want to name the space?"), viewInput(c.name, s))
	case stepSync:
		parts = append(parts, c.viewWaiting("Syncing…", s))
	}
	if failed != "" {
		parts = append(parts, failed)
	}
	for i, part := range parts {
		parts[i] = lipgloss.PlaceHorizontal(width, lipgloss.Center, part)
	}
	var block string
	for _, gap := range []int{2, 1, 0} {
		block = strings.Join(parts, strings.Repeat("\n", gap+1))
		if lipgloss.Height(block) <= height {
			break
		}
	}
	return lipgloss.PlaceVertical(height, lipgloss.Center, block)
}
