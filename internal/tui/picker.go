package tui

import (
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"joelw.dev/planner/internal/planner"
)

const pickerChoices = 6 // shown at once, at most

var (
	pickUp    = key.NewBinding(key.WithKeys("up", "ctrl+p"))
	pickDown  = key.NewBinding(key.WithKeys("down", "ctrl+n"))
	clearDate = key.NewBinding(key.WithKeys("x"))
)

// picker helps to write the word that the cursor is in. It either has dates or
// choices.
type picker struct {
	start, end int              // of the word
	slot       planner.LineSlot // what's picked, unless it's the menu
	value      string           // that the slot has
	dates      *datePicker
	choices    []planner.Suggestion
	selected   int

	// fromMenu is whether the user asked for it, instead of writing a value. Then
	// all choices are shown, and what's typed replaces the value.
	fromMenu bool
	moved    bool // the user chose another date
	// without is the line from before it was added to by the menu.
	without       string
	withoutCursor int
}

// showPicker updates the picker after the cursor moved or the line was edited. It's
// only opened by writing, so that it isn't in the way when moving through the line.
func (f *form) showPicker(edited bool) {
	line, cursor := f.input.Value(), f.input.Position()
	start, end, ok := f.format.WordAt(line, cursor)
	if !ok || start != f.closedAt {
		f.closedAt = -1
	}
	if !edited && f.picker != nil && ok && start == f.picker.start {
		return
	}
	f.picker = nil
	if !edited || !ok || start == f.closedAt {
		return
	}
	if query, ok := strings.CutPrefix(line[start:end], planner.MenuPrefix); ok {
		if choices := f.format.Menu(query); len(choices) > 0 {
			f.picker = &picker{start: start, end: end, choices: choices}
		}
		return
	}
	if slot, ok := f.format.SlotAt(line, cursor); ok {
		f.picker = f.newPicker(slot, false)
	}
}

// newPicker returns a picker for a field, or nil if there's nothing to choose.
func (f *form) newPicker(slot planner.LineSlot, fromMenu bool) *picker {
	p := &picker{
		start: slot.Start, end: slot.End, slot: slot, fromMenu: fromMenu,
		value: f.input.Value()[slot.ValueStart:slot.ValueEnd],
	}
	if slot.Field.Kind == planner.FieldDate {
		date, err := time.Parse(time.DateOnly, p.value)
		if err != nil {
			date = planner.Today()
		}
		dates := newDatePicker(date, planner.Today())
		dates.FirstWeekday = planner.WeekStart(date).Weekday()
		p.dates = &dates
		return p
	}

	p.choices = slot.Field.Suggestions(f.names)
	if !fromMenu {
		p.choices = planner.FilterSuggestions(p.choices, p.value)
	}
	if len(p.choices) == 0 {
		return nil
	}
	// Start with the current value, or one that doesn't remove the field.
	p.selected = slices.IndexFunc(p.choices, func(c planner.Suggestion) bool { return p.value != "" && c.Value == p.value })
	if p.selected < 0 {
		p.selected = max(0, slices.IndexFunc(p.choices, func(c planner.Suggestion) bool { return c.Value != "" }))
	}
	return p
}

// updatePicker handles a key that's for the picker. It reports false if it's for
// the line.
func (f *form) updatePicker(msg tea.KeyPressMsg) bool {
	p := f.picker
	switch {
	case p.dates != nil && !p.slot.Field.Required && key.Matches(msg, clearDate):
		f.setLine(f.format.Set(f.input.Value(), p.slot, ""))
		return true
	case p.dates != nil && p.dates.Handles(msg):
		dates, _ := p.dates.Update(msg)
		p.dates, p.moved = &dates, true
		return true
	case p.dates == nil && key.Matches(msg, pickUp):
		p.selected = (p.selected + len(p.choices) - 1) % len(p.choices)
		return true
	case p.dates == nil && key.Matches(msg, pickDown):
		p.selected = (p.selected + 1) % len(p.choices)
		return true
	}
	if p.fromMenu && msg.Text != "" && msg.Text != " " {
		line := f.input.Value()
		f.input.SetValue(line[:p.slot.ValueStart] + line[p.slot.ValueEnd:])
		f.input.SetPosition(p.slot.ValueStart)
	}
	return false
}

