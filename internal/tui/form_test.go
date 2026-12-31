package tui

import (
	"errors"
	"os"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"

	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/todotxt"
)

var (
	enter = tea.KeyPressMsg{Code: tea.KeyEnter}
	esc   = tea.KeyPressMsg{Code: tea.KeyEscape}
	down  = tea.KeyPressMsg{Code: tea.KeyDown}
	right = tea.KeyPressMsg{Code: tea.KeyRight}
	ctrlS = tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
)

// run sends messages to m, along with those that the commands it returns result
// in, except for loading, syncing and spinners.
func run(t *testing.T, m model, msgs ...tea.Msg) model {
	t.Helper()
	m = fork(m)
	for _, msg := range msgs {
		next, cmd := m.Update(msg)
		m = next.(model)
		for _, msg := range results(cmd) {
			m = run(t, m, msg)
		}
	}
	return m
}

func results(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	name := runtime.FuncForPC(reflect.ValueOf(cmd).Pointer()).Name()
	if strings.Contains(name, "/cursor.") || strings.Contains(name, ".Tick.func") {
		return nil // blinking and timers take time, and some go on forever
	}
	msg := cmd()
	// This is a tea.BatchMsg, or what tea.Sequence returns, which isn't exported.
	if v := reflect.ValueOf(msg); v.Kind() == reflect.Slice && v.Type().Elem() == reflect.TypeFor[tea.Cmd]() {
		var msgs []tea.Msg
		for i := range v.Len() {
			msgs = append(msgs, results(v.Index(i).Interface().(tea.Cmd))...)
		}
		return msgs
	}
	switch msg.(type) {
	case nil, loadedMsg, syncedMsg, spinner.TickMsg:
		return nil
	}
	return []tea.Msg{msg}
}

// fill types over the focused field and presses enter.
func fill(t *testing.T, m model, text string) model {
	t.Helper()
	m = update(t, m, tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl}, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	if text != "" {
		m = update(t, m, tea.PasteMsg{Content: text})
	}
	return run(t, m, enter)
}

func loaded(lines ...string) loadedMsg {
	msg := loadedMsg{files: saved, today: today}
	for _, line := range lines {
		msg.tasks = append(msg.tasks, todotxt.ParseTask(line))
	}
	return msg
}

