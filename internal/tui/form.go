package tui

import (
	"errors"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/todotxt"
)

const (
	formWidth = 72 // at most, including the border, which fits all of the help
	// formHelpHeight is of the keys at the bottom and the empty line above them.
	formHelpHeight = 2
	// rawHeight is how many lines there are for the text and its title.
	rawHeight = 6
	// minFormWidth is what huh needs. If there is less, the form is cut off.
	minFormWidth = 10
)

// form asks for the fields of an item, or for its text in the file, over the panes.
type form struct {
	item   formItem
	huh    *huh.Form
	saving bool
	err    error // from saving or switching

	raw  bool   // whether it asks for the text
	text string // which the user edits
	// shown is the text that the fields already have.
	shown string

	width, height int // of the content between the title and help
	styles        styles
}

// formItem is what a form is for.
type formItem interface {
	title() string
	// savedText says what was done, once it's saved.
	savedText() string
	// groups returns fields with the current values. Each group is shown on its own.
	groups() []*huh.Group
	// file is the name of the file that it's in.
	file() string
	// text returns the line for the file with the current values, without its ID.
	text() (string, error)
	// setText replaces the current values with those of a line.
	setText(line string) error
	// moved is called after the user may have moved to the field with the given key.
	moved(field string)
	// save returns a command that saves the current values, and results in a
	// savedMsg.
	save() tea.Cmd
	// replace makes save replace the current version of the item, after an
	// ErrItemChanged. It returns the text of that version.
	replace(current savedMsg) string
}

// savedMsg has the item that was saved, or the current one for
// planner.ErrItemChanged.
type savedMsg struct {
	task  *todotxt.Task
	event *calendartxt.Event
	err   error
}

// start shows the first group of fields, or the text.
func (f *form) start() tea.Cmd {
	keys := huh.NewDefaultKeyMap()
	keys.Quit.SetEnabled(false) // these are up to handleFormKey
	keys.Select.Filter.SetEnabled(false)
	keys.Input.Next.SetKeys("enter", "tab", "down")
	keys.Input.Prev.SetKeys("shift+tab", "up")
	keys.Text.NewLine.SetKeys() // it's a single line, even if it's wrapped
	keys.Text.Editor.SetEnabled(false)
	groups := []*huh.Group{huh.NewGroup(
		huh.NewText().Title("Line in " + f.item.file()).ExternalEditor(false).Value(&f.text),
	)}
	if !f.raw {
		groups = f.item.groups()
	}
	f.huh = huh.NewForm(groups...).
		WithKeyMap(keys).
		WithShowHelp(false).
		WithShowErrors(false). // view does, as huh doesn't make room for them
		WithTheme(huh.ThemeFunc(func(bool) *huh.Styles { return f.styles.form }))
	cmd := f.huh.Init()
	f.fit()
	return cmd
}

// resize fits the form in a terminal with the given size.
func (f *form) resize(width, height int, styles styles) {
	f.styles = styles
	f.width = min(width, formWidth) - styles.focusedPane.GetHorizontalFrameSize()
	f.height = height - styles.focusedPane.GetVerticalFrameSize() - 1 - formHelpHeight
	if f.huh != nil {
		f.fit()
	}
}

// fit makes room for the error, if there is one.
func (f *form) fit() {
	height := f.height
	if text := f.viewError(); text != "" {
		height -= lipgloss.Height(text) + 1
	}
	if f.raw {
		height = min(height, rawHeight)
	}
	f.huh.WithWidth(max(minFormWidth, f.width)).WithHeight(max(1, height))
	f.huh.Update(nil) // it only draws when updated
}

func (f *form) update(msg tea.Msg) tea.Cmd {
	var focus tea.Cmd
	if _, ok := msg.(tea.KeyPressMsg); ok {
		f.err = nil
		if field := f.huh.GetFocusedField(); field.Error() != nil {
			// Trying to leave an invalid field can take its focus away.
			focus = field.Focus()
		}
	}
	_, cmd := f.huh.Update(msg)
	if !f.raw {
		f.item.moved(f.huh.GetFocusedField().GetKey())
	}
	f.fit()
	return tea.Batch(focus, cmd)
}

