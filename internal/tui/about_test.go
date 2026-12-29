package tui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"joelw.dev/planner/internal/planner"
)

func TestAbout(t *testing.T) {
	newHome(t)
	inDir(t, "", "")
	open := func(m model) model {
		return run(t, typeText(t, update(t, m, press(">")), "about"), enter)
	}

	m := open(update(t, newModel(t.Context(), start), tea.WindowSizeMsg{Width: 100, Height: 24}, load()))
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"☑ planner", "Version  " + planner.Version(), filepath.Base(dir), "Syncing  not configured", "esc close"} {
		shows(t, m, want)
	}
	// Other keys don't reach what is behind it.
	if got := update(t, m, press("n")); got.focus != focusMain || got.about == nil {
		t.Error("n did something")
	}
	for _, k := range []tea.KeyPressMsg{esc, enter, press("q")} {
		closed := update(t, m, k)
		if closed.about != nil {
			t.Errorf("%s didn't close it", k)
		}
		if update(t, closed, loadAbout()).about != nil {
			t.Error("it opened again once it was loaded")
		}
	}

	if err := os.Mkdir(".planner", 0o700); err != nil {
		t.Fatal(err)
	}
	link := `{"server": "https://planner.example.com", "space": {"id": "1", "name": "family"}}`
	if err := os.WriteFile(filepath.Join(".planner", "plannerd.json"), []byte(link), 0o600); err != nil {
		t.Fatal(err)
	}
	m = open(update(t, m, esc, load(), syncedMsg{}))
	for _, want := range []string{"Syncing  last synced 12:00 at family@planner.example.com"} {
		shows(t, m, want)
	}

	small := update(t, m, tea.WindowSizeMsg{Width: 30, Height: 12})
	if got := lipgloss.Width(small.viewAbout()); got > 30 {
		t.Errorf("it's %d wide:\n%s", got, small.viewAbout())
	}
	shows(t, small, "last synced")

	m.lastSync = time.Time{}
	shows(t, m, "not synced yet at family@planner.example.com")
	m.syncErr = planner.ErrNotLoggedIn
	shows(t, m, "logged out of family@planner.example.com")
}
