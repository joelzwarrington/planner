// datepicker.go is a Bubble Tea component to choose a date in a month's
// calendar.
package tui

import (
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

const (
	// datePickerWidth is how many columns the view has.
	datePickerWidth = 7*3 - 1
	// datePickerHeight is how many lines the view has, whichever month it shows.
	datePickerHeight = 2 + 6
)

// dateKeyMap has the keys that change the date.
type dateKeyMap struct {
	PreviousDay, NextDay     key.Binding
	WeekUp, WeekDown         key.Binding // the week above or below
	Today, Tomorrow          key.Binding
	NextWeek, PreviousWeek   key.Binding
	NextMonth, PreviousMonth key.Binding
}

// defaultDateKeyMap returns the arrow keys, and letters that go back in uppercase.
func defaultDateKeyMap() dateKeyMap {
	bind := func(k, help, desc string) key.Binding {
		return key.NewBinding(key.WithKeys(k), key.WithHelp(help, desc))
	}
	return dateKeyMap{
		PreviousDay:   bind("left", "←", "previous day"),
		NextDay:       bind("right", "→", "next day"),
		WeekUp:        bind("up", "↑", "previous week"),
		WeekDown:      bind("down", "↓", "next week"),
		Today:         bind("t", "t", "today"),
		Tomorrow:      bind("T", "T", "tomorrow"),
		NextWeek:      bind("w", "w", "next week"),
		PreviousWeek:  bind("W", "W", "previous week"),
		NextMonth:     bind("m", "m", "next month"),
		PreviousMonth: bind("M", "M", "previous month"),
	}
}

// dateStyles are for the parts of the view.
type dateStyles struct {
	Title    lipgloss.Style // the month
	Weekday  lipgloss.Style
	Day      lipgloss.Style
	Outside  lipgloss.Style // days of other months
	Today    lipgloss.Style
	Selected lipgloss.Style
}

// defaultDateStyles returns styles without colors.
func defaultDateStyles() dateStyles {
	return dateStyles{
		Title:    lipgloss.NewStyle().Bold(true),
		Weekday:  lipgloss.NewStyle().Faint(true),
		Outside:  lipgloss.NewStyle().Faint(true),
		Today:    lipgloss.NewStyle().Underline(true),
		Selected: lipgloss.NewStyle().Reverse(true),
	}
}

// datePicker is the state of the calendar. Use [newDatePicker] to create one.
type datePicker struct {
	KeyMap       dateKeyMap
	Styles       dateStyles
	FirstWeekday time.Weekday

	date, today time.Time
}

// newDatePicker returns a calendar with a selected date, given today's. Only the
// dates of these are used.
func newDatePicker(date, today time.Time) datePicker {
	m := datePicker{KeyMap: defaultDateKeyMap(), Styles: defaultDateStyles(), today: dateOf(today)}
	m.SetDate(date)
	return m
}

// Date returns the selected date, as midnight UTC.
func (m datePicker) Date() time.Time { return m.date }

// SetDate selects a date.
func (m *datePicker) SetDate(date time.Time) { m.date = dateOf(date) }

// Update selects another date if msg is one of the keys for that.
func (m datePicker) Update(msg tea.Msg) (datePicker, tea.Cmd) {
	if msg, ok := msg.(tea.KeyPressMsg); ok {
		if date, ok := m.move(msg); ok {
			m.date = date
		}
	}
	return m, nil
}

// Handles reports whether [datePicker.Update] uses a key, so that others can be for
// something else.
func (m datePicker) Handles(msg tea.KeyPressMsg) bool {
	_, ok := m.move(msg)
	return ok
}

func (m datePicker) move(msg tea.KeyPressMsg) (time.Time, bool) {
	switch k := m.KeyMap; {
	case key.Matches(msg, k.PreviousDay):
		return m.date.AddDate(0, 0, -1), true
	case key.Matches(msg, k.NextDay):
		return m.date.AddDate(0, 0, 1), true
	case key.Matches(msg, k.WeekUp, k.PreviousWeek):
		return m.date.AddDate(0, 0, -7), true
	case key.Matches(msg, k.WeekDown, k.NextWeek):
		return m.date.AddDate(0, 0, 7), true
	case key.Matches(msg, k.Today):
		return m.today, true
	case key.Matches(msg, k.Tomorrow):
		return m.today.AddDate(0, 0, 1), true
	case key.Matches(msg, k.NextMonth):
		return addMonths(m.date, 1), true
	case key.Matches(msg, k.PreviousMonth):
		return addMonths(m.date, -1), true
	}
	return m.date, false
}

// View returns the month of the selected date.
func (m datePicker) View() string {
	first := m.date.AddDate(0, 0, 1-m.date.Day())
	day := first.AddDate(0, 0, -((int(first.Weekday()) - int(m.FirstWeekday) + 7) % 7))

	title := m.Styles.Title.Render(m.date.Format("January 2006"))
	rows := []string{lipgloss.PlaceHorizontal(datePickerWidth, lipgloss.Center, title)}
	weekdays := make([]string, 7)
	for i := range weekdays {
		weekdays[i] = m.Styles.Weekday.Render(day.AddDate(0, 0, i).Format("Mon")[:2])
	}
	rows = append(rows, strings.Join(weekdays, " "))
	for len(rows) < datePickerHeight {
		cells := make([]string, 7)
		for i := range cells {
			style := m.Styles.Day
			switch {
			case day.Equal(m.date):
				style = m.Styles.Selected
			case day.Equal(m.today):
				style = m.Styles.Today
			case day.Month() != m.date.Month():
				style = m.Styles.Outside
			}
			number := strconv.Itoa(day.Day())
			cells[i] = style.Render(strings.Repeat(" ", 2-len(number)) + number)
			day = day.AddDate(0, 0, 1)
		}
		rows = append(rows, strings.Join(cells, " "))
	}
	return strings.Join(rows, "\n")
}

// addMonths returns the same day of another month, or the last day of that month if
// it's shorter.
func addMonths(date time.Time, n int) time.Time {
	y, m, d := date.Date()
	first := time.Date(y, m+time.Month(n), 1, 0, 0, 0, 0, date.Location())
	last := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(d, last)-1)
}

func dateOf(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