func (f *form) save() tea.Cmd {
	f.err = nil
	if f.raw {
		if err := f.item.setText(f.text); err != nil {
			return f.fail(err)
		}
		f.shown = f.text
	} else {
		f.item.moved("")
	}
	f.saving = true
	return f.item.save()
}

// switchRaw switches between the fields and the text, keeping the changes. It
// doesn't if they're invalid, as the other couldn't show them.
func (f *form) switchRaw() tea.Cmd {
	f.err = nil
	if f.raw {
		if f.text != f.shown {
			if err := f.item.setText(f.text); err != nil {
				return f.fail(err)
			}
		}
		f.raw = false
		return f.start()
	}
	f.item.moved("")
	text, err := f.item.text()
	if err != nil {
		return f.fail(err)
	}
	f.raw, f.text, f.shown = true, text, text
	return f.start()
}

// fail shows an error, leaving the cursor where it is if possible.
func (f *form) fail(err error) tea.Cmd {
	f.err = err
	if f.huh.State == huh.StateCompleted {
		return f.start()
	}
	f.fit()
	return nil
}

// view returns the form with the keys that work in it.
func (f *form) view(keys help.KeyMap) string {
	h := help.New()
	h.Styles = f.styles.help
	h.SetWidth(max(1, f.width))
	title := f.styles.title.Render(ansi.Truncate(f.item.title(), max(0, f.width), "…"))
	return f.styles.focusedPane.Width(max(1, f.width) + f.styles.focusedPane.GetHorizontalFrameSize()).
		Render(title + "\n" + f.viewContent() + "\n\n" + h.View(keys))
}

func (f *form) viewContent() string {
	if f.saving {
		return f.styles.muted.Render("Saving…")
	}
	lines := strings.Split(f.huh.View(), "\n")
	for len(lines) > 0 && strings.TrimSpace(ansi.Strip(lines[len(lines)-1])) == "" {
		lines = lines[:len(lines)-1]
	}
	if text := f.viewError(); text != "" {
		lines = append(lines, "", text)
	}
	return strings.Join(lines, "\n")
}

func (f *form) viewError() string {
	err := f.err
	if errs := f.huh.Errors(); err == nil && len(errs) > 0 {
		err = errs[0]
	}
	if err == nil {
		return ""
	}
	return f.styles.alert.Width(max(1, f.width)).Render(clean(strings.ReplaceAll(err.Error(), "calendartxt: ", "")))
}

// openForm shows a form for an item, over the pane that it's in.
func (m *model) openForm(p pane, item formItem) tea.Cmd {
	m.form = &form{item: item}
	m.focus = p
	m.layout()
	return m.form.start()
}

func (m model) handleFormKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.formKeys.Quit):
		return m, tea.Quit
	case m.form.saving:
		return m, nil
	case key.Matches(msg, m.formKeys.Save):
		return m, m.form.save()
	case key.Matches(msg, m.formKeys.Raw):
		cmd := m.form.switchRaw()
		m.layout() // as the keys depend on it
		return m, cmd
	case key.Matches(msg, m.formKeys.Cancel):
		m.form = nil
		m.layout()
		return m, nil
	}
	return m.updateForm(msg)
}

// updateForm sends a message to the form, and saves it after the last field.
func (m model) updateForm(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.form.saving {
		return m, nil
	}
	cmd := m.form.update(msg)
	if m.form.huh.State == huh.StateCompleted {
		return m, m.form.save()
	}
	return m, cmd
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
			f.err = errors.New("This was changed while you were editing it. Save again to replace it with your version. It's now: " + f.item.replace(msg))
		}
		return m, f.start()
	}
	m.form = nil
	m.saved = &msg
	m.layout()
	return m, tea.Batch(m.showMessage(f.item.savedText(), false), m.loadAndSync())
}

