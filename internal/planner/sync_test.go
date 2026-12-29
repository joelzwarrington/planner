package planner

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"

	"joelw.dev/planner/internal/syncer"
	"joelw.dev/planner/todotxt"
)

// fake is a provider with changes to return, that accepts everything.
type fake struct {
	changes syncer.Changes
	put     func(syncer.Item)
}

func (f *fake) Changes(context.Context, string) (syncer.Changes, error) {
	changes := f.changes
	f.changes = syncer.Changes{Cursor: "c"}
	return changes, nil
}

func (f *fake) Put(_ context.Context, item syncer.Item) (syncer.Item, error) {
	if f.put != nil {
		f.put(item)
	}
	item.Revision = "r-" + item.Text
	return item, nil
}

func (f *fake) Delete(context.Context, string, string) error { return nil }

func writeFile(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func checkFile(t *testing.T, name, want string) {
	t.Helper()
	got, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestSyncTasksKeepsPlaces(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFile(t, TasksFile, "One id:1\nTwo id:2\nThree id:3\n")
	state := syncer.State{Cursor: "a", Items: map[string]syncer.Item{
		"1": {ID: "1", Revision: "r1", Text: "One id:1"},
		"2": {ID: "2", Revision: "r2", Text: "Two id:2"},
		"3": {ID: "3", Revision: "r3", Text: "Three id:3"},
	}}
	p := &fake{changes: syncer.Changes{
		Items:   []syncer.Item{{ID: "4", Revision: "r4", Text: "Four id:4"}, {ID: "2", Revision: "r5", Text: "x Two id:2"}},
		Deleted: []string{"1"},
		Cursor:  "b",
	}}
	if _, _, err := SyncTasks(t.Context(), p, state, false); err != nil {
		t.Fatal(err)
	}
	checkFile(t, TasksFile, "x Two id:2\nThree id:3\nFour id:4\n")
}

// A copied line has the ID of the original, and needs one of its own.
func TestSyncTasksDuplicateID(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFile(t, TasksFile, "One id:1\nOne again id:1\n")
	state, _, err := SyncTasks(t.Context(), &fake{changes: syncer.Changes{Cursor: "a"}}, syncer.State{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Items) != 2 || state.Items["1"].Text != "One id:1" {
		t.Errorf("got %v", state.Items)
	}
}

func TestSyncTasksFileChanged(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFile(t, TasksFile, "One id:1\n")
	p := &fake{
		changes: syncer.Changes{Items: []syncer.Item{{ID: "2", Revision: "r2", Text: "Two id:2"}}, Cursor: "a"},
		put:     func(syncer.Item) { writeFile(t, TasksFile, "One id:1\nEdited\n") },
	}
	state, _, err := SyncTasks(t.Context(), p, syncer.State{}, false)
	if !errors.Is(err, ErrFileChanged) {
		t.Errorf("got error %v", err)
	}
	// Otherwise, the next sync would delete the task that wasn't saved.
	if state.Cursor != "" || len(state.Items) != 0 {
		t.Errorf("got state %v", state)
	}
	checkFile(t, TasksFile, "One id:1\nEdited\n")
}

func TestSyncInvalidItem(t *testing.T) {
	t.Chdir(t.TempDir())
	const before = "2026-12-25 Christmas id:1\n"
	writeFile(t, EventsFile, before)
	p := &fake{changes: syncer.Changes{Items: []syncer.Item{{ID: "2", Revision: "r", Text: "nonsense id:2"}}, Cursor: "a"}}
	if _, _, err := SyncEvents(t.Context(), p, syncer.State{}, false); err == nil || !strings.Contains(err.Error(), "invalid item") {
		t.Errorf("got error %v", err)
	}
	checkFile(t, EventsFile, before)
}

func TestTaskText(t *testing.T) {
	task := todotxt.ParseTask("(A) Call id:abc Mom +Family due:2026-12-24")
	if got, want := TaskText(task), "(A) Call Mom +Family due:2026-12-24"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if task.Tags["id"] != "abc" {
		t.Error("changed the task")
	}
}

// Creating a file that was synced before must not delete its items elsewhere.
func TestInitFileForgetsSynced(t *testing.T) {
	t.Chdir(t.TempDir())
	state := syncer.State{Cursor: "a", Items: map[string]syncer.Item{"1": {ID: "1", Revision: "r1", Text: "One id:1"}}}
	if err := (&Link{Server: "s", Tasks: state, Events: state}).save(); err != nil {
		t.Fatal(err)
	}
	writeFile(t, EventsFile, "")
	// A linked file gets its items from the space, and not examples.
	if added, err := InitFile(TasksFile, true); err != nil || added {
		t.Fatalf("InitFile = %v, %v, want false, nil", added, err)
	}
	if tasks, err := LoadTasks(); err != nil || len(tasks) != 0 {
		t.Errorf("LoadTasks = %v, %v, want no tasks", tasks, err)
	}
	if _, err := InitFile(EventsFile, true); !errors.Is(err, fs.ErrExist) {
		t.Errorf("got error %v for an existing file", err)
	}
	l, err := LoadLink()
	if err != nil {
		t.Fatal(err)
	}
	if l.Tasks.Cursor != "" || len(l.Tasks.Items) != 0 {
		t.Errorf("kept the state of the new file: %v", l.Tasks)
	}
	if l.Events.Cursor != "a" || l.Server != "s" {
		t.Errorf("lost the rest of the link: %v", l)
	}
}
