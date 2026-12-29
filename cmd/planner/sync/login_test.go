package sync

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/theme"
)

func TestLoginModel(t *testing.T) {
	const link = "http://localhost:8080/device?code=BCDF-GHJK"
	started := false
	var m tea.Model = newLoginModel(theme.Default().Dark, true, func() { started = true })
	if m.Init(); !started {
		t.Error("didn't start")
	}
	send := func(msg tea.Msg) (cmd tea.Cmd) {
		m, cmd = m.Update(msg)
		return cmd
	}
	screen := func() string { return ansi.Strip(m.View().Content) }
	if s := screen(); !strings.Contains(s, "Connecting…") || strings.Contains(s, "code") {
		t.Errorf("before the server responds:\n%s", s)
	}
	send(loginMsg{"BCDF-GHJK", link})
	for _, width := range []int{0, 1, 10, 30, 80, 200} {
		send(tea.WindowSizeMsg{Width: width})
		s := screen()
		for line := range strings.Lines(s) {
			if w := ansi.StringWidth(strings.TrimRight(line, " \n")); width >= 80 && w > width {
				t.Errorf("a line is %d wide in a terminal of %d:\n%s", w, width, s)
			}
		}
		if width >= 80 && (!strings.Contains(s, "☑ planner") || !strings.Contains(s, "Your code is BCDF-GHJK") || !strings.Contains(s, link) || !strings.Contains(s, "Waiting for you")) {
			t.Errorf("in a terminal of %d:\n%s", width, s)
		}
	}
	for _, msg := range []tea.Msg{doneMsg{}, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}, tea.KeyPressMsg{Code: tea.KeyEscape}} {
		after, cmd := m.Update(msg)
		if cmd == nil || after.View().Content != "" {
			t.Errorf("%v: still shown", msg)
		}
	}
}

func TestLoginServer(t *testing.T) {
	wantServer := func(want string) {
		t.Helper()
		if got, err := planner.LoginServer(); err != nil || got != want {
			t.Errorf("got %q, error %v, want %q", got, err, want)
		}
	}
	url := startServer(t)
	c := newComputer(t)
	c.login(t, url, signUp(t, url))
	wantServer("http://localhost:8080")

	// A linked directory keeps its server.
	c.run(t, "sync", "link")
	c.run(t, "sync", "logout")
	wantServer(url)
	_, messages, err := c.tryWith(t, approver{t, signUp(t, url)}, "sync", "login")
	if err != nil || !strings.Contains(messages, "Logged in to "+url) {
		t.Errorf("got %s, error %v", messages, err)
	}
}