// required returns an error if value is empty.
func required(value string) error {
	if strings.TrimSpace(value) == "" {
		return errors.New("can't be empty")
	}
	return nil
}

// fieldError returns what's wrong with a field, without its name.
func fieldError(err error) error {
	if e, ok := errors.AsType[*planner.FieldError](err); ok {
		return e.Err
	}
	return err
}

// optional returns a function that checks values that aren't empty.
func optional(check func(string) error) func(string) error {
	return func(value string) error {
		if value = strings.TrimSpace(value); value == "" {
			return nil
		}
		return fieldError(check(value))
	}
}

// taskForm is for adding a task, or for editing one.
type taskForm struct {
	editing              *todotxt.Task // as the user saw it, or nil to add one
	draft                string        // the text that the fields change, if it was edited
	words, priority, due string
}

func newTaskForm(editing *todotxt.Task) *taskForm {
	f := &taskForm{editing: editing}
	if editing != nil {
		f.fill(*editing)
	}
	return f
}

// fill sets the fields to those of a task.
func (f *taskForm) fill(t todotxt.Task) {
	f.words, f.priority, f.due = planner.TaskWords(t), "", ""
	if t.Priority != todotxt.NoPriority {
		f.priority = string(rune(t.Priority))
	}
	if due, ok := planner.Due(t); ok {
		f.due = planner.FormatDate(due)
	}
}

func (f *taskForm) file() string { return planner.TasksFile }

func (f *taskForm) title() string {
	if f.editing != nil {
		return "Edit task"
	}
	return "New task"
}

func (f *taskForm) savedText() string {
	if f.editing != nil {
		return "Task updated"
	}
	return "Task added"
}

func (f *taskForm) groups() []*huh.Group {
	return []*huh.Group{huh.NewGroup(
		huh.NewInput().Title("Task").Placeholder("Call Mom +Family @phone").Value(&f.words).Validate(required),
		huh.NewInput().Title("Priority").Placeholder("A–Z").Value(&f.priority).
			Validate(optional(func(s string) error { _, err := planner.ParsePriority(s); return err })),
		huh.NewInput().Title("Due").Placeholder("YYYY-MM-DD, today or tomorrow").Value(&f.due).
			Validate(optional(func(s string) error { _, err := planner.ParseDate(s); return err })),
	)}
}

func (f *taskForm) moved(string) {}

func (f *taskForm) text() (string, error) {
	if f.editing == nil && f.draft == "" && strings.TrimSpace(f.words+f.priority+f.due) == "" {
		return "", nil // nothing is written yet
	}
	t, err := f.task()
	return planner.TaskText(t), err
}

func (f *taskForm) setText(line string) error {
	var t todotxt.Task
	if err := planner.SetTaskText(&t, line); err != nil {
		return err
	}
	f.draft = planner.TaskText(t)
	f.fill(t)
	return nil
}

// task returns the task with the current values.
func (f *taskForm) task() (todotxt.Task, error) {
	if f.editing != nil {
		t := *f.editing
		err := f.apply(&t)
		return t, err
	}
	if f.draft != "" {
		var t todotxt.Task
		err := f.apply(&t)
		if t.CreatedOn.IsZero() {
			t.CreatedOn = planner.Today()
		}
		return t, err
	}
	words, priority, due := strings.TrimSpace(f.words), strings.TrimSpace(f.priority), strings.TrimSpace(f.due)
	if err := required(words); err != nil {
		return todotxt.Task{}, &planner.FieldError{Field: "task", Err: err}
	}
	var fields planner.TaskFields
	if priority != "" { // otherwise the text may have one
		fields.Priority = &priority
	}
	if due != "" {
		fields.Due = &due
	}
	return planner.NewTask(words, fields, planner.Today())
}

// apply changes a task to the current values.
func (f *taskForm) apply(t *todotxt.Task) error {
	if f.draft != "" {
		if err := planner.SetTaskText(t, f.draft); err != nil {
			return err
		}
	}
	return planner.RewriteTask(t, f.words, strings.TrimSpace(f.priority), strings.TrimSpace(f.due))
}

