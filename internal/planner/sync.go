package planner

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/ics"
	"joelw.dev/planner/syncer"
	"joelw.dev/planner/todotxt"
)

// The kinds of item that are synced.
const (
	KindTasks  = "tasks"
	KindEvents = "events"
)

// ErrFileChanged means that a file was changed by something else while it was
// being synced. It's safe to sync again.
var ErrFileChanged = errors.New("changed while syncing, sync again")

// kind is how to sync the lines of a file. An item is one line or, for a
// repeating event, also those of the events that replace its occurrences.
type kind[T any] struct {
	file  string
	parse func(io.Reader) ([]T, error)
	write func(io.Writer, []T) error
	raw   func(T) string
	text  func(T) string // raw without the ID
	id    func(T) string
	setID func(*T, string)
	// replaces reports whether a line belongs to another with the same ID.
	replaces func(T) bool
	// occurrence identifies a line among those with the same ID.
	occurrence func(T) string
	// ids returns the preferred IDs for items without one.
	ids func([]T) []string
}

var taskKind = kind[todotxt.Task]{
	file:       TasksFile,
	parse:      todotxt.Parse,
	write:      todotxt.Write,
	raw:        todotxt.Task.Raw,
	text:       TaskText,
	id:         func(t todotxt.Task) string { return t.Tags["id"] },
	setID:      func(t *todotxt.Task, id string) { t.Tags["id"] = id },
	replaces:   func(todotxt.Task) bool { return false },
	occurrence: func(todotxt.Task) string { return "" },
	ids:        func(tasks []todotxt.Task) []string { return make([]string, len(tasks)) },
}

var eventKind = kind[calendartxt.Event]{
	file:       EventsFile,
	parse:      func(r io.Reader) ([]calendartxt.Event, error) { return calendartxt.Parse(r, time.Local) },
	write:      calendartxt.Write,
	raw:        calendartxt.Event.Raw,
	text:       EventText,
	id:         func(e calendartxt.Event) string { return e.ID },
	setID:      func(e *calendartxt.Event, id string) { e.ID = id },
	replaces:   func(e calendartxt.Event) bool { return !e.Replaces.IsZero() },
	occurrence: func(e calendartxt.Event) string { return FormatDate(e.Replaces) },
	// Events keep the UID they already have in exported calendars.
	ids: ics.UIDs,
}

// CheckItem returns an error if text isn't valid for an item with the given kind
// and ID.
func CheckItem(kind, id, text string) error {
	switch kind {
	case KindTasks:
		return taskKind.check(id, text)
	case KindEvents:
		return eventKind.check(id, text)
	}
	return fmt.Errorf("unknown kind %q", kind)
}

func (k kind[T]) check(id, text string) error {
	lines, err := k.parse(strings.NewReader(text))
	if err != nil {
		return err
	}
	main := 0
	for _, line := range lines {
		if k.id(line) != id {
			return fmt.Errorf("the text doesn't have the ID %q", id)
		}
		if !k.replaces(line) {
			main++
		}
	}
	if len(lines) == 0 || main > 1 {
		return errors.New("the text must be a single item")
	}
	return k.write(io.Discard, lines)
}

// SyncTasks syncs TasksFile. Tasks without an ID are given one.
//
// The returned state must be saved for the next sync, even if there is also an
// error. In a dry run, nothing is changed.
func SyncTasks(ctx context.Context, p syncer.Provider, state syncer.State, dryRun bool) (syncer.State, []syncer.Change, error) {
	return taskKind.sync(ctx, p, state, dryRun)
}

// SyncEvents is like [SyncTasks], for EventsFile.
func SyncEvents(ctx context.Context, p syncer.Provider, state syncer.State, dryRun bool) (syncer.State, []syncer.Change, error) {
	return eventKind.sync(ctx, p, state, dryRun)
}

func (k kind[T]) sync(ctx context.Context, p syncer.Provider, state syncer.State, dryRun bool) (syncer.State, []syncer.Change, error) {
	var content []byte
	lines, err := load(k.file, func(r io.Reader) ([]T, error) {
		var err error
		if content, err = io.ReadAll(r); err != nil {
			return nil, err
		}
		return k.parse(bytes.NewReader(content))
	})
	if err != nil {
		return state, nil, err
	}

	// The IDs have to be saved before the items are sent. Otherwise, items would
	// be sent again with other IDs if this is interrupted.
	if k.assignIDs(lines, state.Items) && !dryRun {
		if content, err = k.replace(content, lines); err != nil {
			return state, nil, err
		}
	}

	result, syncErr := syncer.Sync(ctx, p, k.items(lines), state, syncer.Options{Copy: k.copy, DryRun: dryRun})
	if dryRun {
		return state, result.Changes, syncErr
	}
	merged, changed, err := k.apply(lines, result.Items)
	if err != nil {
		return state, nil, errors.Join(err, syncErr)
	}
	if changed {
		if _, err := k.replace(content, merged); err != nil {
			return state, nil, errors.Join(err, syncErr)
		}
	}
	return result.State, result.Changes, syncErr
}

