package tui

import (
	"errors"
	"strings"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/lineinput"
	"joelw.dev/planner/todotxt"
)

const (
	formWidth = 72 // at most, including the border
	// formHeight is what a form usually has. Its place is based on that, so that it
	// stays there when the height changes.
	formHeight = 8
	// formContentHeight is the least to leave for the line and its summary when
	// showing all of the help.
	formContentHeight = 3
	// formHelpHeight is of the keys at the bottom and the empty line above them.
	formHelpHeight = 2
	prompt         = "› "
)

// form edits an item as its line in the file, over the panes.
type form struct {
	item     formItem
	format   planner.LineFormat
	input    lineinput.Model
	original string // what the item had when it was opened, or empty for a new one
	conflict bool   // it was changed elsewhere since
	saving   bool
	err      error // from saving

	names  map[string][]planner.NameCount // of projects and contexts, by their prefix
	picker *picker                        // nil unless it's shown
	// closedAt is where the word starts that the user closed the picker of, or -1.
	closedAt int

	width, height int // of the content between the title and help
	styles        styles
}

// formItem is what a form is for.
type formItem interface {
	title() string
	// savedText says what was done, once it's saved.
	savedText() string
	format() planner.LineFormat
	// line returns what to start with, without an ID.
	line() string
	isNew() bool
	// save returns a command that saves a valid line, and results in a savedMsg.
	save(line string) tea.Cmd
	// replace makes save replace the current version of the item, after an
	// ErrItemChanged. It returns the line of that version.
	replace(current savedMsg) string
}

// savedMsg has the item that was saved, or the current one for
// planner.ErrItemChanged.
type savedMsg struct {
	task  *todotxt.Task
	event *calendartxt.Event
	err   error
}

func newForm(item formItem, names map[string][]planner.NameCount) *form {
	f := &form{item: item, format: item.format(), names: names, closedAt: -1, input: lineinput.New()}
	f.input.SetValue(item.line())
	if !item.isNew() {
		f.original = f.input.Value()
	}
	return f
}

// resize fits the form in a terminal with the given size.
func (f *form) resize(width, height int, styles styles) {
	f.styles = styles
	f.width = max(1, min(width, formWidth)-styles.focusedPane.GetHorizontalFrameSize())
	f.height = max(1, height-styles.focusedPane.GetVerticalFrameSize()-1-formHelpHeight)
	f.input.SetWidth(f.width - ansi.StringWidth(prompt))
	f.input.Highlight = f.highlight
}

// highlight returns the colors of a line.
func (f *form) highlight(line string) []lineinput.Span {
	var spans []lineinput.Span
	for _, p := range f.format.Parts(line) {
		if style, ok := f.styles.line[p.Kind]; ok {
			spans = append(spans, lineinput.Span{Start: p.Start, End: p.End, Style: style})
		}
	}
	return spans
}

// update handles a message that's for the line, or for the picker if it's shown.
func (f *form) update(msg tea.Msg) tea.Cmd {
	if press, ok := msg.(tea.KeyPressMsg); ok {
		f.err = nil
		if f.picker != nil && f.updatePicker(press) {
			return nil
		}
	}
	line, cursor := f.input.Value(), f.input.Position()
	var cmd tea.Cmd
	f.input, cmd = f.input.Update(msg)
	if edited := f.input.Value() != line; edited || f.input.Position() != cursor {
		f.showPicker(edited)
	}
	return cmd
}

// unchanged reports whether there's nothing to save.
func (f *form) unchanged() bool {
	return !f.item.isNew() && !f.conflict && f.input.Value() == f.original
}

func (f *form) save() tea.Cmd {
	f.picker = nil
	if _, f.err = f.format.Describe(f.input.Value()); f.err != nil {
		return nil
	}
	f.saving = true
	return f.item.save(f.input.Value())
}

