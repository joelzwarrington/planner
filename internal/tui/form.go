package tui

import (
	"errors"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/todotxt"
)

// form asks for the fields of an item, in place of the pane that it's in.
type form struct {
	item   formItem
	pane   pane
	huh    *huh.Form
	saving bool
	err    error // from saving

	width, height int
	styles        styles
}

// formItem is what a form is for.
type formItem interface {
	title() string
	// savedText says what was done, once it's saved.
	savedText() string
	// groups returns fields with the current values. Each group is shown on its own.
	groups() []*huh.Group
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

// start shows the first group of fields.
func (f *form) start() tea.Cmd {
	keys := huh.NewDefaultKeyMap()
	keys.Quit.SetEnabled(false) // these are up to handleFormKey
	keys.Select.Filter.SetEnabled(false)
	keys.Input.Next.SetKeys("enter", "tab", "down")
	keys.Input.Prev.SetKeys("shift+tab", "up")
	f.huh = huh.NewForm(f.item.groups()...).
		WithKeyMap(keys).
		WithShowHelp(false).
		WithShowErrors(false). // view does, as huh doesn't make room for them
		WithTheme(huh.ThemeFunc(func(bool) *huh.Styles { return f.styles.form }))
	cmd := f.huh.Init()
	f.fit()
	return cmd
}

func (f *form) resize(width, height int, styles styles) {
	f.width, f.height, f.styles = width, height, styles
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
	f.huh.WithWidth(max(minFormWidth, f.width)).WithHeight(max(1, height))
	f.huh.Update(nil) // it only draws when updated
}

// minFormWidth is what huh needs. If there is less, the form is cut off.
const minFormWidth = 10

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
	f.item.moved(f.huh.GetFocusedField().GetKey())
	f.fit()
	return tea.Batch(focus, cmd)
}

func (f *form) save() tea.Cmd {
	f.saving, f.err = true, nil
	f.item.moved("")
	return f.item.save()
}

func (f *form) view() string {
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

// openForm shows a form for an item.
func (m *model) openForm(p pane, item formItem) tea.Cmd {
	m.form = &form{item: item, pane: p}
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
	editing             *todotxt.Task // as the user saw it, or nil to add one
	text, priority, due string
}

func newTaskForm(editing *todotxt.Task) *taskForm {
	f := &taskForm{editing: editing}
	if editing != nil {
		f.text = planner.TaskWords(*editing)
		if editing.Priority != todotxt.NoPriority {
			f.priority = string(rune(editing.Priority))
		}
		if due, ok := planner.Due(*editing); ok {
			f.due = planner.FormatDate(due)
		}
	}
	return f
}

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
		huh.NewInput().Title("Task").Placeholder("Call Mom +Family @phone").Value(&f.text).Validate(required),
		huh.NewInput().Title("Priority").Placeholder("A–Z").Value(&f.priority).
			Validate(optional(func(s string) error { _, err := planner.ParsePriority(s); return err })),
		huh.NewInput().Title("Due").Placeholder("YYYY-MM-DD, today or tomorrow").Value(&f.due).
			Validate(optional(func(s string) error { _, err := planner.ParseDate(s); return err })),
	)}
}

func (f *taskForm) moved(string) {}

func (f *taskForm) save() tea.Cmd {
	text, priority, due := strings.TrimSpace(f.text), strings.TrimSpace(f.priority), strings.TrimSpace(f.due)
	if f.editing != nil {
		seen := *f.editing
		return func() tea.Msg {
			t, err := planner.UpdateTask(seen, func(t *todotxt.Task) error {
				return planner.RewriteTask(t, text, priority, due)
			})
			return savedMsg{task: &t, err: err}
		}
	}
	return func() tea.Msg {
		if err := required(text); err != nil {
			return savedMsg{err: &planner.FieldError{Field: "task", Err: err}}
		}
		fields := planner.TaskFields{Priority: &priority}
		if priority == "" {
			fields.Priority = nil // the text may have one
		}
		if due != "" {
			fields.Due = &due
		}
		t, err := planner.NewTask(text, fields, planner.Today())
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
		f.input = planner.InputOf(*editing)
		f.repeat, f.start = f.input.Every, f.input.Start
	}
	return f
}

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
	if f.editing != nil {
		// The second is different if the event was changed elsewhere.
		for _, rule := range []string{planner.InputOf(*f.editing).Every, f.repeat} {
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
	if f.editing != nil && f.editing.TimeZone != "" {
		zone := "Times are in " + f.editing.TimeZone
		if end := f.editing.EndTimeZone; end != "" {
			zone = "Starts in " + f.editing.TimeZone + " time, ends in " + end + " time"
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
	if f.editing != nil && !f.editing.Replaces.IsZero() {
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

func (f *eventForm) save() tea.Cmd {
	in := f.input
	for _, value := range []*string{&in.Text, &in.Start, &in.End, &in.Location, &in.Until} {
		*value = strings.TrimSpace(*value)
	}
	if in.Every = f.repeat; f.repeat == customRule {
		in.Every = strings.TrimSpace(f.custom)
	}
	if in.Every == "" {
		in.Until = "" // it isn't shown
	}
	missingRule := in.Every == "" && f.repeat == customRule
	var seen *calendartxt.Event
	if f.editing != nil {
		seen = new(*f.editing)
	}
	return func() tea.Msg {
		if missingRule {
			return savedMsg{err: errors.New("say how often it repeats")}
		}
		if seen != nil {
			e, err := planner.UpdateEvent(*seen, func(e *calendartxt.Event) error { return planner.RewriteEvent(e, in) })
			return savedMsg{event: &e, err: err}
		}
		if err := required(in.Start); err != nil {
			return savedMsg{err: &planner.FieldError{Field: "start", Err: err}}
		}
		e, err := in.New()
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
