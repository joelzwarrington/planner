package tui

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"joelw.dev/planner/datepicker"
	"joelw.dev/planner/internal/planner"
)

const (
	pickerChoices = 6 // shown at once, at most
	// menuPrefix starts a word that searches what can be added to a line.
	menuPrefix = "/"
)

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
	dates      *datepicker.Model
	choices    []pickerChoice
	selected   int

	// fromMenu is whether the user asked for it, instead of writing a value. Then
	// all choices are shown, and what's typed replaces the value.
	fromMenu bool
	moved    bool // the user chose another date
	// without is the line from before it was added to by the menu.
	without       string
	withoutCursor int
}

type pickerChoice struct {
	name, about string
	value       string
	field       *planner.LineField // to add, for the menu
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
	if query, ok := strings.CutPrefix(line[start:end], menuPrefix); ok {
		if choices := f.menuChoices(query); len(choices) > 0 {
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
		dates := datepicker.New(date, planner.Today())
		dates.FirstWeekday = planner.WeekStart(date).Weekday()
		p.dates = &dates
		return p
	}

	if slot.Field.Kind == planner.FieldName {
		for _, n := range f.names[slot.Field.Key] {
			about := strconv.Itoa(n.Count) + " items"
			if n.Count == 1 {
				about = "1 item"
			}
			p.choices = append(p.choices, pickerChoice{name: n.Name, about: about, value: n.Name})
		}
	} else {
		for _, c := range slot.Field.Choices {
			choice := pickerChoice{name: c.Name, value: c.Value}
			if c.Value != c.Name {
				choice.about = c.Value
			}
			p.choices = append(p.choices, choice)
		}
	}
	if !fromMenu {
		p.choices = filterChoices(p.choices, p.value)
	}
	if len(p.choices) == 0 {
		return nil
	}
	// Start with the current value, or one that doesn't remove the field.
	p.selected = slices.IndexFunc(p.choices, func(c pickerChoice) bool { return p.value != "" && c.value == p.value })
	if p.selected < 0 {
		p.selected = max(0, slices.IndexFunc(p.choices, func(c pickerChoice) bool { return c.value != "" }))
	}
	return p
}

func (f *form) menuChoices(query string) []pickerChoice {
	var choices []pickerChoice
	for _, field := range f.format.Fields {
		choices = append(choices, pickerChoice{name: field.Name, about: field.About, value: field.Key, field: &field})
	}
	return filterChoices(choices, query)
}

// filterChoices returns the choices that have the text, with those that start with
// it first.
func filterChoices(choices []pickerChoice, text string) []pickerChoice {
	text = strings.ToLower(text)
	rank := func(c pickerChoice) int {
		name, value := strings.ToLower(c.name), strings.ToLower(c.value)
		switch {
		case strings.HasPrefix(name, text), value != "" && strings.HasPrefix(value, text):
			return 0
		case strings.Contains(name, text):
			return 1
		}
		return 2
	}
	var found []pickerChoice
	for _, c := range choices {
		if rank(c) < 2 {
			found = append(found, c)
		}
	}
	slices.SortStableFunc(found, func(a, b pickerChoice) int { return cmp.Compare(rank(a), rank(b)) })
	return found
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
	if choice.field == nil {
		if choice.value == p.value && !p.fromMenu && !always {
			return false
		}
		f.setLine(f.format.Set(line, p.slot, choice.value))
		return true
	}

	f.setLine(f.format.Add(line, p.start, p.end, *choice.field))
	if slot, ok := f.format.SlotAt(f.input.Value(), f.input.Position()); ok && slot.Field.Key == choice.field.Key {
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
		if rows < datepicker.Height || inner < datepicker.Width {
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
		names, abouts = max(names, ansi.StringWidth(clean(c.name))), max(abouts, ansi.StringWidth(c.about))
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
	name := clean(c.name)
	pad := strings.Repeat(" ", max(0, nameWidth-ansi.StringWidth(name))+2)
	return ansi.Truncate(style.Render(marker+name)+pad+styles.muted.Render(c.about), width, "…")
}

// viewDates returns the calendar, with its keys next to it if they fit.
func (p *picker) viewDates(width int, styles styles) string {
	dates := *p.dates
	dates.Styles = datepicker.Styles{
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