// pick writes what's selected. It reports false if the user has written a value that
// shouldn't be replaced, so that enter saves it. With always, that's only for a date
// that isn't finished.
func (f *form) pick(always bool) bool {
	p, line := f.picker, f.input.Value()
	if p.dates != nil {
		value := planner.FormatDate(p.dates.Date())
		unfinished := p.value != "" && p.value != value && !p.moved
		if unfinished || p.value == value && !p.fromMenu && !always {
			return false
		}
		f.setLine(f.format.Set(line, p.slot, value))
		return true
	}
	choice := p.choices[p.selected]
	if choice.Field == nil {
		if choice.Value == p.value && !p.fromMenu && !always {
			return false
		}
		f.setLine(f.format.Set(line, p.slot, choice.Value))
		return true
	}

	f.setLine(f.format.Add(line, p.start, p.end, *choice.Field))
	if slot, ok := f.format.SlotAt(f.input.Value(), f.input.Position()); ok && slot.Field.Key == choice.Field.Key {
		if f.picker = f.newPicker(slot, true); f.picker != nil {
			f.picker.without = line[:p.start] + strings.TrimLeft(line[p.end:], " ")
			f.picker.withoutCursor = p.start
		}
	}
	return true
}

// setLine replaces the line, after which there's nothing to pick.
func (f *form) setLine(line string, cursor int) {
	f.input.SetValue(line)
	f.input.SetPosition(cursor)
	f.updateFormat()
	f.picker, f.closedAt = nil, -1
}

// closePicker leaves the word as it is, until the user goes to another one. If it
// was opened from the menu, the line is restored.
func (f *form) closePicker() {
	p := f.picker
	if p.fromMenu {
		f.setLine(p.without, p.withoutCursor)
		return
	}
	f.picker, f.closedAt = nil, p.start
}

// view returns the picker in a box, or on a line if there's no room for that.
func (p *picker) view(width, height int, styles styles) string {
	box := styles.pane
	inner := max(1, width-box.GetHorizontalFrameSize())
	rows := height - box.GetVerticalFrameSize()
	if p.dates != nil {
		if rows < datePickerHeight || inner < datePickerWidth {
			return ansi.Truncate(styles.label.Render(p.dates.Date().Format("Mon 2006-01-02")), width, "…")
		}
		return box.Render(p.viewDates(inner, styles))
	}
	if rows < 1 {
		return p.viewChoice(p.selected, 0, width, styles)
	}

	rows = min(rows, pickerChoices, len(p.choices))
	first := max(0, min(p.selected-rows/2, len(p.choices)-rows))
	names, abouts := 0, 0
	for _, c := range p.choices { // all of them, so that the box stays the same
		names, abouts = max(names, ansi.StringWidth(clean(c.Name))), max(abouts, ansi.StringWidth(c.About))
	}
	inner = min(inner, len("  ")+names+len("  ")+abouts)
	lines := make([]string, rows)
	for i := range lines {
		lines[i] = fit(p.viewChoice(first+i, names, inner, styles), inner)
	}
	return box.Render(strings.Join(lines, "\n"))
}

func (p *picker) viewChoice(i, nameWidth, width int, styles styles) string {
	c := p.choices[i]
	marker, style := "  ", lipgloss.NewStyle()
	if i == p.selected {
		marker, style = "› ", styles.label.Bold(true)
	}
	name := clean(c.Name)
	pad := strings.Repeat(" ", max(0, nameWidth-ansi.StringWidth(name))+2)
	return ansi.Truncate(style.Render(marker+name)+pad+styles.muted.Render(c.About), width, "…")
}

// viewDates returns the calendar, with its keys next to it if they fit.
func (p *picker) viewDates(width int, styles styles) string {
	dates := *p.dates
	dates.Styles = dateStyles{
		Title:    styles.title,
		Weekday:  styles.muted,
		Outside:  styles.muted,
		Today:    styles.today,
		Selected: styles.selectedDay,
	}
	keys := [][2]string{
		{"↑↓←→", "week, day"},
		{"t/T", "today, tomorrow"},
		{"w/W", "± 1 week"},
		{"m/M", "± 1 month"},
	}
	if !p.slot.Field.Required {
		keys = append(keys, [2]string{"x", "clear"})
	}
	hints := []string{"", ""} // next to the days
	for _, k := range keys {
		hints = append(hints, "   "+fit(k[0], 5)+styles.muted.Render(k[1]))
	}
	view := lipgloss.JoinHorizontal(lipgloss.Top, dates.View(), strings.Join(hints, "\n"))
	if lipgloss.Width(view) > width {
		return dates.View()
	}
	return view
}