// view returns the form with the keys that work in it. All of the help also has an
// example of a line, and more keys unless there's a picker or no room for them.
func (f *form) view(keys formKeyMap, showAll bool) string {
	picking := f.picker != nil
	keys.Choose.SetEnabled(picking && f.picker.dates == nil)
	keys.Pick.SetEnabled(picking)
	keys.Close.SetEnabled(picking)
	for _, k := range []*key.Binding{&keys.Save, &keys.Add, &keys.Cancel, &keys.Help, &keys.Quit} {
		k.SetEnabled(!picking)
	}
	h := help.New()
	h.Styles = f.styles.help
	h.SetWidth(f.width)
	helpView, height := h.View(keys), f.height
	if showAll && !picking {
		keys.Help.SetHelp("ctrl+g", "less help")
		full := h.FullHelpView(keys.FullHelp())
		if left := height + lipgloss.Height(helpView) - lipgloss.Height(full); left >= formContentHeight {
			helpView, height = full, left
		}
	}
	title := f.styles.title.Render(ansi.Truncate(f.item.title(), f.width, "…"))
	return f.styles.focusedPane.Width(f.width + f.styles.focusedPane.GetHorizontalFrameSize()).
		Render(title + "\n" + f.viewContent(height, showAll) + "\n\n" + helpView)
}

// viewContent returns the line with what's below it, leaving out what doesn't fit in
// the height.
func (f *form) viewContent(height int, showExample bool) string {
	summary := f.viewSummary()
	room := height - lipgloss.Height(summary)

	input := f.input // as its height depends on the rest
	lines := input.Height()
	if f.picker != nil {
		lines = min(lines, room-3) // a border and something to choose
	}
	lines = max(1, min(lines, room))
	input.SetMaxHeight(lines)
	line := lipgloss.JoinHorizontal(lipgloss.Top, f.styles.label.Render(prompt), input.View())
	rows := []string{line}
	room -= lines

	if f.picker != nil && room > 0 {
		view := f.picker.view(f.width, room, f.styles)
		rows = append(rows, view)
		room -= lipgloss.Height(view)
	}
	if room > 0 {
		rows = append(rows, "")
		room--
	}
	rows = append(rows, summary)
	if showExample && room > 1 {
		rows = append(rows, "", f.viewExample())
	}
	all := strings.Split(strings.Join(rows, "\n"), "\n")
	return strings.Join(all[:min(len(all), height)], "\n")
}

// viewSummary returns what the line says, or what's wrong with it.
func (f *form) viewSummary() string {
	style := f.styles.muted
	var text string
	switch {
	case f.saving:
		text = "Saving…"
	case f.err != nil:
		style, text = f.styles.alert, errorText(f.err)
	default:
		var err error
		if text, err = f.format.Describe(f.input.Value()); err != nil {
			if text = errorText(err); err == planner.ErrEmpty {
				text = "Nothing written yet"
			}
			// It isn't wrong yet if the user is still writing it.
			if f.picker == nil && !errors.Is(err, planner.ErrEmpty) {
				style = f.styles.alert
			}
		}
	}
	if text = clean(text); f.picker != nil { // which needs the room more
		return style.Render(ansi.Truncate(text, f.width, "…"))
	}
	return style.Width(f.width).Render(text)
}

func errorText(err error) string { return strings.ReplaceAll(err.Error(), "calendartxt: ", "") }

func (f *form) viewExample() string {
	example := lineinput.New()
	example.Highlight = f.highlight
	example.SetWidth(len(f.format.Example) + 1) // on one line
	example.SetValue(f.format.Example)
	return ansi.Truncate(f.styles.muted.Render("e.g. ")+example.View(), f.width, "…")
}

// openForm shows a form for an item, over the pane that it's in.
func (m *model) openForm(p pane, item formItem) tea.Cmd {
	var projects, contexts [][]string
	for _, t := range m.tasks {
		projects, contexts = append(projects, t.Projects), append(contexts, t.Contexts)
	}
	for _, e := range m.calendar {
		projects, contexts = append(projects, e.Projects), append(contexts, e.Contexts)
	}
	m.form = newForm(item, map[string][]planner.NameCount{
		planner.KeyProject: planner.CountNames(projects),
		planner.KeyContext: planner.CountNames(contexts),
	})
	m.focus = p
	m.layout()
	return m.form.input.Focus()
}

func (m model) handleFormKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	f := m.form
	switch {
	case key.Matches(msg, m.formKeys.Quit):
		return m, tea.Quit
	case f.saving:
		return m, nil
	case key.Matches(msg, m.formKeys.Help):
		m.help.ShowAll = !m.help.ShowAll
		m.layout()
		return m, nil
	case f.picker != nil && key.Matches(msg, m.formKeys.Close):
		f.closePicker()
		return m, nil
	case f.picker != nil && key.Matches(msg, m.formKeys.Pick) && f.pick(msg.Code == tea.KeyTab):
		return m, nil
	case key.Matches(msg, m.formKeys.Save):
		if !f.unchanged() {
			return m, f.save()
		}
		m.closeForm()
		return m, nil
	case key.Matches(msg, m.formKeys.Cancel):
		m.closeForm()
		return m, nil
	}
	return m, f.update(msg)
}

