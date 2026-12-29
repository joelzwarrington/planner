package planner

import (
	"errors"
	"slices"
	"strings"
	"time"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/todotxt"
)

var (
	// ErrItemChanged means that a task or event isn't as the user saw it.
	ErrItemChanged = errors.New("it was changed elsewhere")
	// ErrItemGone means that a task or event isn't in its file anymore.
	ErrItemGone = errors.New("it's no longer in the file")
)

// AddTask adds a task to TasksFile.
func AddTask(t todotxt.Task) error { return taskKind.add(t) }

// AddEvent adds an event to EventsFile.
func AddEvent(e calendartxt.Event) error { return eventKind.add(e) }

// UpdateTask changes a task in TasksFile, given how the user saw it, and returns
// the new one. If it has changed since, it returns the current one along with
// ErrItemChanged.
func UpdateTask(seen todotxt.Task, update func(*todotxt.Task) error) (todotxt.Task, error) {
	return taskKind.update(seen, update)
}

// UpdateEvent is like [UpdateTask], for EventsFile.
func UpdateEvent(seen calendartxt.Event, update func(*calendartxt.Event) error) (calendartxt.Event, error) {
	return eventKind.update(seen, update)
}

// DeleteTask removes a task from TasksFile, given how the user saw it. If it has
// changed since, it's kept and the error is ErrItemChanged.
func DeleteTask(seen todotxt.Task) error {
	_, err := taskKind.change(seen, func(tasks []todotxt.Task, i int) ([]todotxt.Task, error) {
		return Remove(tasks, []int{i}), nil
	})
	return err
}

// DeleteEvent is like [DeleteTask], for EventsFile. See [RemoveEvent].
func DeleteEvent(seen calendartxt.Event) error {
	_, err := eventKind.change(seen, func(events []calendartxt.Event, i int) ([]calendartxt.Event, error) {
		return RemoveEvent(events, i), nil
	})
	return err
}

// RemoveEvent returns the events without the one at index i and all of its repeats.
// If it replaces an occurrence of another event, that one skips it.
func RemoveEvent(events []calendartxt.Event, i int) []calendartxt.Event {
	// Otherwise the occurrence would be back on its original date.
	if e := events[i]; e.ID != "" && !e.Replaces.IsZero() {
		for j := range events {
			series := &events[j]
			if series.ID == e.ID && series.Replaces.IsZero() && !slices.ContainsFunc(series.Except, func(d time.Time) bool { return d.Equal(e.Replaces) }) {
				series.Except = append(series.Except, e.Replaces)
			}
		}
	}
	return Remove(events, WithReplacements(events, []int{i}))
}

// FindTask returns the index of a task that was loaded earlier, or -1. It may have
// been given an ID since. If it already had one, its text may have changed.
func FindTask(tasks []todotxt.Task, seen todotxt.Task) int { return taskKind.find(tasks, seen) }

// FindEvent is like [FindTask], for events.
func FindEvent(events []calendartxt.Event, seen calendartxt.Event) int {
	return eventKind.find(events, seen)
}

func (k kind[T]) add(line T) error {
	filesMu.Lock()
	defer filesMu.Unlock()
	lines, err := load(k.file, k.parse)
	if err != nil {
		return err
	}
	return save(k.file, append(lines, line), k.write)
}

func (k kind[T]) update(seen T, update func(*T) error) (T, error) {
	var updated T
	current, err := k.change(seen, func(lines []T, i int) ([]T, error) {
		err := update(&lines[i])
		updated = lines[i]
		return lines, err
	})
	if err != nil {
		return current, err
	}
	return updated, nil
}

// change saves the lines that change returns, given all of them and the index of
// the one that the user saw. If that has changed since, it returns the current one
// along with ErrItemChanged.
func (k kind[T]) change(seen T, change func(lines []T, i int) ([]T, error)) (T, error) {
	filesMu.Lock()
	defer filesMu.Unlock()
	var none T
	lines, err := load(k.file, k.parse)
	if err != nil {
		return none, err
	}
	i := k.find(lines, seen)
	if i < 0 {
		return none, ErrItemGone
	}
	if k.comparableText(lines[i]) != k.comparableText(seen) {
		return lines[i], ErrItemChanged
	}
	if lines, err = change(lines, i); err != nil {
		return none, err
	}
	return none, save(k.file, lines, k.write)
}

func (k kind[T]) find(lines []T, seen T) int {
	id, text := k.id(seen), k.comparableText(seen)
	changed := -1
	for i, line := range lines {
		sameID := k.id(line) == id
		if (sameID || id == "") && k.comparableText(line) == text {
			return i
		}
		if sameID && id != "" && k.occurrence(line) == k.occurrence(seen) && changed < 0 {
			changed = i
		}
	}
	return changed
}

// comparableText returns the text of a line without what changes when it's given
// an ID.
func (k kind[T]) comparableText(line T) string {
	return strings.Join(strings.Fields(k.text(line)), " ")
}
