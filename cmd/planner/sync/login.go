package sync

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"joelw.dev/planner/cmd/internal/command"
	"joelw.dev/planner/cmd/planner/internal/cli"
	"joelw.dev/planner/internal/theme"
)

// showLogin shows the code and link of a login, for the user to approve it.
type showLogin func(code, link string)

// withLogin runs something that may need the user to log in. In a terminal, it shows
// the progress until that's done, and the user can cancel it.
func withLogin(cmd *cobra.Command, run func(context.Context, showLogin) error) error {
	w := cmd.ErrOrStderr()
	if w != os.Stderr || !term.IsTerminal(os.Stderr.Fd()) || !term.IsTerminal(os.Stdin.Fd()) || !command.InForeground(os.Stdin) {
		return run(cmd.Context(), func(code, link string) {
			fmt.Fprintf(w, "Your code is %s\n\nAuthorize this computer if the page shows the same code:\n%s\n\n", code, link)
		})
	}

	ctx, cancel := context.WithCancel(cmd.Context())
	defer cancel()
	ready, done := make(chan struct{}), make(chan error, 1)
	colors, ok := cli.Tokens(w)
	p := tea.NewProgram(newLoginModel(colors, ok, func() { close(ready) }), tea.WithContext(ctx), tea.WithOutput(os.Stderr))
	go func() {
		select {
		case <-ready: // or it would miss the messages
		case <-ctx.Done():
			done <- ctx.Err()
			return
		}
		done <- run(ctx, func(code, link string) { p.Send(loginMsg{code, link}) })
		p.Send(doneMsg{})
	}()
	_, showErr := p.Run()
	cancel()
	err := <-done // which is nil if it was done just before the user canceled
	if !errors.Is(err, context.Canceled) {
		return err
	}
	if showErr != nil && !errors.Is(showErr, tea.ErrInterrupted) {
		return showErr
	}
	return errors.New("login canceled")
}

type loginMsg struct{ code, link string }

type doneMsg struct{}

// loginModel shows a login that waits for the user to approve it.
type loginModel struct {
	started    func()
	code, link string // empty until the server responds
	width      int
	quitting   bool
	spinner    spinner.Model

	logo, codeStyle, primary, muted lipgloss.Style
}

// newLoginModel returns a model with the same styles as in the terminal UI, but
// without colors unless ok is set. It calls started once it can get messages.
func newLoginModel(t theme.Tokens, ok bool, started func()) loginModel {
	m := loginModel{
		started: started,
		spinner: spinner.New(spinner.WithSpinner(spinner.MiniDot)),
		logo:    lipgloss.NewStyle().Bold(true),
	}
	if ok {
		m.primary = m.primary.Foreground(t.Primary)
		m.muted = m.muted.Foreground(t.Muted)
	}
	m.codeStyle = m.primary.Bold(true)
	m.spinner.Style = m.primary
	return m
}

func (m loginModel) Init() tea.Cmd {
	m.started()
	return m.spinner.Tick
}

func (m loginModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case loginMsg:
		m.code, m.link = msg.code, msg.link
	case doneMsg:
		m.quitting = true
		return m, tea.Quit
	case tea.WindowSizeMsg:
		m.width = msg.Width
	case tea.KeyPressMsg:
		if s := msg.String(); s == "ctrl+c" || s == "esc" {
			m.quitting = true
			return m, tea.Quit
		}
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m loginModel) View() tea.View {
	if m.quitting {
		return tea.NewView("") // the result replaces it
	}
	const indent = 2
	width := m.width - indent
	if width < 1 {
		width = 80 - indent // until it's known
	}
	wrap := lipgloss.NewStyle().Width(width)

	var parts []string
	if m.code == "" {
		parts = append(parts, m.waiting("Connecting…"))
	} else {
		link := command.Clean(m.link)
		parts = append(parts,
			m.logo.Render(ansi.Truncate("☑ planner", width, "…")),
			wrap.Render("Your code is "+m.codeStyle.Render(command.Clean(m.code))+m.muted.Render(", check that the page shows the same one")),
			wrap.Render("Browser not opening? Visit:")+"\n"+m.muted.Hyperlink(link).Render(ansi.Hardwrap(link, width, true)),
			m.waiting("Waiting for you to authorize this computer…"),
		)
	}
	parts = append(parts, m.primary.Render("ctrl+c")+" "+m.muted.Render("cancel"))
	return tea.NewView(lipgloss.NewStyle().Padding(1, 0, 1, indent).Render(strings.Join(parts, "\n\n")))
}

func (m loginModel) waiting(text string) string {
	return m.spinner.View() + " " + m.muted.Render(text)
}