func (f *taskForm) save() tea.Cmd {
	current := *f // as f can change while it's being saved
	return func() tea.Msg {
		if current.editing != nil {
			t, err := planner.UpdateTask(*current.editing, current.apply)
			return savedMsg{task: &t, err: err}
		}
		t, err := current.task()
		if err == nil {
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
	draft   string             // the text that the fields change, if it was edited
	input   planner.EventInput
	repeat  string // an option, whose value is for input.Every unless it's customRule
	custom  string

	end *huh.Input
	// start is what the end was last moved for.
	start string
}

// customRule is the option to write a rule.
const customRule = "custom"

func newEventForm(editing *calendartxt.Event) *eventForm {
	f := &eventForm{editing: editing}
	if editing != nil {
		f.fill(*editing)
	}
	return f
}

// fill sets the fields to those of an event.
func (f *eventForm) fill(e calendartxt.Event) {
	f.input = planner.InputOf(e)
	f.repeat, f.custom, f.start = f.input.Every, "", f.input.Start
}

func (f *eventForm) file() string { return planner.EventsFile }

// on starts a new event on a date, as an all-day event until the user adds a time.
func (f *eventForm) on(date time.Time) *eventForm {
	f.input.Start = planner.FormatDate(date)
	f.start = f.input.Start
	return f
}

func (f *eventForm) title() string {
	switch {
	case f.editing == nil:
		return "New event"
	case f.editing.Repeat != nil:
		return "Edit event and all its repeats"
	}
	return "Edit event"
}

func (f *eventForm) savedText() string {
	if f.editing != nil {
		return "Event updated"
	}
	return "Event added"
}

func (f *eventForm) groups() []*huh.Group {
	var repeats []huh.Option[string]
	for _, c := range planner.RepeatChoices {
		repeats = append(repeats, huh.NewOption(c.Name, c.Every))
	}
	base := f.base()
	if base != nil {
		// The second is different if the event was changed elsewhere.
		for _, rule := range []string{planner.InputOf(*base).Every, f.repeat} {
			known := rule == customRule || slices.ContainsFunc(repeats, func(o huh.Option[string]) bool { return o.Value == rule })
			if !known {
				repeats = append(repeats, huh.NewOption("Every "+clean(rule), rule))
			}
		}
	}
	repeats = append(repeats, huh.NewOption("Something else", customRule))

	f.end = huh.NewInput().Key("end").Title("Ends").Placeholder("HH:MM or a date, if it has an end").
		Value(&f.input.End).Validate(func(string) error { return f.check(planner.EventInput{Start: f.input.Start, End: f.input.End}) })
	when := huh.NewGroup(
		huh.NewInput().Key("start").Title("Starts").Placeholder("YYYY-MM-DD HH:MM, or a date for all day").
			Value(&f.input.Start).Validate(func(s string) error {
			if err := required(s); err != nil {
				return err
			}
			return f.check(planner.EventInput{Start: s})
		}),
		f.end,
	)
	if base != nil && base.TimeZone != "" {
		zone := "Times are in " + base.TimeZone
		if end := base.EndTimeZone; end != "" {
			zone = "Starts in " + base.TimeZone + " time, ends in " + end + " time"
		}
		when.Description(clean(zone) + "\n")
	}
	groups := []*huh.Group{
		huh.NewGroup(
			huh.NewInput().Title("Event").Placeholder("Team sync +Launch @office").Value(&f.input.Text).Validate(required),
			huh.NewInput().Title("Location").Placeholder("Optional").Value(&f.input.Location),
		),
		when,
	}
	if base != nil && !base.Replaces.IsZero() {
		return groups // it's a single occurrence of another event
	}
	return append(groups,
		huh.NewGroup(huh.NewSelect[string]().Title("Repeats").Options(repeats...).Value(&f.repeat)),
		huh.NewGroup(huh.NewInput().Title("Repeats every").Placeholder("3days, 2months or mon,wed").Value(&f.custom).
			Validate(func(s string) error {
				if err := required(s); err != nil {
					return err
				}
				return f.check(planner.EventInput{Start: f.input.Start, Every: strings.TrimSpace(s)})
			}),
		).WithHideFunc(func() bool { return f.repeat != customRule }),
		huh.NewGroup(huh.NewInput().Title("Repeats until").Placeholder("YYYY-MM-DD, or empty for no end").Value(&f.input.Until).
			Validate(optional(func(s string) error {
				return f.check(planner.EventInput{Start: f.input.Start, Every: "day", Until: s})
			})),
		).WithHideFunc(func() bool { return f.repeat == "" }),
	)
}

// check returns what's wrong with some of the fields.
func (f *eventForm) check(in planner.EventInput) error {
	in.Text = "event"
	in.Start, in.End = strings.TrimSpace(in.Start), strings.TrimSpace(in.End)
	_, err := in.New()
	return fieldError(err)
}

// moved keeps the duration when the start has changed, where the user can see it.
func (f *eventForm) moved(field string) {
	start := strings.TrimSpace(f.input.Start)
	if field == "start" || start == f.start {
		return
	}
	end, ok := planner.MoveEnd(f.start, strings.TrimSpace(f.input.End), start)
	if ok {
		f.input.End = end
		f.end.Value(&f.input.End)
	}
	if ok || f.start == "" {
		f.start = start
	}
}

func (f *eventForm) text() (string, error) {
	in, err := f.values()
	if err != nil {
		return "", err
	}
	if f.editing == nil && f.draft == "" && in == (planner.EventInput{Start: in.Start}) {
		if in.Start != "" {
			in.Start += " " // the rest is yet to be written
		}
		return in.Start, nil
	}
	e, err := f.event(in)
	return planner.EventText(e), err
}

func (f *eventForm) setText(line string) error {
	var e calendartxt.Event
	if f.editing != nil {
		e = *f.editing
	}
	if err := planner.SetEventText(&e, line); err != nil {
		return err
	}
	f.draft = planner.EventText(e)
	f.fill(e)
	return nil
}

// base returns the event that the fields change, or nil if it's a new one.
func (f *eventForm) base() *calendartxt.Event {
	if f.draft == "" {
		return f.editing
	}
	var e calendartxt.Event
	if f.editing != nil {
		e = *f.editing
	}
	if err := planner.SetEventText(&e, f.draft); err != nil {
		return f.editing
	}
	return &e
}

// values returns the fields as they're saved.
func (f *eventForm) values() (planner.EventInput, error) {
	in := f.input
	for _, value := range []*string{&in.Text, &in.Start, &in.End, &in.Location, &in.Until} {
		*value = strings.TrimSpace(*value)
	}
	if in.Every = f.repeat; f.repeat == customRule {
		if in.Every = strings.TrimSpace(f.custom); in.Every == "" {
			return in, errors.New("say how often it repeats")
		}
	}
	if in.Every == "" {
		in.Until = "" // it isn't shown
	}
	return in, nil
}

// event returns the event with the given values.
func (f *eventForm) event(in planner.EventInput) (calendartxt.Event, error) {
	if base := f.base(); base != nil {
		e := *base
		err := planner.RewriteEvent(&e, in)
		return e, err
	}
	if err := required(in.Start); err != nil {
		return calendartxt.Event{}, &planner.FieldError{Field: "start", Err: err}
	}
	return in.New()
}

func (f *eventForm) save() tea.Cmd {
	in, err := f.values()
	current := *f // as f can change while it's being saved
	return func() tea.Msg {
		if err != nil {
			return savedMsg{err: err}
		}
		if current.editing != nil {
			e, err := planner.UpdateEvent(*current.editing, func(e *calendartxt.Event) error {
				if current.draft != "" {
					if err := planner.SetEventText(e, current.draft); err != nil {
						return err
					}
				}
				return planner.RewriteEvent(e, in)
			})
			return savedMsg{event: &e, err: err}
		}
		e, err := current.event(in)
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
