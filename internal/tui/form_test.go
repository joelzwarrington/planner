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
	"charm.land/lipgloss/v2"

	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/todotxt"
)

var (
	enter = tea.KeyPressMsg{Code: tea.KeyEnter}
	esc   = tea.KeyPressMsg{Code: tea.KeyEscape}
	down  = tea.KeyPressMsg{Code: tea.KeyDown}
	ctrlS = tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
	ctrlR = tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl}
)

// run sends messages to m, along with those that the commands it returns result
// in, except for loading, syncing and spinners.
func run(t *testing.T, m model, msgs ...tea.Msg) model {
	t.Helper()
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

// fill types over the focused field and goes to the next one.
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
	if m = update(t, m, press("x")); m.form != nil {
		t.Error("opened a form without files")
	}
	m = run(t, m, press("n"))
	if missing := planner.MissingFiles(); len(missing) > 0 {
		t.Errorf("%v are still missing", missing)
	}
	m = update(t, m, load())
	if s := screen(m); !strings.Contains(s, "December 2026") {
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
	s := screen(m)
	if strings.Contains(s, "linked") || !strings.Contains(s, "ctrl+s sync") {
		t.Errorf("got:\n%s", s)
	}
	if m = update(t, m, after(time.Hour, unlinked.files)); m.syncing {
		t.Error("synced without a link")
	}
	// It may be linked while this is running.
	if m = update(t, m, loaded("Task")); !m.syncing {
		t.Errorf("didn't sync once linked:\n%s", screen(m))
	}
}

func TestAddTask(t *testing.T) {
	inDir(t, "Existing\n", "")
	m := run(t, idle(t), loaded("Existing"), press("n"))
	// Letters that are keys elsewhere are typed here.
	m = run(t, m, press("q"), press("a"), press("?"), press(" "))
	m = run(t, update(t, m, tea.PasteMsg{Content: "+Rare"}), enter)
	m = fill(t, fill(t, m, "b"), "someday")
	if s := screen(m); !strings.Contains(s, "invalid date") || !strings.Contains(s, "qa? +Rare") {
		t.Fatalf("the error or text isn't shown:\n%s", s)
	}
	if got := readTasks(t); got != "Existing\n" {
		t.Errorf("saved an invalid task: %q", got)
	}
	m = fill(t, m, "2026-12-24")
	if m.form != nil || !m.syncing {
		t.Fatalf("syncing %v after saving:\n%s", m.syncing, screen(m))
	}
	want := "Existing\n(B) " + planner.FormatDate(planner.Today()) + " qa? +Rare due:2026-12-24\n"
	if got := readTasks(t); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	m = update(t, m, load())
	if got := m.tasks[m.selected[paneTasks]].Description; got != "qa?" {
		t.Errorf("selected %q, want the new task", got)
	}
}

func TestAddNothing(t *testing.T) {
	inDir(t, "", "")
	for _, m := range []model{idle(t), update(t, idle(t), press("tab"))} {
		m = run(t, m, press("n"), ctrlS)
		if s := screen(m); !strings.Contains(s, "can't be empty") {
			t.Errorf("got:\n%s", s)
		}
		if m = run(t, m, enter); m.form == nil {
			t.Error("closed after an empty field")
		}
		if m = update(t, m, esc); m.form != nil {
			t.Error("the form is still open")
		}
	}
}

func TestEditTask(t *testing.T) {
	inDir(t, "(A) First id:1\n(C) 2026-12-01 Second due:2026-12-24 id:2\n", "")
	m := run(t, update(t, idle(t), load(), down), press("e"))
	s := screen(m)
	for _, want := range []string{"Edit task", "Second", "C", "2026-12-24"} {
		if !strings.Contains(s, want) {
			t.Errorf("%q isn't shown:\n%s", want, s)
		}
	}
	m = run(t, m, press(" "), press("t"), press("r"), press("y"))

	// It changes elsewhere in the meantime.
	if err := os.WriteFile(planner.TasksFile, []byte("(A) First id:1\n(C) 2026-12-01 Other id:2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m = run(t, update(t, m, load()), ctrlS)
	if s := screen(m); !strings.Contains(s, "Other") || !strings.Contains(s, "Second try") {
		t.Fatalf("doesn't show both versions:\n%s", s)
	}
	if got := readTasks(t); !strings.Contains(got, "Other") {
		t.Errorf("replaced a change that the user hadn't seen: %q", got)
	}
	m = run(t, m, ctrlS)
	if got, want := readTasks(t), "(A) First id:1\n(C) 2026-12-01 Second try due:2026-12-24 id:2\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestAddEvent(t *testing.T) {
	inDir(t, "", "")
	day := planner.Today().AddDate(0, 0, 3).Format(time.DateOnly)
	next := planner.Today().AddDate(0, 0, 4).Format(time.DateOnly)
	m := run(t, update(t, idle(t), load(), press("tab")), press("n"))
	m = fill(t, fill(t, m, "Standup +Launch"), "Room 1")
	m = fill(t, m, day+" 9:00")
	if s := screen(m); !strings.Contains(s, "want HH:MM") {
		t.Fatalf("accepted an invalid time:\n%s", s)
	}
	m = fill(t, m, day+" 09:00")
	m = fill(t, m, "09:15")
	if s := screen(m); !strings.Contains(s, "Doesn't repeat") {
		t.Fatalf("didn't ask about repeats:\n%s", s)
	}

	// Going back to change the start moves the end.
	back := tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	m = run(t, m, back, back)
	m = fill(t, m, next+" 14:00")
	if s := screen(m); !strings.Contains(s, "14:15") {
		t.Fatalf("the end didn't move:\n%s", s)
	}
	m = run(t, m, enter, tea.KeyPressMsg{Code: tea.KeyUp}) // the last option
	m = run(t, m, tea.KeyPressMsg{Code: 'G', Text: "G"}, enter)
	if m = fill(t, m, "sometimes"); !strings.Contains(screen(m), "invalid every") {
		t.Fatalf("accepted an invalid rule:\n%s", screen(m))
	}
	m = fill(t, m, "2days")
	if s := screen(m); !strings.Contains(s, "until") {
		t.Fatalf("didn't ask for the last date:\n%s", s)
	}
	m = fill(t, m, "")
	if m.form != nil || !m.syncing && m.files.linked {
		t.Fatalf("didn't save:\n%s", screen(m))
	}
	if got, want := read(t, planner.EventsFile), next+" 14:00-14:15 Standup +Launch loc:\"Room 1\" every:2days\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if s := screen(update(t, m, load())); !strings.Contains(s, "› 14:00–14:15  Standup") {
		t.Errorf("the new event isn't selected:\n%s", s)
	}
}

func TestEditEvent(t *testing.T) {
	date := func(days int) string { return planner.Today().AddDate(0, 0, days).Format(time.DateOnly) }
	rent := date(-7) + " 09:00 Rent every:month on:-1fri id:1\n"
	inDir(t, "", date(-6)+" Gym every:day id:2\n"+rent)
	m := update(t, idle(t), load(), press("tab"), down, down)
	m = run(t, m, press("e"))
	if s := screen(m); !strings.Contains(s, "all its repeats") || !strings.Contains(s, "Gym") {
		t.Fatalf("got:\n%s", s)
	}
	m = update(t, run(t, m, press("!"), ctrlS), load())
	if got, want := read(t, planner.EventsFile), date(-6)+" Gym! every:day id:2\n"+rent; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	// The same occurrence is still selected.
	if got := m.events[m.selected[paneEvents]]; got.Description != "Gym!" || planner.DaysBetween(planner.Today(), got.Start) != 2 {
		t.Errorf("selected %s on %v", got.Description, got.Start)
	}

	// Going through all steps without a change leaves a rule without an option.
	f := newEventForm(&m.calendar[1])
	cmd := m.openForm(paneEvents, f)
	for _, msg := range results(cmd) {
		m = run(t, m, msg)
	}
	for range 4 {
		m = run(t, m, enter)
	}
	if s := screen(m); !strings.Contains(s, "Every month on:-1fri") {
		t.Errorf("the rule isn't shown:\n%s", s)
	}
	m = run(t, m, enter, enter)
	if m.form != nil || !strings.HasSuffix(read(t, planner.EventsFile), rent) {
		t.Errorf("got %q\n%s", read(t, planner.EventsFile), screen(m))
	}
}

func TestEventOutsideView(t *testing.T) {
	inDir(t, "", "")
	m := run(t, update(t, idle(t), load(), press("tab")), press("n"))
	m = fill(t, fill(t, m, "Dentist"), "")
	m = update(t, run(t, update(t, m, tea.PasteMsg{Content: planner.Today().AddDate(1, 0, 0).Format(time.DateOnly)}), ctrlS), load())
	if s := screen(m); !strings.Contains(s, "isn't in the next 30 days: Dentist") {
		t.Errorf("got:\n%s", s)
	}
	if s := screen(update(t, m, down)); strings.Contains(s, "Dentist") {
		t.Errorf("the notice is still there:\n%s", s)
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
	if got := m.tasks[m.selected[paneTasks]].Description; got != "Two" {
		t.Errorf("selected %q, want Two", got)
	}
	m = update(t, m, loaded("Zero"))
	if m.selected[paneTasks] != 0 {
		t.Errorf("selected %d of one task", m.selected[paneTasks])
	}
	m = update(t, m, loaded())
	if m = update(t, m, down, press("e")); m.form != nil {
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
	if m.selected[paneTasks] != 0 || m.panes[paneTasks].YOffset() != 0 {
		t.Errorf("selected %d at line %d, want the top", m.selected[paneTasks], m.panes[paneTasks].YOffset())
	}
}

func TestFormAndCreateFit(t *testing.T) {
	missing := loadedMsg{today: today, missing: []string{planner.TasksFile}, dir: "/" + strings.Repeat("long/", 40)}
	failed := savedMsg{err: errors.New(strings.Repeat("long error ", 50))}
	task := run(t, update(t, idle(t), loaded(strings.Repeat("task ", 50))), press("e"), failed)
	event := run(t, update(t, idle(t), press("tab")), press("n"))
	repeat := fill(t, fill(t, fill(t, fill(t, event, "Event"), ""), "2026-12-24"), "")
	if !strings.Contains(screen(repeat), "Repeats") {
		t.Fatalf("got:\n%s", screen(repeat))
	}
	event = run(t, update(t, idle(t), press("tab")), press("n"), failed)
	raw := run(t, update(t, idle(t), loaded(strings.Repeat("task ", 50))), press("e"), ctrlR, failed)
	for name, m := range map[string]model{"task": task, "raw": raw, "event": event, "repeat": repeat, "create": update(t, idle(t), missing)} {
		for _, size := range []tea.WindowSizeMsg{{Width: 200, Height: 50}, {Width: 81, Height: 24}, {Width: 40, Height: 12}, {Width: 1, Height: 1}} {
			m = update(t, m, size)
			w, h := lipgloss.Size(m.View().Content)
			if size.Height > 1 && (w > size.Width || h != size.Height) {
				t.Errorf("%s: terminal is %dx%d, but the view is %dx%d", name, size.Width, size.Height, w, h)
			}
		}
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
	if len(m.tasks) != 3 || !m.tasks[2].Done || m.tasks[m.selected[paneTasks]].Description != "Three" || !m.syncing {
		t.Errorf("got tasks %v, selected %d, syncing %v", m.tasks, m.selected[paneTasks], m.syncing)
	}
	want := "One id:1\nx " + planner.FormatDate(planner.Today()) + " Two! id:2\nThree id:3\n"
	if got := readTasks(t); got != want {
		t.Errorf("got %q, want %q", got, want)
	}

	m = update(t, run(t, update(t, m, load()), press("z")), load())
	if got, want := readTasks(t), "One id:1\nTwo! id:2\nThree id:3\n"; got != want {
		t.Errorf("after undoing: got %q, want %q", got, want)
	}
	if got := m.tasks[m.selected[paneTasks]].Description; got != "Two!" {
		t.Errorf("selected %q, want the task that was undone", got)
	}

	// Only the tasks pane has a selected task.
	if m = update(t, m, press("tab"), press("x")); len(m.tasks) != 3 {
		t.Error("marked a task as done from the other pane")
	}
	if err := os.WriteFile(planner.TasksFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	m = run(t, update(t, m, press("tab"), press("tab")), press("x"))
	if s := screen(m); !strings.Contains(s, "Couldn't mark the task") {
		t.Errorf("the error isn't shown:\n%s", s)
	}
}

func TestCompletedTasks(t *testing.T) {
	inDir(t, "One id:1\nTwo due:2026-12-20 id:2\nx 2026-12-02 Old id:3\nx 2026-12-03 Newer +Home id:4\n", "")
	m := update(t, idle(t), load(), tea.WindowSizeMsg{Width: 160, Height: 20})
	s := screen(m)
	for _, want := range []string{"2 open · 1 overdue", "No priority · 2", "Completed · 2", "☑  Newer +Home", "Done Dec 3"} {
		if !strings.Contains(s, want) {
			t.Errorf("%q isn't shown:\n%s", want, s)
		}
	}
	if strings.Contains(s, "│ +Home") {
		t.Errorf("counts the projects of completed tasks:\n%s", s)
	}
	selected := func() string { return m.tasks[m.selected[paneTasks]].Description }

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
	m = update(t, m, down)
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

// setRaw replaces the text in a form that shows it.
func setRaw(t *testing.T, m model, text string) model {
	t.Helper()
	if m.form == nil || !m.form.raw {
		t.Fatalf("doesn't ask for the text:\n%s", screen(m))
	}
	for range len(m.form.text) {
		m = update(t, m, tea.KeyPressMsg{Code: tea.KeyBackspace})
	}
	return update(t, m, tea.PasteMsg{Content: text})
}

func TestRawTask(t *testing.T) {
	const before = "(C) 2026-12-01 Second due:2026-12-24 +Home id:2\n"
	inDir(t, before, "")
	m := run(t, update(t, idle(t), load()), press("e"), ctrlR)
	if s := screen(m); !strings.Contains(s, "Line in todo.txt") || !strings.Contains(s, "ctrl+r fields") {
		t.Fatalf("got:\n%s", s)
	}
	if got, want := m.form.text, "(C) 2026-12-01 Second due:2026-12-24 +Home"; got != want {
		t.Errorf("got text %q, want %q", got, want)
	}

	// Changes are kept when switching either way.
	m = run(t, setRaw(t, m, "(B) 2026-12-02 Third\none due:2026-12-25 effort:low"), ctrlR)
	if f := m.form.item.(*taskForm); m.form.raw || f.words != "Third one effort:low" || f.priority != "B" || f.due != "2026-12-25" {
		t.Errorf("got fields %+v", f)
	}
	m = run(t, m, press("!"), ctrlR)
	if got, want := m.form.text, "(B) 2026-12-02 Third one effort:low! due:2026-12-25"; got != want {
		t.Errorf("got text %q, want %q", got, want)
	}

	if m = run(t, setRaw(t, m, " "), enter); m.form == nil || !strings.Contains(screen(m), "can't be empty") {
		t.Errorf("saved an empty line:\n%s", screen(m))
	}
	m = run(t, setRaw(t, m, "x 2026-12-03 2026-12-02 due:2026-12-25 Third id:9"), enter)
	if got, want := readTasks(t), "x 2026-12-03 2026-12-02 due:2026-12-25 Third id:2\n"; m.form != nil || got != want {
		t.Errorf("got %q, want %q\n%s", got, want, screen(m))
	}
}

func TestFormHelp(t *testing.T) {
	m := run(t, idle(t), press("n"))
	keys := "enter next • ctrl+s save • ctrl+r raw • esc cancel • shift+tab back"
	if s := screen(m); !strings.Contains(s, "│ "+keys) || strings.Count(s, "ctrl+s") != 1 {
		t.Errorf("the keys aren't only in the form:\n%s", s)
	}
	if s := screen(update(t, m, tea.WindowSizeMsg{Width: 40, Height: 14})); !strings.Contains(s, "enter next • ctrl+s save") {
		t.Errorf("small: got:\n%s", s)
	}
	if s := screen(run(t, m, ctrlR)); !strings.Contains(s, "│ ctrl+s save • ctrl+r fields • esc cancel ") {
		t.Errorf("raw: got:\n%s", s)
	}
}

func TestRawTaskChangedElsewhere(t *testing.T) {
	inDir(t, "One id:1\n", "")
	m := setRaw(t, run(t, update(t, idle(t), load()), press("e"), ctrlR), "Mine")
	if err := os.WriteFile(planner.TasksFile, []byte("Theirs id:1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m = run(t, m, ctrlS)
	if s := screen(m); !strings.Contains(s, "Theirs") || !strings.Contains(s, "Mine") || readTasks(t) != "Theirs id:1\n" {
		t.Fatalf("doesn't show both versions:\n%s", s)
	}
	run(t, m, ctrlS)
	if got := readTasks(t); got != "Mine id:1\n" {
		t.Errorf("got %q", got)
	}
}

func TestRawNewTask(t *testing.T) {
	inDir(t, "", "")
	m := run(t, update(t, idle(t), load()), press("n"), ctrlR)
	if m.form.text != "" {
		t.Errorf("got text %q", m.form.text)
	}
	m = run(t, setRaw(t, m, "(A) Call +Home"), ctrlR, press("!"), ctrlS)
	if got, want := readTasks(t), "(A) "+planner.FormatDate(planner.Today())+" Call +Home!\n"; m.form != nil || got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestRawEvent(t *testing.T) {
	date := planner.FormatDate(planner.Today().AddDate(0, 0, 1))
	inDir(t, "", date+" 09:00-10:00 Gym url:https://example.com every:month on:-1fri id:1\n")
	m := run(t, update(t, idle(t), load()), press("tab"), press("e"), ctrlR)
	if got, want := m.form.text, date+" 09:00-10:00 Gym url:https://example.com every:month on:-1fri"; got != want {
		t.Fatalf("got text %q, want %q", got, want)
	}

	// Invalid text isn't lost.
	m = run(t, setRaw(t, m, date+" 9am Gym every:sometimes"), ctrlR)
	if !m.form.raw || m.form.err == nil || !strings.Contains(m.form.text, "sometimes") {
		t.Errorf("switched with invalid text:\n%s", screen(m))
	}
	m = run(t, setRaw(t, m, date+" 11:00-12:00 Swim url:https://example.org every:week loc:Pool"), ctrlR)
	if f := m.form.item.(*eventForm); f.input.Text != "Swim" || f.input.Location != "Pool" || f.repeat != "week" || !strings.HasSuffix(f.input.Start, "11:00") {
		t.Errorf("got fields %+v", f.input)
	}
	m = run(t, m, press("!"), ctrlS)
	if got, want := read(t, planner.EventsFile), date+" 11:00-12:00 Swim! loc:Pool url:https://example.org every:week id:1\n"; m.form != nil || got != want {
		t.Errorf("got %q, want %q\n%s", got, want, screen(m))
	}
}

func TestRawNewEvent(t *testing.T) {
	inDir(t, "", "")
	m := run(t, update(t, idle(t), load()), press("tab"), press("tab"), press("n"), ctrlR)
	date := planner.FormatDate(planner.Today())
	if m.form.text != date+" " {
		t.Errorf("got text %q", m.form.text)
	}
	// Switching back without a change is always possible.
	if m = run(t, m, ctrlR); m.form.raw {
		t.Errorf("didn't switch back:\n%s", screen(m))
	}
	m = run(t, m, ctrlR)
	if m = run(t, update(t, m, tea.PasteMsg{Content: "Party remind:1h"}), enter); m.form != nil {
		t.Fatalf("didn't save:\n%s", screen(m))
	}
	if got, want := read(t, planner.EventsFile), date+" Party remind:1h\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