func inDir(t *testing.T, tasks, events string) {
	t.Helper()
	t.Chdir(t.TempDir())
	for name, content := range map[string]string{planner.TasksFile: tasks, planner.EventsFile: events} {
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func readTasks(t *testing.T) string { t.Helper(); return read(t, planner.TasksFile) }

func read(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestCreateFiles(t *testing.T) {
	t.Chdir(t.TempDir())
	m := update(t, newModel(t.Context(), start), tea.WindowSizeMsg{Width: 100, Height: 20}, load())
	if s := screen(m); !strings.Contains(s, "☐ todo.txt") || !strings.Contains(s, "☐ calendar.txt") || !strings.Contains(s, "n new space") {
		t.Errorf("didn't ask:\n%s", s)
	}
	if m = update(t, m, press("x"), press("tab")); m.focus != focusMain {
		t.Error("went to the editor without files")
	}
	m = run(t, m, press("n"))
	if missing := planner.MissingFiles(); len(missing) > 0 {
		t.Errorf("%v are still missing", missing)
	}
	m = update(t, m, load())
	if s := screen(m); !strings.Contains(s, "Nothing planned") {
		t.Errorf("still asks:\n%s", s)
	}

	if err := os.Remove(planner.EventsFile); err != nil {
		t.Fatal(err)
	}
	m = update(t, m, load())
	if s := screen(m); !strings.Contains(s, "☑ todo.txt") || !strings.Contains(s, "☐ calendar.txt") {
		t.Errorf("didn't ask for one file:\n%s", s)
	}
}

func lineWith(s, text string) string {
	for line := range strings.Lines(s) {
		if strings.Contains(line, text) {
			return line
		}
	}
	return ""
}

func TestCreateExamples(t *testing.T) {
	t.Chdir(t.TempDir())
	msg := load().(loadedMsg)
	m := update(t, newModel(t.Context(), start), tea.WindowSizeMsg{Width: 100, Height: 24}, msg)
	if s := screen(m); !strings.Contains(s, "◆") || !strings.Contains(s, "new space with examples") {
		t.Errorf("got:\n%s", s)
	} else if a, b := lineWith(s, "☐ todo.txt"), lineWith(s, "☐ calendar.txt"); strings.Index(a, "☐") != strings.Index(b, "☐") {
		t.Errorf("the files don't line up:\n%s", s)
	}
	m = update(t, run(t, m, press("e")), load())
	if m.asksToCreate() || len(m.tasks) == 0 || len(m.events) == 0 {
		t.Errorf("got %d tasks and %d events", len(m.tasks), len(m.events))
	}

	// A space has items already.
	msg.files.linked = true
	m = update(t, newModel(t.Context(), start), tea.WindowSizeMsg{Width: 100, Height: 24}, msg)
	if s := screen(m); strings.Contains(s, "examples") || strings.Contains(s, "new space") || !strings.Contains(s, "from your space") {
		t.Errorf("linked: got:\n%s", s)
	}

	// Errors are shown even if there isn't room for the rest.
	m = update(t, m, tea.WindowSizeMsg{Width: 40, Height: 9}, createdMsg{err: errors.New("read-only file system")})
	if s := screen(m); !strings.Contains(s, "read-only file system") {
		t.Errorf("the error isn't shown:\n%s", s)
	}
}

func TestNotLinked(t *testing.T) {
	unlinked := loaded("Task")
	unlinked.files.linked = false
	m := update(t, newModel(t.Context(), start), tea.WindowSizeMsg{Width: 100, Height: 20}, unlinked)
	if s := screen(m); strings.Contains(s, "linked") {
		t.Errorf("got:\n%s", s)
	}
	shows(t, update(t, m, press("ctrl+g")), "ctrl+s    sync")
	shows(t, update(t, m, tea.WindowSizeMsg{Width: 140, Height: 20}), "Not synced, ctrl+s to set up")
	if m = update(t, m, after(time.Hour, unlinked.files)); m.syncing {
		t.Error("synced without a link")
	}
	// It may be linked while this is running.
	if m = update(t, m, loaded("Task")); !m.syncing {
		t.Errorf("didn't sync once linked:\n%s", screen(m))
	}
}

// A task saved during a sync may have come too late to be included.
func TestSaveWhileSyncing(t *testing.T) {
	m := update(t, idle(t), ctrlS, press("n"), savedMsg{task: new(todotxt.ParseTask("New"))}, syncedMsg{}, after(time.Second, saved))
	if !m.syncing {
		t.Error("didn't sync again")
	}
}

func TestSelection(t *testing.T) {
	m := update(t, idle(t), loaded("One", "Two", "Three"), down)
	// Others are added, and it's given an ID.
	m = update(t, m, loaded("Zero", "One id:1", "Two id:2", "Three id:3"))
	if got := selected(m); got != "Two" {
		t.Errorf("selected %q, want Two", got)
	}
	m = update(t, m, loaded("Zero"))
	if m.selected != 0 {
		t.Errorf("selected %d of one task", m.selected)
	}
	m = update(t, m, loaded())
	if m = update(t, m, down, press("e")); m.focus != focusMain {
		t.Error("edited a task that doesn't exist")
	}

	var lines []string
	for range 50 {
		lines = append(lines, strings.Repeat("word ", 20))
	}
	lines = append(lines, "Last")
	m = update(t, m, loaded(lines...))
	for range 60 {
		m = update(t, m, tea.KeyPressMsg{Code: tea.KeyPgDown})
	}
	if s := screen(m); !strings.Contains(s, "› ") || !strings.Contains(s, "Last") {
		t.Errorf("the selected task isn't visible:\n%s", s)
	}
	for range 60 {
		m = update(t, m, tea.KeyPressMsg{Code: tea.KeyPgUp})
	}
	if m.selected != 0 || m.main.YOffset() != 0 {
		t.Errorf("selected %d at line %d, want the top", m.selected, m.main.YOffset())
	}
}

func TestSelectionInEditor(t *testing.T) {
	const marked = "› ☐  Two"
	m := update(t, idle(t), loaded("One", "Two"), down)
	shows(t, m, marked)
	for _, k := range []string{"tab", "n", "e"} {
		editing := update(t, m, press(k))
		if s := screen(editing); strings.Contains(s, "›") || !strings.Contains(s, "☐  Two") {
			t.Errorf("after %s, the selected task is marked or missing:\n%s", k, s)
		}
		shows(t, update(t, editing, esc), marked)
	}
}

func TestDone(t *testing.T) {
	const before = "One id:1\nTwo id:2\nThree id:3\n"
	inDir(t, before, "")
	msg := load().(loadedMsg)
	msg.files.linked = true
	m := update(t, idle(t), msg, down)
	if strings.Contains(screen(m), "undo") {
		t.Error("offers to undo nothing")
	}
	if m = update(t, m, press("z")); len(m.tasks) != 3 {
		t.Fatal("undid nothing")
	}

	// It changes elsewhere in the meantime, which is kept.
	if err := os.WriteFile(planner.TasksFile, []byte("One id:1\nTwo! id:2\nThree id:3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m = run(t, m, press("x"))
	if len(m.tasks) != 3 || !m.tasks[2].Done || selected(m) != "Three" || !m.syncing {
		t.Errorf("got tasks %v, selected %d, syncing %v", m.tasks, m.selected, m.syncing)
	}
	want := "One id:1\nx " + planner.FormatDate(planner.Today()) + " Two! id:2\nThree id:3\n"
	if got := readTasks(t); got != want {
		t.Errorf("got %q, want %q", got, want)
	}

	m = update(t, run(t, update(t, m, load()), press("z")), load())
	if got, want := readTasks(t), "One id:1\nTwo! id:2\nThree id:3\n"; got != want {
		t.Errorf("after undoing: got %q, want %q", got, want)
	}
	if got := selected(m); got != "Two!" {
		t.Errorf("selected %q, want the task that was undone", got)
	}

	// In the editor, it's typed.
	if typed := update(t, m, press("tab"), press("x")); typed.openTasks() != 3 || typed.form.input.Value() != "x" {
		t.Error("marked a task as done from the editor")
	}
	if err := os.WriteFile(planner.TasksFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	m = run(t, m, press("x"))
	if s := screen(m); !strings.Contains(s, "Couldn't mark the task") {
		t.Errorf("the error isn't shown:\n%s", s)
	}
}

func TestCompletedTasks(t *testing.T) {
	inDir(t, "One id:1\nTwo due:2026-12-20 id:2\nx 2026-12-02 Old id:3\nx 2026-12-03 Newer +Home id:4\n", "")
	m := update(t, idle(t), load(), tea.WindowSizeMsg{Width: 160, Height: 20})
	s := screen(m)
	for _, want := range []string{"2 tasks • 1 overdue", "Overdue · 1", "No date · 1", "Completed · 2", "☑  Newer +Home", "Done Dec 3"} {
		if !strings.Contains(s, want) {
			t.Errorf("%q isn't shown:\n%s", want, s)
		}
	}
	if strings.Contains(s, "Projects") {
		t.Errorf("counts the projects of completed tasks:\n%s", s)
	}
	selected := func() string { return selected(m) }

	// Completing the last open one selects another open one, not a completed one.
	m = update(t, m, down)
	if selected() != "One" {
		t.Fatalf("selected %q", selected())
	}
	m = update(t, run(t, m, press("x")), load())
	if selected() != "Two" || m.openTasks() != 1 || len(m.done) != 1 {
		t.Errorf("selected %q, %d open, %d to undo", selected(), m.openTasks(), len(m.done))
	}

	// The same key reopens it, after which there's nothing to undo.
	m = update(t, m, down, clearMessageMsg{m.message.seq})
	if s := screen(m); selected() != "One" || !strings.Contains(s, "x reopen") || !strings.Contains(s, "completed ") {
		t.Errorf("selected %q:\n%s", selected(), s)
	}
	m = update(t, run(t, m, press("x")), load())
	if selected() != "One" || m.openTasks() != 2 || len(m.done) != 0 {
		t.Errorf("selected %q, %d open, %d to undo", selected(), m.openTasks(), len(m.done))
	}
	if got := readTasks(t); !strings.HasPrefix(got, "One id:1\n") || !strings.Contains(got, "x 2026-12-02 Old") {
		t.Errorf("got %q", got)
	}

	// It works without any open tasks too.
	inDir(t, "Only\n", "")
	m = update(t, run(t, update(t, m, load()), press("x")), load())
	if s := screen(m); m.openTasks() != 0 || !strings.Contains(s, "› ☑  Only") {
		t.Errorf("got:\n%s", s)
	}
}
