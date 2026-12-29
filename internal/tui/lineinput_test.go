package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func focused(value string, width int) lineInput {
	m := newLineInput()
	m.SetWidth(width)
	m.SetValue(value)
	m.Focus()
	return m
}

func send(m lineInput, msgs ...tea.Msg) lineInput {
	for _, msg := range msgs {
		m, _ = m.Update(msg)
	}
	return m
}

func ctrl(r rune) tea.KeyPressMsg       { return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl} }
func special(r rune) tea.KeyPressMsg    { return tea.KeyPressMsg{Code: r} }
func typed(text string) tea.KeyPressMsg { return tea.KeyPressMsg{Code: []rune(text)[0], Text: text} }

func TestEdit(t *testing.T) {
	left, backspace := special(tea.KeyLeft), special(tea.KeyBackspace)
	tests := []struct {
		name, value string
		msgs        []tea.Msg
		want        string // with | for the cursor
	}{
		{"type", "ab", []tea.Msg{typed("c"), typed(" ")}, "abc |"},
		{"insert", "ab", []tea.Msg{left, typed("c")}, "ac|b"},
		{"paste lines", "a", []tea.Msg{tea.PasteMsg{Content: "b\r\nc\td\x1b[1m"}}, "ab c d [1m|"},
		{"whole characters", "a👩‍👩‍👧é", []tea.Msg{left, left, typed("x")}, "ax|👩‍👩‍👧é"},
		{"delete whole characters", "a👩‍👩‍👧", []tea.Msg{backspace}, "a|"},
		{"combining", "e", []tea.Msg{typed("\u0301"), backspace}, "|"},
		{"at the start", "ab", []tea.Msg{ctrl('a'), backspace, left, special(tea.KeyDelete)}, "|b"},
		{"at the end", "ab", []tea.Msg{special(tea.KeyRight), special(tea.KeyDelete)}, "ab|"},
		{"delete words", "one two  three", []tea.Msg{ctrl('w'), ctrl('w')}, "one |"},
		{"words", "one two", []tea.Msg{ctrl('a'), tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModAlt}, ctrl('k')}, "one|"},
		{"delete to start", "one two", []tea.Msg{tea.KeyPressMsg{Code: 'b', Mod: tea.ModAlt}, ctrl('u')}, "|two"},
	}
	for _, test := range tests {
		m := send(focused(test.value, 40), test.msgs...)
		if got := m.Value()[:m.Position()] + "|" + m.Value()[m.Position():]; got != test.want {
			t.Errorf("%s: got %q, want %q", test.name, got, test.want)
		}
	}

	blurred := focused("a", 40)
	blurred.Blur()
	if got := send(blurred, typed("b")).Value(); got != "a" {
		t.Errorf("typed %q without focus", got)
	}
}

func TestWrap(t *testing.T) {
	tests := []struct {
		value string
		width int
		want  string
	}{
		{"", 10, " "},
		{"one two three", 10, "one two \nthree "},
		{"one two", 8, "one two "},                   // the cursor fits after it
		{"one two ", 8, "one two \n "},               // but not after a space
		{"abcdefghij kl", 5, "abcd\nefgh\nij \nkl "}, // too long for a line
		{"日本語", 5, "日本\n語 "},
		{"ab", 1, "a\nb\n "},
	}
	for _, test := range tests {
		m := focused(test.value, test.width)
		got := ansi.Strip(m.View())
		if got != test.want || m.Height() != strings.Count(test.want, "\n")+1 {
			t.Errorf("%q in %d: got %q in %d lines, want %q", test.value, test.width, got, m.Height(), test.want)
		}
		if w := lipgloss.Width(got); w > test.width {
			t.Errorf("%q: got width %d, want at most %d", test.value, w, test.width)
		}
	}
}

func TestMoveBetweenLines(t *testing.T) {
	up, down := special(tea.KeyUp), special(tea.KeyDown)
	m := focused("one two three four", 10) // "one two ", "three " and "four"
	for i, step := range []struct {
		key  tea.Msg
		want int
	}{{up, 12}, {up, 4}, {up, 0}, {down, 8}, {down, 14}, {down, 18}} {
		if m = send(m, step.key); m.Position() != step.want {
			t.Errorf("step %d: at %d, want %d", i, m.Position(), step.want)
		}
	}
}

func TestMaxHeight(t *testing.T) {
	m := focused("one two three four", 6)
	m.SetMaxHeight(2)
	if got := ansi.Strip(m.View()); got != "three \nfour " {
		t.Errorf("got %q", got)
	}
	m = send(m, ctrl('a'))
	if got := ansi.Strip(m.View()); got != "one \ntwo " {
		t.Errorf("at the start: got %q", got)
	}
}

func TestHighlight(t *testing.T) {
	bold, faint := lipgloss.NewStyle().Bold(true), lipgloss.NewStyle().Faint(true)
	m := newLineInput()
	m.SetWidth(6)
	m.SetValue("a bcd efg")
	m.Highlight = func(value string) []lineSpan {
		return []lineSpan{{2, 5, bold}, {6, len(value), faint}}
	}
	// A span can go on after a line.
	if got, want := m.View(), "a "+bold.Render("bcd")+" \n"+faint.Render("efg"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	m.Focus()
	m.SetPosition(3)
	if got := m.View(); !strings.Contains(got, bold.Render("b")) || !strings.Contains(got, bold.Render("d")) || ansi.Strip(got) != "a bcd \nefg" {
		t.Errorf("with a cursor: got %q", got)
	}
}
