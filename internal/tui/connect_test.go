package tui

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/db"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/server"
	"joelw.dev/planner/internal/server/servertest"
)

// newServer returns the address of a server, and a browser that is signed in.
func newServer(t *testing.T) (string, *servertest.Browser) {
	t.Helper()
	var handler http.Handler
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	// Passkeys don't work with an IP address.
	url := strings.Replace(ts.URL, "127.0.0.1", "localhost", 1)
	store, err := db.Open(t.Context(), filepath.Join(t.TempDir(), "plannerd.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	s, err := server.New(store, server.Config{
		URL:      url,
		MaxUsers: 10,
		Logger:   slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	handler = s
	t.Cleanup(ts.Close)
	b := servertest.NewBrowser(t, url, url)
	if err := b.SignUp(t.Context(), "joel", ""); err != nil {
		t.Fatal(err)
	}
	return url, b
}

// newHome makes the user not logged in, and unable to open a browser.
func newHome(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("BROWSER", "true") // a command that does nothing
}

func shows(t *testing.T, m model, want string) {
	t.Helper()
	if s := screen(m); !strings.Contains(s, want) {
		t.Fatalf("%q isn't shown:\n%s", want, s)
	}
}

// next sends a message to m, and returns the only result that isn't of a spinner or
// cursor.
func next(t *testing.T, m model, msg tea.Msg) (model, tea.Msg) {
	t.Helper()
	updated, cmd := m.Update(msg)
	msgs := results(cmd)
	if len(msgs) != 1 {
		t.Fatalf("got results %v, want one", msgs)
	}
	return updated.(model), msgs[0]
}

func approve(t *testing.T, m model, b *servertest.Browser, msg tea.Msg) model {
	t.Helper()
	login, ok := msg.(loginMsg)
	if !ok {
		t.Fatalf("got %#v, want a login", msg)
	}
	shows(t, update(t, m, login), login.code)
	shows(t, update(t, m, login), "Log in using your browser")
	if s := screen(update(t, m, login)); strings.Contains(s, "With sync") {
		t.Errorf("still shows the features:\n%s", s)
	}
	_, code, _ := strings.Cut(login.link, "/device?code=")
	if err := b.Approve(t.Context(), code); err != nil {
		t.Fatal(err)
	}
	return run(t, m, login)
}

func TestConnect(t *testing.T) {
	newHome(t)
	inDir(t, "Call Mom\n", "")
	url, browser := newServer(t)

	m := update(t, newModel(t.Context(), start), tea.WindowSizeMsg{Width: 100, Height: 24}, load())
	m = run(t, m, ctrlS)
	shows(t, m, "Sync tasks and events remotely?")
	if s := screen(m); strings.Contains(s, "server") {
		t.Errorf("asks to log in already:\n%s", s)
	}
	m = run(t, m, enter)
	shows(t, m, "sign up on your server")
	shows(t, m, "enter log in")
	if planner.Linked() {
		t.Fatal("linked without asking")
	}
	shows(t, m, planner.DefaultServer())
	clear := tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}
	m = run(t, m, clear, enter)
	shows(t, m, "can't be empty")
	m = run(t, m, press("q"), enter)
	shows(t, m, "invalid server address")
	m = update(t, m, tea.KeyPressMsg{Code: tea.KeyBackspace}, tea.PasteMsg{Content: url})
	m, msg := next(t, m, enter)
	shows(t, m, "Connecting…")
	m = approve(t, m, browser, msg)
	shows(t, m, "› personal")
	shows(t, m, "New space…")
	if planner.Linked() {
		t.Fatal("linked without asking for a space")
	}
	m = run(t, m, enter)
	shows(t, m, "Syncing…")
	if !m.syncing || !planner.Linked() {
		t.Fatalf("syncing %v, linked %v after logging in", m.syncing, planner.Linked())
	}
	m = update(t, m, syncFiles(t.Context())())
	if m.connection != nil || m.syncErr != nil {
		t.Errorf("got error %v after syncing:\n%s", m.syncErr, screen(m))
	}
	if got := readTasks(t); !strings.Contains(got, "id:") {
		t.Errorf("didn't sync %q", got)
	}

	// It only asks once.
	if m = update(t, m, load(), ctrlS); m.connection != nil || !m.syncing {
		t.Errorf("asked again:\n%s", screen(m))
	}

	// After logging out, it's known which server to use.
	if _, err := planner.Logout(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	m = update(t, m, syncFiles(t.Context())())
	if s := screen(m); strings.Contains(s, "logged in") {
		t.Errorf("complains about not being logged in:\n%s", s)
	}
	m = run(t, m, ctrlS)
	shows(t, m, "Log in again to keep syncing?")
	shows(t, m, "enter log in")
	m, msg = next(t, m, enter)
	m, msg = next(t, m, msg)
	m = update(t, approve(t, m, browser, msg), syncFiles(t.Context())())
	if m.connection != nil || m.syncErr != nil {
		t.Errorf("got error %v after logging in again:\n%s", m.syncErr, screen(m))
	}

	// Another directory doesn't need a login.
	inDir(t, "", "")
	m = run(t, update(t, newModel(t.Context(), start), tea.WindowSizeMsg{Width: 100, Height: 20}, load()), ctrlS)
	m = run(t, m, enter, down, enter)
	shows(t, m, "name the space")
	if dir, err := os.Getwd(); err != nil || m.connection.name.Value() != filepath.Base(dir) {
		t.Errorf("suggested the name %q in %s, error %v", m.connection.name.Value(), dir, err)
	}
	m = fill(t, m, "personal")
	shows(t, m, "already have a space")
	m = run(t, m, esc)
	shows(t, m, "› New space…")
	m = fill(t, run(t, m, enter), "work")
	if !m.syncing || m.connection.step != stepSync {
		t.Errorf("didn't sync:\n%s", screen(m))
	}
	if link, err := planner.LoadLink(); err != nil || link.Space.Name != "work" {
		t.Errorf("got link %+v, error %v", link, err)
	}
}

func TestCancelConnect(t *testing.T) {
	newHome(t)
	inDir(t, "", "")
	m := update(t, newModel(t.Context(), start), tea.WindowSizeMsg{Width: 100, Height: 20}, load(), ctrlS, enter)
	c := m.connection
	m = update(t, m, esc)
	if m.connection != nil || c.ctx.Err() == nil {
		t.Fatal("still connecting")
	}
	// What was in progress doesn't affect the next one.
	m = update(t, m, connectedMsg{c: c}, ctrlS, connectedMsg{c: c}, linkedMsg{c: c}, loggedInMsg{c: c}, loginMsg{c: c})
	shows(t, m, "Sync tasks and events remotely?")
	if m.syncing {
		t.Error("synced after canceling")
	}
	m = update(t, m, enter, connectedMsg{c: m.connection, err: errors.New("no\nroute")})
	shows(t, m, "no route")
	shows(t, m, "enter sync")
}

func TestConnectFullWidth(t *testing.T) {
	inDir(t, "Call Mom +Family\n", "")
	m := update(t, newModel(t.Context(), start), tea.WindowSizeMsg{Width: 200, Height: 20}, load())
	shows(t, m, "Projects")
	m = update(t, m, ctrlS)
	if s := screen(m); strings.Contains(s, "Projects") || strings.Count(strings.SplitN(s, "\n", 2)[0], "╭") != 1 {
		t.Errorf("shows more than that:\n%s", s)
	}
	shows(t, update(t, m, esc), "Projects")
}

func TestOffer(t *testing.T) {
	newHome(t)
	inDir(t, "", "")
	m := run(t, update(t, newModel(t.Context(), start), tea.WindowSizeMsg{Width: 80, Height: 24}, load()), ctrlS)
	for _, want := range []string{"with git", "On this computer", "With sync", "A website", "Manage tasks and events in multiple spaces"} {
		shows(t, m, want)
	}
	// Errors are shown even if there isn't room for the rest.
	for _, size := range []tea.WindowSizeMsg{{Width: 200, Height: 50}, {Width: 80, Height: 24}, {Width: 50, Height: 24}, {Width: 40, Height: 8}, {Width: 1, Height: 1}} {
		m = update(t, m, size, connectedMsg{c: m.connection, err: errors.New("no route")})
		if size.Width > 1 {
			shows(t, m, "Sync tasks and events")
			shows(t, m, "no route")
		}
	}
}

func TestManySpaces(t *testing.T) {
	inDir(t, "", "")
	m := update(t, newModel(t.Context(), start), tea.WindowSizeMsg{Width: 60, Height: 14}, load(), ctrlS, enter)
	msg := connectedMsg{c: m.connection}
	for i := range 30 {
		msg.spaces = append(msg.spaces, api.Space{ID: fmt.Sprint(i), Name: fmt.Sprintf("space %d", i)})
	}
	m = update(t, m, msg)
	for range 20 {
		m = update(t, m, down)
	}
	shows(t, m, "› space 20")
	shows(t, m, "combined with")
	for range 20 {
		m = update(t, m, down)
	}
	shows(t, m, "› New space…")
	m = update(t, m, enter, esc, press("k"), enter, linkedMsg{c: m.connection, back: stepSpace, err: errors.New("no route")})
	shows(t, m, "› space 29")
	shows(t, m, "no route")
}
