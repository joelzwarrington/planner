package tui

import (
	"errors"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/todotxt"
)

// The fields of a task, in the order they're shown.
const (
	fieldText = iota
	fieldPriority
	fieldDue
	fieldCount
)

var fieldLabels = [fieldCount]string{"Task", "Priority", "Due"}

// taskForm is for adding a task, or for editing one.
type taskForm struct {
	editing *todotxt.Task // as the user saw it, or nil to add one
	inputs  [fieldCount]textinput.Model
	focus   int
	saving  bool
	err     error
}

// newTaskForm returns a form to edit a task, or to add one if it's nil. Its size
// and styles are set by layout.
func newTaskForm(editing *todotxt.Task) *taskForm {
	f := &taskForm{editing: editing}
	for i := range f.inputs {
		f.inputs[i] = textinput.New()
		f.inputs[i].Prompt = ""
	}
	f.inputs[fieldText].Placeholder = "Call Mom +Family @phone"
	f.inputs[fieldPriority].Placeholder = "A–Z"
	f.inputs[fieldDue].Placeholder = "YYYY-MM-DD, today or tomorrow"
	if editing != nil {
		f.inputs[fieldText].SetValue(planner.TaskWords(*editing))
		if editing.Priority != todotxt.NoPriority {
			f.inputs[fieldPriority].SetValue(string(rune(editing.Priority)))
		}
		if due, ok := planner.Due(*editing); ok {
			f.inputs[fieldDue].SetValue(planner.FormatDate(due))
		}
	}
	return f
}

// focusField moves to a field, wrapping around at the ends.
func (f *taskForm) focusField(i int) tea.Cmd {
	f.inputs[f.focus].Blur()
	f.focus = (i + fieldCount) % fieldCount
	return f.inputs[f.focus].Focus()
}

// updateInput sends a message to the focused field.
func (f *taskForm) updateInput(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	f.inputs[f.focus], cmd = f.inputs[f.focus].Update(msg)
	return cmd
}

func (f *taskForm) value(field int) string { return strings.TrimSpace(f.inputs[field].Value()) }

type savedMsg struct {
	task todotxt.Task // or the current one, for planner.ErrTaskChanged
	err  error
}

// save returns a command that saves the task.
func (f *taskForm) save() tea.Cmd {
	text, priority, due := f.value(fieldText), f.value(fieldPriority), f.value(fieldDue)
	if f.editing != nil {
		seen := *f.editing
		return func() tea.Msg {
			t, err := planner.UpdateTask(seen, func(t *todotxt.Task) error {
				return planner.RewriteTask(t, text, priority, due)
			})
			return savedMsg{t, err}
		}
	}
	return func() tea.Msg {
		if text == "" {
			return savedMsg{err: &planner.FieldError{Field: "text", Err: errors.New("can't be empty")}}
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
		return savedMsg{t, err}
	}
}

// openForm shows a form to edit a task, or to add one if it's nil.
func (m *model) openForm(editing *todotxt.Task) tea.Cmd {
	m.form = newTaskForm(editing)
	m.focus = paneTasks
	m.layout()
	return m.form.focusField(fieldText)
}

func (m model) handleFormKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	f := m.form
	switch {
	case key.Matches(msg, m.formKeys.Quit):
		return m, tea.Quit
	case f.saving:
		return m, nil
	case key.Matches(msg, m.formKeys.Save):
		f.saving, f.err = true, nil
		return m, f.save()
	case key.Matches(msg, m.formKeys.Cancel):
		m.form = nil
		m.layout()
		return m, nil
	case key.Matches(msg, m.formKeys.Next):
		return m, f.focusField(f.focus + 1)
	case key.Matches(msg, m.formKeys.Previous):
		return m, f.focusField(f.focus - 1)
	}
	return m, f.updateInput(msg)
}

// handleSaved closes the form and syncs, or shows what went wrong.
func (m model) handleSaved(msg savedMsg) (tea.Model, tea.Cmd) {
	f := m.form
	if f == nil {
		return m, nil
	}
	if msg.err != nil {
		f.saving, f.err = false, msg.err
		if errors.Is(msg.err, planner.ErrTaskChanged) {
			// Saving again replaces this version.
			f.editing = &msg.task
		}
		if fieldErr, ok := errors.AsType[*planner.FieldError](msg.err); ok {
			switch fieldErr.Field {
			case "priority":
				return m, f.focusField(fieldPriority)
			case "due":
				return m, f.focusField(fieldDue)
			}
			return m, f.focusField(fieldText)
		}
		return m, nil
	}
	m.form = nil
	m.saved = &msg.task
	m.layout()
	return m, m.loadAndSync()
}

func (m model) renderForm(width int) string {
	f := m.form
	var rows []string
	for i, input := range f.inputs {
		rows = append(rows, m.styles.label.Width(formLabelWidth).Render(fieldLabels[i])+input.View())
	}
	if f.err != nil {
		text := f.err.Error()
		if errors.Is(f.err, planner.ErrTaskChanged) {
			text = "This task was changed while you were editing it. Save again to replace it with your version. It's now: " + planner.TaskText(*f.editing)
		}
		rows = append(rows, "", m.styles.alert.Width(max(1, width)).Render(clean(text)))
	}
	return lipgloss.JoinVertical(lipgloss.Left, rows...)
}

// formLabelWidth fits the longest label and a gap.
const formLabelWidth = len("Priority") + 2