// replace saves lines if the file still has the old content, and returns the new
// content.
func (k kind[T]) replace(old []byte, lines []T) ([]byte, error) {
	var b bytes.Buffer
	if err := k.write(&b, lines); err != nil {
		return nil, err
	}
	filesMu.Lock()
	defer filesMu.Unlock()
	now, err := os.ReadFile(k.file)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(now, old) {
		return nil, fmt.Errorf("%s %w", k.file, ErrFileChanged)
	}
	return b.Bytes(), save(k.file, lines, k.write)
}

// assignIDs gives an ID to the lines that need one, and reports whether there
// were any. That includes lines that were copied along with their ID.
func (k kind[T]) assignIDs(lines []T, synced map[string]syncer.Item) bool {
	used := make(map[string]bool)
	for id := range synced {
		used[id] = true
	}
	main := make(map[string]bool) // IDs of lines that don't replace another
	var missing []int
	for i, line := range lines {
		id := k.id(line)
		if id == "" || main[id] && !k.replaces(line) {
			missing = append(missing, i)
			continue
		}
		used[id] = true
		if !k.replaces(line) {
			main[id] = true
		}
	}
	if len(missing) == 0 {
		return false
	}
	preferred := k.ids(lines)
	for _, i := range missing {
		id := preferred[i]
		if id == "" || used[id] {
			id = newID(k.raw(lines[i]), func(id string) bool { return used[id] })
		}
		used[id] = true
		k.setID(&lines[i], id)
	}
	return true
}

// newID returns an ID made from text that isn't taken. The same text gets the
// same ID, so that copies of a file can be synced without duplicating its items.
func newID(text string, taken func(id string) bool) string {
	for n := 0; ; n++ {
		sum := sha256.Sum256(fmt.Appendf(nil, "%s\n%d", text, n))
		if id := fmt.Sprintf("%x", sum[:8]); !taken(id) {
			return id
		}
	}
}

// items groups lines by their ID.
func (k kind[T]) items(lines []T) []syncer.Item {
	var items []syncer.Item
	index := make(map[string]int)
	for _, line := range lines {
		id, raw := k.id(line), k.raw(line)
		if i, exists := index[id]; exists {
			items[i].Text += "\n" + raw
			continue
		}
		index[id] = len(items)
		items = append(items, syncer.Item{ID: id, Text: raw})
	}
	return items
}

// copy returns item with another ID.
func (k kind[T]) copy(item syncer.Item, taken func(id string) bool) (syncer.Item, error) {
	lines, err := k.parse(strings.NewReader(item.Text))
	if err != nil {
		return syncer.Item{}, err
	}
	id := newID(item.Text, taken)
	for i := range lines {
		k.setID(&lines[i], id)
	}
	return k.items(lines)[0], nil
}

// apply returns lines with the changes needed to have items, and whether there
// were any. Lines that stay the same aren't moved.
func (k kind[T]) apply(lines []T, items []syncer.Item) (merged []T, changed bool, err error) {
	old := make(map[string]string)
	for _, item := range k.items(lines) {
		old[item.ID] = item.Text
	}
	replaced := make(map[string][]T) // new lines by ID
	kept := make(map[string]bool)
	var added []T
	for _, item := range items {
		text, exists := old[item.ID]
		if exists && text == item.Text {
			kept[item.ID] = true
			continue
		}
		// The service may be wrong about what's valid, and an invalid line would
		// make the file unreadable.
		if err := k.check(item.ID, item.Text); err != nil {
			return nil, false, fmt.Errorf("received invalid item %q: %w", item.Text, err)
		}
		parsed, err := k.parse(strings.NewReader(item.Text))
		if err != nil {
			return nil, false, err
		}
		if exists {
			replaced[item.ID] = parsed
		} else {
			added = append(added, parsed...)
		}
	}
	for _, line := range lines {
		id := k.id(line)
		if kept[id] {
			merged = append(merged, line)
			continue
		}
		changed = true
		merged = append(merged, replaced[id]...)
		delete(replaced, id)
	}
	return append(merged, added...), changed || len(added) > 0, nil
}

// TaskText formats a task for display, without its ID.
func TaskText(t todotxt.Task) string {
	if _, exists := t.Tags["id"]; !exists {
		return t.Raw()
	}
	tags := make(map[string]string)
	for key, value := range t.Tags {
		if key != "id" {
			tags[key] = value
		}
	}
	t.Tags = tags
	return t.Raw()
}

// EventText formats an event for display, without its ID.
func EventText(e calendartxt.Event) string {
	e.ID = ""
	return e.Raw()
}

// ItemText formats a synced item for display, on one line and without its ID.
func ItemText(kind, text string) string {
	first, _, _ := strings.Cut(text, "\n")
	switch kind {
	case KindTasks:
		return TaskText(todotxt.ParseTask(first))
	case KindEvents:
		if e, err := calendartxt.ParseEvent(first, time.Local); err == nil {
			return EventText(e)
		}
	}
	return first
}
