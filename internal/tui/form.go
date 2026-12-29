package tui

import (
	"errors"
	"log/slog"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/todotxt"
)

const (
	editorPrompt = "::: " // on each of its lines
	// The editor has at least minEditorRows, so that the rest doesn't move while
	// writing, and grows up to maxEditorRows. Short terminals only have one or two.
	minEditorRows = 3
	maxEditorRows = 6
	shortHeight   = 20
)

// form edits an item as its line in the file. It's the editor below the main view.
type form struct {
	item     formItem
	format   planner.LineFormat
	input    lineInput
	original string // what it started with
	conflict bool   // it was changed elsewhere since
	saving   bool
	err      error // from saving

	names  map[string][]planner.NameCount // of projects and contexts, by their prefix
	picker *picker                        // nil unless it's shown
	// closedAt is where the word starts that the user closed the picker of, or -1.
	closedAt int

	styles styles
}

// formItem is what a form is for.
type formItem interface {
	title() string
	// savedText says what was done, once it's saved.
	savedText() string
	// format returns how to write the item, for a line that may be unfinished.
	format(line string) planner.LineFormat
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
	f := &form{item: item, names: names, closedAt: -1, input: newLineInput()}
	f.input.SetValue(item.line())
	f.original = f.input.Value()
	f.updateFormat()
	return f
}

// updateFormat is needed after the line changes, as that can make a new item an event
// instead of a task.
func (f *form) updateFormat() {
	if n, ok := f.item.(*newItem); ok {
		n.isEvent = planner.IsEventLine(f.input.Value())
	}
	f.format = f.item.format(f.input.Value())
}

// resize fits the form in a width, for a terminal with the given height.
func (f *form) resize(width, height int, styles styles) {
	f.styles = styles
	f.input.SetWidth(width - ansi.StringWidth(editorPrompt))
	f.input.Highlight = f.highlight
	f.input.SetMaxHeight(f.rows(height))
}

// rows returns how many lines the editor has for the text.
func (f *form) rows(height int) int {
	low, high := minEditorRows, maxEditorRows
	if height < shortHeight {
		low, high = 1, 2
	}
	return max(low, min(f.input.Height(), high))
}

