package tui

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func date(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func TestDatePickerKeys(t *testing.T) {
	// Only the date of what it's given is used.
	today := time.Date(2026, 12, 23, 23, 30, 0, 0, time.FixedZone("", -5*60*60))
	m := newDatePicker(date(2027, 1, 31), today)
	for _, step := range []struct {
		key  tea.KeyPressMsg
		want string
	}{
		{tea.KeyPressMsg{Code: 'm', Text: "m"}, "2027-02-28"},
		{tea.KeyPressMsg{Code: 'm', Mod: tea.ModShift, Text: "M"}, "2027-01-28"},
		{tea.KeyPressMsg{Code: tea.KeyRight}, "2027-01-29"},
		{tea.KeyPressMsg{Code: tea.KeyDown}, "2027-02-05"},
		{tea.KeyPressMsg{Code: tea.KeyLeft}, "2027-02-04"},
		{tea.KeyPressMsg{Code: tea.KeyUp}, "2027-01-28"},
		{tea.KeyPressMsg{Code: 'w', Text: "w"}, "2027-02-04"},
		{tea.KeyPressMsg{Code: 'w', Mod: tea.ModShift, Text: "W"}, "2027-01-28"},
		{tea.KeyPressMsg{Code: 't', Text: "t"}, "2026-12-23"},
		{tea.KeyPressMsg{Code: 't', Mod: tea.ModShift, Text: "T"}, "2026-12-24"},
	} {
		if !m.Handles(step.key) {
			t.Errorf("%s isn't handled", step.key)
		}
		m, _ = m.Update(step.key)
		if got := m.Date().Format(time.DateOnly); got != step.want {
			t.Errorf("after %s: got %s, want %s", step.key, got, step.want)
		}
	}
	if m.Handles(tea.KeyPressMsg{Code: '1', Text: "1"}) {
		t.Error("handles a digit")
	}
}

func TestDatePickerView(t *testing.T) {
	m := newDatePicker(date(2026, 12, 23), date(2026, 12, 24))
	m.FirstWeekday = time.Monday
	want := `   December 2026    
Mo Tu We Th Fr Sa Su
30  1  2  3  4  5  6
 7  8  9 10 11 12 13
14 15 16 17 18 19 20
21 22 23 24 25 26 27
28 29 30 31  1  2  3
 4  5  6  7  8  9 10`
	if got := ansi.Strip(m.View()); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	// The size is always the same, so that nothing moves.
	for month := range 24 {
		m.SetDate(date(2026, time.Month(month+1), 1))
		if w, h := lipgloss.Size(m.View()); w != datePickerWidth || h != datePickerHeight {
			t.Errorf("%s: got %dx%d", m.Date().Format("2006-01"), w, h)
		}
	}
}
