package planner

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"joelw.dev/planner/todotxt"
)

// ErrEmpty means that something that has to have a value doesn't.
var ErrEmpty = errors.New("can't be empty")

// TaskFields are values for a task's fields, as written by the user. Those that
// are nil are left as they are, and empty ones are removed.
type TaskFields struct {
	Description *string
	Priority    *string // a letter
	Projects    []string
	Contexts    []string
	Due         *string // a date
}

// NewTask returns a task with text in the todo.txt format and with fields. It's
// created today, unless the text has a date. Projects and contexts are added to
// those in the text.
func NewTask(text string, fields TaskFields, today time.Time) (todotxt.Task, error) {
	if strings.TrimSpace(text) == "" {
		return todotxt.Task{}, &FieldError{"text", ErrEmpty}
	}
	t := todotxt.ParseTask(text)
	if t.CreatedOn.IsZero() {
		t.CreatedOn = today
	}
	err := setTaskFields(&t, fields, AddNames)
	return t, err
}

// NewTasks returns a task for each line of text that isn't blank, as [NewTask] does.
// They all get the same fields.
func NewTasks(text string, fields TaskFields, today time.Time) ([]todotxt.Task, error) {
	var tasks []todotxt.Task
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		t, err := NewTask(line, fields, today)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, t)
	}
	return tasks, nil
}

// EditTask changes the fields of a task, which may be partly changed if there is
// an error.
func EditTask(t *todotxt.Task, fields TaskFields) error {
	return setTaskFields(t, fields, ReplaceNames)
}

func setTaskFields(t *todotxt.Task, fields TaskFields, mergeNames func(old, given []string) []string) error {
	if fields.Description != nil {
		if t.Description = strings.Join(strings.Fields(*fields.Description), " "); t.Description == "" {
			return &FieldError{"description", ErrEmpty}
		}
	}
	if fields.Priority != nil {
		t.Priority = todotxt.NoPriority
		if *fields.Priority != "" {
			p, err := ParsePriority(*fields.Priority)
			if err != nil {
				return &FieldError{"priority", err}
			}
			t.Priority = p
		}
	}
	if err := setNames(&t.Projects, &t.Contexts, fields.Projects, fields.Contexts, mergeNames); err != nil {
		return err
	}
	if fields.Due != nil {
		if *fields.Due == "" {
			delete(t.Tags, "due")
			return nil
		}
		date, err := ParseDate(*fields.Due)
		if err != nil {
			return &FieldError{"due", err}
		}
		t.Tags["due"] = FormatDate(date)
	}
	return nil
}

// TaskWords returns a task's text for the user to edit, without what has a field
// of its own in [RewriteTask] and without the ID.
func TaskWords(t todotxt.Task) string {
	_, hasDue := Due(t)
	tags := make(map[string]string)
	for key, value := range t.Tags {
		if key != "id" && !(key == "due" && hasDue) {
			tags[key] = value
		}
	}
	t.Done, t.Priority, t.CreatedOn, t.Tags = false, todotxt.NoPriority, time.Time{}, tags
	return t.Raw()
}

// RewriteTask replaces the text of a task, along with its priority and due date,
// which are removed if they're empty. A due date in the text is only used if due
// is empty. The task is unchanged if there is an error, or if they're all the same
// as before.
func RewriteTask(t *todotxt.Task, text, priority, due string) error {
	text = strings.Join(strings.Fields(text), " ")
	oldPriority, oldDue := "", ""
	if t.Priority != todotxt.NoPriority {
		oldPriority = string(rune(t.Priority))
	}
	if date, ok := Due(*t); ok {
		oldDue = FormatDate(date)
	}
	if text != "" && text == TaskWords(*t) && priority == oldPriority && due == oldDue {
		return nil // it keeps its wording
	}
	if text == "" {
		return &FieldError{"text", ErrEmpty}
	}
	words := todotxt.ParseTask(text)
	if words.Done || words.Priority != todotxt.NoPriority || !words.CreatedOn.IsZero() {
		return &FieldError{"text", errors.New("can't start with a completion mark, priority or date")}
	}
	fields := TaskFields{Priority: &priority}
	if due != "" {
		fields.Due = &due
	}
	if err := EditTask(&words, fields); err != nil {
		return err
	}
	delete(words.Tags, "id")
	if id, exists := t.Tags["id"]; exists {
		words.Tags["id"] = id
	}
	words.Done, words.CompletedOn, words.CreatedOn = t.Done, t.CompletedOn, t.CreatedOn
	*t = words
	return nil
}

// SetTaskText replaces all of a task with text like that of [TaskText], except for
// its ID. Its due date can also be today or tomorrow. The task is unchanged if there
// is an error.
func SetTaskText(t *todotxt.Task, text string) error {
	text = oneLine(text)
	if !slices.ContainsFunc(todotxt.Split(text+" "), func(p todotxt.Part) bool { return !isLeading(p.Kind) }) {
		return ErrEmpty
	}
	parsed := todotxt.ParseTask(text)
	if due, exists := parsed.Tags["due"]; exists {
		date, err := ParseDate(due)
		if err != nil {
			return &FieldError{"due", err}
		}
		parsed.Tags["due"] = FormatDate(date)
	}
	delete(parsed.Tags, "id")
	if id, exists := t.Tags["id"]; exists {
		parsed.Tags["id"] = id
	}
	*t = parsed
	return nil
}

// isLeading reports whether a part of a task comes before its text.
func isLeading(kind todotxt.PartKind) bool {
	switch kind {
	case todotxt.PartDone, todotxt.PartPriority, todotxt.PartCompletedOn, todotxt.PartCreatedOn:
		return true
	}
	return false
}

// oneLine replaces the line breaks in text, such as those of pasted text.
func oneLine(text string) string {
	return strings.TrimSpace(strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(text))
}

// SetDone marks a task as done today, or as not done. It reports whether that
// changed the task.
func SetDone(t *todotxt.Task, done bool, today time.Time) bool {
	if t.Done == done {
		return false
	}
	t.Done, t.CompletedOn = done, time.Time{}
	if done {
		t.CompletedOn = today
	}
	return true
}

// Due returns the date a task is due. It reports false if there isn't a valid
// one.
func Due(t todotxt.Task) (time.Time, bool) {
	date, err := time.Parse(time.DateOnly, t.Tags["due"])
	return date, err == nil
}

// CompareTasks orders tasks by priority and then by due date, with those that
// don't have one last. Completed tasks come after all others, with those that were
// completed last at the top.
func CompareTasks(a, b todotxt.Task) int {
	switch {
	case a.Done && b.Done:
		return b.CompletedOn.Compare(a.CompletedOn)
	case a.Done:
		return 1
	case b.Done:
		return -1
	}
	if a.Priority != b.Priority {
		if a.Priority == todotxt.NoPriority || b.Priority == todotxt.NoPriority {
			return cmp.Compare(b.Priority, a.Priority)
		}
		return cmp.Compare(a.Priority, b.Priority)
	}
	dueA, okA := Due(a)
	dueB, okB := Due(b)
	switch {
	case okA && okB:
		return dueA.Compare(dueB)
	case okA:
		return -1
	case okB:
		return 1
	}
	return 0
}

// ParsePriority parses a letter from A to Z, in either case.
func ParsePriority(s string) (todotxt.Priority, error) {
	if p := strings.ToUpper(s); len(p) == 1 && p[0] >= 'A' && p[0] <= 'Z' {
		return todotxt.Priority(p[0]), nil
	}
	return 0, fmt.Errorf("invalid priority %q, want a letter from A to Z", s)
}
