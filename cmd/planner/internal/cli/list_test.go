package cli

import (
	"bytes"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/theme"
)

func TestLine(t *testing.T) {
	const line = "(A) Call\x1b[2J  Élodie +Family @phone due:2026-12-24"
	const want = "(A) Call [2J  Élodie +Family @phone due:2026-12-24"
	for name, tokens := range map[string]theme.Tokens{"colors": theme.Default().Dark, "no colors": {}} {
		s := Styles{line: tokens.LineStyles()}
		got := s.Line(planner.TaskLine(), line)
		if ansi.Strip(got) != want {
			t.Errorf("%s: got text %q, want %q", name, ansi.Strip(got), want)
		}
		if got == want {
			t.Errorf("%s: got no styles", name)
		}
	}
}

func TestWriteRows(t *testing.T) {
	bold := lipgloss.NewStyle().Bold(true)
	var got bytes.Buffer
	if err := WriteRows(&got, [][]string{{"1", bold.Render("a"), "x"}, {bold.Render("10"), "日本", "y"}}); err != nil {
		t.Fatal(err)
	}
	// The buffer isn't a terminal, so it has no styles.
	if want := "1   a     x\n10  日本  y\n"; got.String() != want {
		t.Errorf("got\n%q\nwant\n%q", got.String(), want)
	}
}
