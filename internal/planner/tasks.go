package planner

import (
	"cmp"
	"errors"
	"fmt"
	"strings"
	"time"

	"joelw.dev/planner/todotxt"
)

var errEmpty = errors.New("can't be empty")

var (
	// ErrTaskChanged means that a task isn't as the user saw it.
	ErrTaskChanged = errors.New("the task was changed elsewhere")
	// ErrTaskGone means that a task isn't in TasksFile anymore.
	ErrTaskGone = errors.New("the task is no longer in " + TasksFile)
)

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
	t := todotxt.ParseTask(text)
	if t.CreatedOn.IsZero() {
		t.CreatedOn = today
	}
	err := setTaskFields(&t, fields, AddNames)
	return t, err
}

// EditTask changes the fields of a task, which may be partly changed if there is
// an error.
func EditTask(t *todotxt.Task, fields TaskFields) error {
	return setTaskFields(t, fields, ReplaceNames)
}

func setTaskFields(t *todotxt.Task, fields TaskFields, mergeNames func(old, given []string) []string) error {
	if fields.Description != nil {
		if t.Description = strings.Join(strings.Fields(*fields.Description), " "); t.Description == "" {
			return &FieldError{"description", errEmpty}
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
// is empty. The task is unchanged if there is an error.
func RewriteTask(t *todotxt.Task, text, priority, due string) error {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return &FieldError{"text", errEmpty}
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

// AddTask adds a task to TasksFile.
func AddTask(t todotxt.Task) error {
	filesMu.Lock()
	defer filesMu.Unlock()
	tasks, err := LoadTasks()
	if err != nil {
		return err
	}
	return SaveTasks(append(tasks, t))
}

// UpdateTask changes a task in TasksFile, given how the user saw it, and returns
// the new one. If it has changed since, it returns the current one along with
// ErrTaskChanged.
func UpdateTask(seen todotxt.Task, update func(*todotxt.Task) error) (todotxt.Task, error) {
	filesMu.Lock()
	defer filesMu.Unlock()
	tasks, err := LoadTasks()
	if err != nil {
		return todotxt.Task{}, err
	}
	i := FindTask(tasks, seen)
	if i < 0 {
		return todotxt.Task{}, ErrTaskGone
	}
	if comparableText(tasks[i]) != comparableText(seen) {
		return tasks[i], ErrTaskChanged
	}
	if err := update(&tasks[i]); err != nil {
		return todotxt.Task{}, err
	}
	return tasks[i], SaveTasks(tasks)
}

// FindTask returns the index of a task that was loaded earlier, or -1. It may have
// been given an ID since. If it already had one, its text may have changed.
func FindTask(tasks []todotxt.Task, seen todotxt.Task) int {
	id, text := seen.Tags["id"], comparableText(seen)
	changed := -1
	for i, t := range tasks {
		sameID := t.Tags["id"] == id
		if (sameID || id == "") && comparableText(t) == text {
			return i
		}
		if sameID && id != "" && changed < 0 {
			changed = i
		}
	}
	return changed
}

// comparableText returns a task's text without what changes when it's given an ID.
func comparableText(t todotxt.Task) string {
	return strings.Join(strings.Fields(TaskText(t)), " ")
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
// don't have one last.
func CompareTasks(a, b todotxt.Task) int {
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
