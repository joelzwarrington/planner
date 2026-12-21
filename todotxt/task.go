// Package todotxt reads and writes the todo.txt format.
//
// See https://github.com/todotxt/todo.txt for the format's rules.
package todotxt

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Priority is a task's priority, from 'A' (highest) to 'Z', or NoPriority.
type Priority byte

// NoPriority is the priority of a task that doesn't have one.
const NoPriority Priority = 0

func (p Priority) valid() bool { return p >= 'A' && p <= 'Z' }

// Task is a single line of a todo.txt file.
//
// Only the calendar date of CompletedOn and CreatedOn is used. Parsed dates
// are midnight UTC, and a zero time means there is no date.
type Task struct {
	Done        bool
	Priority    Priority
	CompletedOn time.Time // ignored unless Done
	CreatedOn   time.Time // not written if Done without a CompletedOn
	Description string    // excludes projects, contexts and tags
	Projects    []string  // without the leading "+"
	Contexts    []string  // without the leading "@"
	Tags        map[string]string

	// raw is the line the task was parsed from. It lets Raw keep projects,
	// contexts and tags where they were written when they haven't changed.
	raw string
}

var newlines = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")

// ParseTask parses a single line. Every line is a valid task: anything that
// isn't a well-formed leading field is part of the task's text.
//
// If a tag key is repeated, Tags holds the first value.
func ParseTask(line string) Task {
	line = newlines.Replace(strings.TrimRight(line, "\r\n"))

	t, text := parseFields(line)
	t.raw = line
	t.parseText(text)
	return t
}

// parseText sets the fields that are held in the text after the leading fields.
func (t *Task) parseText(text string) {
	t.Tags = make(map[string]string)
	var words []string
	for _, word := range strings.Fields(text) {
		if name, ok := strings.CutPrefix(word, "+"); ok && name != "" {
			t.Projects = append(t.Projects, name)
		} else if name, ok := strings.CutPrefix(word, "@"); ok && name != "" {
			t.Contexts = append(t.Contexts, name)
		} else if key, value, ok := parseTag(word); ok {
			if _, exists := t.Tags[key]; !exists {
				t.Tags[key] = value
			}
		} else {
			words = append(words, word)
		}
	}
	t.Description = strings.Join(words, " ")
}

// Parse reads tasks from r, one per line, skipping blank lines. The only
// errors it returns are those from reading r.
func Parse(r io.Reader) ([]Task, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	var tasks []Task
	for line := range strings.Lines(string(data)) {
		if strings.TrimSpace(line) != "" {
			tasks = append(tasks, ParseTask(line))
		}
	}
	return tasks, nil
}

// Raw formats the task as a line of a todo.txt file, without a newline.
//
// A parsed task keeps its original wording. If its projects, contexts or tags
// have changed, only those words are replaced or removed, and new ones are added
// at the end. A changed description is written first. Any other task is written
// as its description, projects, contexts and then tags, sorted by key.
//
// Raw doesn't validate the task; Write does.
func (t Task) Raw() string {
	return t.leading() + t.text()
}

