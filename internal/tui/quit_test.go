package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"joelw.dev/planner/internal/planner"
)

var ctrlC = tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}

// quits reports whether a key quits.
func quits(m model, msg tea.KeyPressMsg) bool {
	_, cmd := fork(m).Update(msg)
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func TestQuit(t *testing.T) {
	inDir(t, "One\n", "")
	m := update(t, idle(t), load())
	if quits(m, press("q")) || update(t, m, press("q")).quitting != nil {
		t.Error("q quits")
	}
	for name, m := range map[string]model{
		"list":     m,
		"editor":   update(t, m, press("tab")),
		"picker":   typeText(t, update(t, m, press("tab")), "/"),
		"palette":  update(t, m, press("/")),
		"about":    run(t, typeText(t, update(t, m, press(">")), "about"), enter),
		"deleting": update(t, m, press("d")),
		"connect":  update(t, m, ctrlS),
		"create":   update(t, m, loadedMsg{today: today, missing: []string{planner.TasksFile}}),
	} {
		if quits(m, ctrlC) {
			t.Errorf("%s: quit without asking", name)
		}
		asked := update(t, m, ctrlC)
		shows(t, asked, "Are you sure you want to quit?")
		shows(t, asked, "enter confirm")
		if !quits(asked, ctrlC) {
			t.Errorf("%s: pressing it twice didn't quit", name)
		}
		if before, after := screen(m), screen(update(t, asked, esc)); before != after {
			t.Errorf("%s: canceling changed the screen from:\n%s\nto:\n%s", name, before, after)
		}
	}

	asked := update(t, m, ctrlC)
	if !quits(asked, press("y")) || quits(asked, press("n")) || !quits(asked, enter) {
		t.Error("y or the default didn't quit, or n did")
	}
	for _, k := range []tea.KeyPressMsg{press("n"), esc} {
		if update(t, asked, k).quitting != nil {
			t.Errorf("%s didn't close it", k)
		}
	}
	no := update(t, asked, press("tab"))
	if quits(no, enter) || update(t, no, enter).quitting != nil || !quits(update(t, no, right), enter) {
		t.Error("enter didn't do what's selected")
	}
	// Nothing reaches what's behind it.
	if got := update(t, m, press("tab"), ctrlC, press("x"), tea.PasteMsg{Content: "pasted"}); got.form.isDraft() {
		t.Errorf("wrote %q", got.form.input.Value())
	}

	if strings.Contains(screen(asked), "isn't saved") {
		t.Error("warns about nothing")
	}
	draft := update(t, typeText(t, update(t, m, press("tab")), "Buy milk"), ctrlC)
	shows(t, draft, "What you're writing isn't saved.")
	for _, size := range []tea.WindowSizeMsg{{Width: 200, Height: 50}, {Width: 40, Height: 12}, {Width: 20, Height: 6}, {Width: 1, Height: 1}} {
		if w, h := lipgloss.Size(update(t, draft, size).View().Content); w > size.Width || h > size.Height {
			t.Errorf("terminal is %dx%d, but the view is %dx%d", size.Width, size.Height, w, h)
		}
	}
}