func (m *model) closeForm() {
	m.form = nil
	m.layout()
}

// updateForm sends the form a message that isn't a key.
func (m model) updateForm(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.form.saving {
		return m, nil
	}
	return m, m.form.update(msg)
}

// handleSaved closes the form and syncs, or shows what went wrong.
func (m model) handleSaved(msg savedMsg) (tea.Model, tea.Cmd) {
	f := m.form
	if f == nil {
		return m, nil
	}
	if msg.err != nil {
		f.saving, f.err = false, msg.err
		if errors.Is(msg.err, planner.ErrItemChanged) {
			f.conflict = true
			f.err = errors.New("This was changed while you were editing it. Save again to replace it with your version. It's now: " + f.item.replace(msg))
		}
		return m, f.input.Focus()
	}
	m.saved = &msg
	m.closeForm()
	return m, tea.Batch(m.showMessage(f.item.savedText(), false), m.loadAndSync())
}

// taskForm is for adding a task, or for editing one.
type taskForm struct {
	editing *todotxt.Task // as the user saw it, or nil to add one
}

func newTaskForm(editing *todotxt.Task) *taskForm { return &taskForm{editing} }

func (f *taskForm) isNew() bool { return f.editing == nil }

func (f *taskForm) title() string {
	if f.isNew() {
		return "New task"
	}
	return "Edit task"
}

func (f *taskForm) savedText() string {
	if f.isNew() {
		return "Task added"
	}
	return "Task updated"
}

func (f *taskForm) format() planner.LineFormat { return planner.TaskLine() }

func (f *taskForm) line() string {
	if f.isNew() {
		return ""
	}
	return planner.TaskText(*f.editing)
}

func (f *taskForm) save(line string) tea.Cmd {
	editing := f.editing // as f can change while it's being saved
	return func() tea.Msg {
		set := func(t *todotxt.Task) error { return planner.SetTaskText(t, line) }
		if editing != nil {
			t, err := planner.UpdateTask(*editing, set)
			return savedMsg{task: &t, err: err}
		}
		var t todotxt.Task
		err := set(&t)
		if err == nil {
			if t.CreatedOn.IsZero() {
				t.CreatedOn = planner.Today()
			}
			err = planner.AddTask(t)
		}
		return savedMsg{task: &t, err: err}
	}
}

func (f *taskForm) replace(current savedMsg) string {
	f.editing = current.task
	return planner.TaskText(*current.task)
}

// eventForm is for adding an event, or for editing one along with its repeats.
type eventForm struct {
	editing *calendartxt.Event // as the user saw it, or nil to add one
	date    time.Time          // of a new one
}

func newEventForm(editing *calendartxt.Event) *eventForm { return &eventForm{editing: editing} }

// newEventFormOn starts a new event on a date, which lasts all day until the user
// adds a time.
func newEventFormOn(date time.Time) *eventForm { return &eventForm{date: date} }

func (f *eventForm) isNew() bool { return f.editing == nil }

func (f *eventForm) title() string {
	switch {
	case f.isNew():
		return "New event"
	case f.editing.Repeat != nil:
		return "Edit event and all its repeats"
	}
	return "Edit event"
}

func (f *eventForm) savedText() string {
	if f.isNew() {
		return "Event added"
	}
	return "Event updated"
}

func (f *eventForm) format() planner.LineFormat {
	if f.isNew() {
		return planner.EventLine(calendartxt.Event{})
	}
	return planner.EventLine(*f.editing)
}

func (f *eventForm) line() string {
	if f.isNew() {
		return planner.FormatDate(f.date) + " "
	}
	return planner.EventText(*f.editing)
}

func (f *eventForm) save(line string) tea.Cmd {
	editing := f.editing // as f can change while it's being saved
	return func() tea.Msg {
		set := func(e *calendartxt.Event) error { return planner.SetEventText(e, line) }
		if editing != nil {
			e, err := planner.UpdateEvent(*editing, set)
			return savedMsg{event: &e, err: err}
		}
		var e calendartxt.Event
		err := set(&e)
		if err == nil {
			err = planner.AddEvent(e)
		}
		return savedMsg{event: &e, err: err}
	}
}

func (f *eventForm) replace(current savedMsg) string {
	f.editing = current.event
	return planner.EventText(*current.event)
}