// Write writes tasks to w, one per line. If any task can't be represented in
// the format, it returns an error without writing anything.
func Write(w io.Writer, tasks []Task) error {
	var b strings.Builder
	for i, t := range tasks {
		if err := t.validate(); err != nil {
			return fmt.Errorf("todotxt: task %d: %w", i+1, err)
		}
		b.WriteString(t.Raw())
		b.WriteByte('\n')
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// leading formats the fields that come before the text, each followed by a space.
func (t Task) leading() string {
	var b strings.Builder
	if t.Done {
		b.WriteString("x ")
	}
	if t.Priority.valid() {
		fmt.Fprintf(&b, "(%c) ", t.Priority)
	}
	if t.Done && !t.CompletedOn.IsZero() {
		b.WriteString(t.CompletedOn.Format(time.DateOnly) + " ")
	}
	// A lone date on a completed task is its completion date, so a creation
	// date can't be written without one.
	if !t.CreatedOn.IsZero() && (!t.Done || !t.CompletedOn.IsZero()) {
		b.WriteString(t.CreatedOn.Format(time.DateOnly) + " ")
	}
	return b.String()
}

// text formats everything after the leading fields.
func (t Task) text() string {
	if t.raw != "" {
		orig := ParseTask(t.raw)
		_, text := parseFields(t.raw)
		if t.sameText(orig) {
			return text
		}
		// Fields that can't be read back are left for validate to report.
		text = t.editText(orig, text)
		var got Task
		if got.parseText(text); t.sameText(got) {
			return text
		}
	}
	words := strings.Fields(t.Description)
	for _, name := range t.Projects {
		words = append(words, "+"+name)
	}
	for _, name := range t.Contexts {
		words = append(words, "@"+name)
	}
	for _, key := range slices.Sorted(maps.Keys(t.Tags)) {
		words = append(words, key+":"+t.Tags[key])
	}
	return strings.Join(words, " ")
}

// sameText reports whether t and u have the same description, projects, contexts
// and tags.
func (t Task) sameText(u Task) bool {
	return t.Description == u.Description &&
		slices.Equal(t.Projects, u.Projects) &&
		slices.Equal(t.Contexts, u.Contexts) &&
		maps.Equal(t.Tags, u.Tags)
}

// editText applies the differences between orig and t to text, which orig was
// parsed from, leaving its other words where they are.
func (t Task) editText(orig Task, text string) string {
	var words []string
	newDescription := t.Description != orig.Description
	if newDescription {
		words = strings.Fields(t.Description)
	}
	projects, contexts := t.Projects, t.Contexts
	written := make(map[string]bool) // changed tags
	for _, word := range strings.Fields(text) {
		if name, ok := strings.CutPrefix(word, "+"); ok && name != "" {
			if len(projects) == 0 || projects[0] != name {
				continue
			}
			projects = projects[1:]
		} else if name, ok := strings.CutPrefix(word, "@"); ok && name != "" {
			if len(contexts) == 0 || contexts[0] != name {
				continue
			}
			contexts = contexts[1:]
		} else if key, _, ok := parseTag(word); ok {
			value, exists := t.Tags[key]
			if !exists || written[key] {
				continue
			}
			if value != orig.Tags[key] {
				word = key + ":" + value
				written[key] = true
			}
		} else if newDescription {
			continue
		}
		words = append(words, word)
	}
	for _, name := range projects {
		words = append(words, "+"+name)
	}
	for _, name := range contexts {
		words = append(words, "@"+name)
	}
	for _, key := range slices.Sorted(maps.Keys(t.Tags)) {
		if _, exists := orig.Tags[key]; !exists {
			words = append(words, key+":"+t.Tags[key])
		}
	}
	return strings.Join(words, " ")
}

func (t Task) validate() error {
	if t.Priority != NoPriority && !t.Priority.valid() {
		return fmt.Errorf("invalid priority %q", rune(t.Priority))
	}
	for _, name := range t.Projects {
		if !validName(name) {
			return fmt.Errorf("invalid project %q", name)
		}
	}
	for _, name := range t.Contexts {
		if !validName(name) {
			return fmt.Errorf("invalid context %q", name)
		}
	}
	for key, value := range t.Tags {
		if !validTag(key, value) {
			return fmt.Errorf("invalid tag %q", key+":"+value)
		}
	}

	text := t.text()
	if strings.TrimSpace(text) == "" {
		return errors.New("task is empty")
	}
	// Text such as "x marks the spot" would change the task's leading fields.
	if _, got := parseFields(t.Raw()); got != text {
		return fmt.Errorf("text %q starts like a completion mark, priority or date", text)
	}
	return nil
}

// parseFields parses the leading fields of line and returns the remaining text.
func parseFields(line string) (t Task, text string) {
	text = line
	if rest, ok := cutField(text, "x"); ok {
		t.Done, text = true, rest
	}
	if len(text) >= 3 && text[0] == '(' && Priority(text[1]).valid() {
		if rest, ok := cutField(text, text[:2]+")"); ok {
			t.Priority, text = Priority(text[1]), rest
		}
	}
	if t.Done {
		t.CompletedOn, text = cutDate(text)
		if t.CompletedOn.IsZero() {
			return t, text
		}
	}
	t.CreatedOn, text = cutDate(text)
	return t, text
}

// cutField removes field and the space after it from the start of s. It
// reports false if no text would be left, since a task always has some.
func cutField(s, field string) (rest string, ok bool) {
	rest, ok = strings.CutPrefix(s, field+" ")
	if !ok || strings.TrimSpace(rest) == "" {
		return s, false
	}
	return rest, true
}

// cutDate removes a date from the start of s, returning a zero time if there
// isn't a valid one.
func cutDate(s string) (date time.Time, rest string) {
	field, _, _ := strings.Cut(s, " ")
	date, err := time.Parse(time.DateOnly, field)
	if err != nil {
		return time.Time{}, s
	}
	rest, ok := cutField(s, field)
	if !ok {
		return time.Time{}, s
	}
	return date, rest
}

// parseTag splits a key:value word. URLs aren't tags, and neither are words
// that don't start with a letter, so that times like 10:30 are left as text.
func parseTag(word string) (key, value string, ok bool) {
	key, value, ok = strings.Cut(word, ":")
	first, _ := utf8.DecodeRuneInString(key)
	if !ok || !unicode.IsLetter(first) || value == "" ||
		strings.Contains(value, ":") || strings.HasPrefix(value, "//") {
		return "", "", false
	}
	return key, value, true
}

func validName(name string) bool {
	return name != "" && !strings.ContainsFunc(name, unicode.IsSpace)
}

func validTag(key, value string) bool {
	word := key + ":" + value
	k, _, ok := parseTag(word)
	return ok && k == key && validName(word)
}