// highlight returns the colors of a line.
func (f *form) highlight(line string) []lineSpan {
	var spans []lineSpan
	for _, p := range f.format.Parts(line) {
		if style, ok := f.styles.line[p.Kind]; ok {
			spans = append(spans, lineSpan{Start: p.Start, End: p.End, Style: style})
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
	f.updateFormat()
	if edited := f.input.Value() != line; edited || f.input.Position() != cursor {
		f.showPicker(edited)
	}
	return cmd
}

// isDraft reports whether there's something in the form that would be lost by
// starting over.
func (f *form) isDraft() bool { return f.saving || f.conflict || f.input.Value() != f.original }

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

// view returns the lines of the editor, with a hint if it's empty.
func (f *form) view(width, rows int) string {
	dots := f.styles.muted
	if f.input.focused {
		dots = f.styles.label
	}
	prompt := strings.TrimSuffix(strings.Repeat(dots.Render(strings.TrimSpace(editorPrompt))+" \n", rows), "\n")
	text := f.input.View()
	if f.input.Value() == "" {
		text += f.styles.muted.Render("Write a task, or start with a date for an event")
	}
	lines := strings.Split(lipgloss.JoinHorizontal(lipgloss.Top, prompt, text), "\n")
	for i := range lines {
		lines[i] = ansi.Truncate(lines[i], width, "…")
	}
	return strings.Join(lines, "\n")
}

// summary returns what the line says, or what's wrong with it. It's empty if nothing
// is written yet.
func (f *form) summary() (text string, failed bool) {
	switch {
	case f.saving:
		return "Saving…", false
	case f.err != nil:
		return clean(errorText(f.err)), true
	}
	text, err := f.format.Describe(f.input.Value())
	switch {
	case errors.Is(err, planner.ErrEmpty) && f.picker == nil && !f.isDraft():
		return "", false
	case err != nil:
		// It isn't wrong yet if the user is still writing it.
		return clean(errorText(err)), f.picker == nil && !errors.Is(err, planner.ErrEmpty)
	}
	return clean(text), false
}

// viewSummary returns the summary in a few lines, for when there's no sidebar to have
// it. Without one, that's an example of a line.
func (f *form) viewSummary(width, height int) string {
	style := f.styles.muted
	text, failed := f.summary()
	switch {
	case text == "" && !f.input.focused:
		return ""
	case text == "":
		return ansi.Truncate(f.viewExample(), width, "…")
	case failed:
		style = f.styles.alert
	default:
		text = f.item.title() + separated(text)
	}
	return style.Render(wrapLines(text, width, height))
}

// parse returns the item that the line describes, unless it's invalid.
func (f *form) parse() (item savedMsg, ok bool) {
	line := f.input.Value()
	var isEvent bool
	var e calendartxt.Event
	switch item := f.item.(type) {
	case *newItem:
		isEvent = item.isEvent
	case *eventEdit:
		isEvent, e = true, item.event
	}
	if isEvent {
		err := planner.SetEventText(&e, line)
		return savedMsg{event: &e}, err == nil
	}
	var t todotxt.Task
	err := planner.SetTaskText(&t, line)
	return savedMsg{task: &t}, err == nil
}

func errorText(err error) string { return strings.ReplaceAll(err.Error(), "calendartxt: ", "") }

func (f *form) viewExample() string {
	example := newLineInput()
	example.Highlight = f.highlight
	example.SetWidth(len(f.format.Example) + 1) // on one line
	example.SetValue(f.format.Example)
	return f.styles.muted.Render("e.g. ") + example.View()
}

// focusForm goes to the editor, with what's in it.
func (m *model) focusForm() tea.Cmd {
	m.focus = focusEditor
	m.layout()
	return m.form.input.Focus()
}

// leaveForm goes back to the main view. The editor keeps a draft.
func (m *model) leaveForm() {
	m.focus = focusMain
	m.form.input.Blur()
	if !m.form.isDraft() {
		m.form = newForm(&newItem{}, m.itemNames())
	}
	m.layout()
}

// openForm puts an item in the editor, unless there's a draft that would be lost.
func (m *model) openForm(item formItem) tea.Cmd {
	if m.form.isDraft() {
		if !item.isNew() || !m.form.item.isNew() {
			m.notice = "Save or discard this first"
		}
		return m.focusForm()
	}
	m.form = newForm(item, m.itemNames())
	return m.focusForm()
}

func (m *model) newTask() tea.Cmd { return m.openForm(&newItem{}) }

// newEvent asks for an event, on the selected day if that's in the calendar or else
// today. It lasts all day until the user adds a time.
func (m *model) newEvent() tea.Cmd {
	date := m.today
	if m.mode == modeCalendar {
		date = m.day
	}
	return m.openForm(&newItem{start: planner.FormatDate(date) + " "})
}

func (m *model) editSelected() tea.Cmd {
	item, _ := m.selectedItem()
	if item.Task != nil {
		return m.openForm(&taskEdit{*item.Task})
	}
	return m.openForm(&eventEdit{m.calendar[item.Event.Index]})
}

func (m model) handleFormKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	f := m.form
	switch {
	case f.saving:
		return m, nil
	case key.Matches(msg, m.formKeys.Mode):
		m.switchMode()
		return m, nil
	case f.picker != nil && key.Matches(msg, m.formKeys.Close):
		f.closePicker()
		m.layout()
		return m, nil
	case f.picker != nil && key.Matches(msg, m.formKeys.Pick) && f.pick(msg.Code == tea.KeyTab):
		m.layout()
		return m, nil
	case key.Matches(msg, m.formKeys.Switch):
		if f.picker == nil { // or else it's for that
			m.leaveForm()
		}
		return m, nil
	case key.Matches(msg, m.formKeys.Save) && !f.unchanged():
		cmd := f.save()
		m.layout()
		return m, cmd
	case key.Matches(msg, m.formKeys.Save, m.formKeys.Cancel):
		m.form = newForm(&newItem{}, m.itemNames())
		m.leaveForm()
		return m, nil
	}
	cmd := f.update(msg)
	m.layout() // as its height can change
	return m, cmd
}

// updateForm sends the form a message that isn't a key.
func (m model) updateForm(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.form.saving {
		return m, nil
	}
	cmd := m.form.update(msg)
	if _, ok := msg.(tea.PasteMsg); ok {
		m.layout()
	}
	return m, cmd
}

// handleSaved syncs and makes room for another new item, or shows what went wrong.
func (m model) handleSaved(msg savedMsg) (tea.Model, tea.Cmd) {
	f := m.form
	if msg.err != nil {
		slog.Error("Couldn't save: " + msg.err.Error())
		f.saving, f.err = false, msg.err
		if errors.Is(msg.err, planner.ErrItemChanged) {
			f.conflict = true
			f.err = errors.New("This was changed while you were editing it. Save again to replace it with your version. It's now: " + f.item.replace(msg))
		}
		return m, m.focusForm()
	}
	m.saved = &msg
	verb := "Edited"
	if f.item.isNew() {
		verb = "Added"
	}
	logged := f.item.savedText()
	if msg.task != nil {
		logged = planner.TaskLog(verb, *msg.task)
	} else if msg.event != nil {
		logged = planner.EventLog(verb, *msg.event)
	}
	m.form = newForm(&newItem{}, m.itemNames())
	var focus tea.Cmd
	if f.item.isNew() {
		focus = m.focusForm()
	} else {
		m.leaveForm()
	}
	return m, tea.Batch(focus, m.showMessageAs(logged, f.item.savedText(), false), m.loadAndSync())
}

// newItem is a task or an event to add, depending on what the user writes.
type newItem struct {
	start   string // of the line
	isEvent bool
}

func (n *newItem) isNew() bool  { return true }
func (n *newItem) line() string { return n.start }

func (n *newItem) title() string {
	if n.isEvent {
		return "New event"
	}
	return "New task"
}

func (n *newItem) savedText() string {
	if n.isEvent {
		return "Event added"
	}
	return "Task added"
}

func (n *newItem) format(line string) planner.LineFormat { return planner.NewLine(line) }

func (n *newItem) save(line string) tea.Cmd {
	if n.isEvent {
		return func() tea.Msg {
			var e calendartxt.Event
			err := planner.SetEventText(&e, line)
			if err == nil {
				err = planner.AddEvent(e)
			}
			return savedMsg{event: &e, err: err}
		}
	}
	return func() tea.Msg {
		var t todotxt.Task
		err := planner.SetTaskText(&t, line)
		if err == nil {
			if t.CreatedOn.IsZero() {
				t.CreatedOn = planner.Today()
			}
			err = planner.AddTask(t)
		}
		return savedMsg{task: &t, err: err}
	}
}

// replace isn't needed, as nobody else can have changed it.
func (n *newItem) replace(savedMsg) string { return "" }

// taskEdit is for changing a task.
type taskEdit struct {
	task todotxt.Task // as the user saw it
}

func (f *taskEdit) isNew() bool                      { return false }
func (f *taskEdit) title() string                    { return "Edit task" }
func (f *taskEdit) savedText() string                { return "Task updated" }
func (f *taskEdit) format(string) planner.LineFormat { return planner.TaskLine() }
func (f *taskEdit) line() string                     { return planner.TaskText(f.task) }

func (f *taskEdit) save(line string) tea.Cmd {
	seen := f.task // as f can change while it's being saved
	return func() tea.Msg {
		t, err := planner.UpdateTask(seen, func(t *todotxt.Task) error { return planner.SetTaskText(t, line) })
		return savedMsg{task: &t, err: err}
	}
}

func (f *taskEdit) replace(current savedMsg) string {
	f.task = *current.task
	return f.line()
}

// eventEdit is for changing an event along with its repeats.
type eventEdit struct {
	event calendartxt.Event // as the user saw it
}

func (f *eventEdit) isNew() bool { return false }

func (f *eventEdit) title() string {
	if f.event.Repeat != nil {
		return "Edit event and all its repeats"
	}
	return "Edit event"
}

func (f *eventEdit) savedText() string                { return "Event updated" }
func (f *eventEdit) format(string) planner.LineFormat { return planner.EventLine(f.event) }
func (f *eventEdit) line() string                     { return planner.EventText(f.event) }

func (f *eventEdit) save(line string) tea.Cmd {
	seen := f.event // as f can change while it's being saved
	return func() tea.Msg {
		e, err := planner.UpdateEvent(seen, func(e *calendartxt.Event) error { return planner.SetEventText(e, line) })
		return savedMsg{event: &e, err: err}
	}
}

func (f *eventEdit) replace(current savedMsg) string {
	f.event = *current.event
	return f.line()
}
