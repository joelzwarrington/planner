package tui

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/datepicker"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/syncer"
	"joelw.dev/planner/todotxt"
)

var (
	start = time.Date(2026, 12, 21, 12, 0, 0, 0, time.Local)
	today = time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	saved = fileStamps{tasks: fileStamp{1, 1}, linked: true}
	// edited is saved after a change.
	edited = fileStamps{tasks: fileStamp{2, 1}, linked: true}
)

// update sends messages to m. The commands it returns aren't run.
func update(t *testing.T, m model, msgs ...tea.Msg) model {
	t.Helper()
	m = fork(m)
	for _, msg := range msgs {
		next, _ := m.Update(msg)
		m = next.(model)
	}
	return m
}

// fork returns a copy of m with a form of its own, so that a test can go on from the
// same one in several ways.
func fork(m model) model {
	if m.form != nil {
		f := *m.form
		if f.picker != nil {
			p := *f.picker
			f.picker = &p
		}
		m.form = &f
	}
	return m
}

// idle returns a model that has loaded and synced, with the tasks focused.
func idle(t *testing.T) model {
	t.Helper()
	return update(t, newModel(t.Context(), start),
		tea.WindowSizeMsg{Width: 100, Height: 20},
		loadedMsg{files: saved, today: today},
		syncedMsg{},
		loadedMsg{files: saved, today: today},
		press("tab"),
	)
}

func after(d time.Duration, files fileStamps) tickMsg { return tickMsg{start.Add(d), files} }

func press(k string) tea.KeyPressMsg {
	if k == "tab" {
		return tea.KeyPressMsg{Code: tea.KeyTab}
	}
	return tea.KeyPressMsg{Code: rune(k[0]), Text: k}
}

func screen(m model) string { return ansi.Strip(m.View().Content) }

// withEvents adds the events in text to msg.
func withEvents(t *testing.T, msg loadedMsg, text string) loadedMsg {
	t.Helper()
	events, err := calendartxt.Parse(strings.NewReader(text), time.Local)
	if err != nil {
		t.Fatal(err)
	}
	msg.calendar, msg.events = events, planner.Occurrences(events, today, today.AddDate(0, 0, eventDays-1))
	return msg
}

func TestSyncInterval(t *testing.T) {
	m := update(t, idle(t), after(59*time.Second, saved))
	if m.syncing || m.loading {
		t.Fatalf("syncing %v, loading %v before there was a reason to", m.syncing, m.loading)
	}
	m = update(t, m, after(60*time.Second, saved))
	if !m.syncing {
		t.Fatal("didn't sync after a minute")
	}
	// Another doesn't start until this one ends, even if it's slow.
	m = update(t, m, after(3*time.Minute, saved))
	if cmd := m.startSync(); cmd != nil {
		t.Error("started two syncs at once")
	}
}

func TestSyncAfterChange(t *testing.T) {
	m := update(t, idle(t), after(10*time.Second, edited))
	if !m.loading || m.syncing {
		t.Fatalf("loading %v, syncing %v after a change", m.loading, m.syncing)
	}
	again := fileStamps{tasks: fileStamp{3, 1}, linked: true}
	m = update(t, m,
		loadedMsg{files: edited, today: today},
		after(11*time.Second, again),
		loadedMsg{files: again, today: today},
		after(12*time.Second, again),
	)
	if m.syncing {
		t.Error("synced while the file was still changing")
	}
	if m = update(t, m, after(13*time.Second, again)); !m.syncing {
		t.Error("didn't sync after the last change")
	}
}

// A change during a sync may have come too late to be included.
func TestChangeWhileSyncing(t *testing.T) {
	m := update(t, idle(t),
		ctrlS,
		after(1*time.Second, edited),
		loadedMsg{files: edited, today: today},
		syncedMsg{},
		loadedMsg{files: edited, today: today},
	)
	if m.syncing {
		t.Fatal("still syncing")
	}
	if m = update(t, m, after(3*time.Second, edited)); !m.syncing {
		t.Error("didn't sync again")
	}
}

func TestSyncErrors(t *testing.T) {
	m := update(t, idle(t), ctrlS, syncedMsg{err: planner.ErrFileChanged})
	if m = update(t, m, after(2*time.Second, saved)); !m.syncing {
		t.Error("didn't retry soon after the file changed")
	}

	m = update(t, idle(t), ctrlS, syncedMsg{err: errors.New("no\nroute")}, loadedMsg{files: saved, today: today})
	if s := screen(m); !strings.Contains(s, "couldn't sync: no route") {
		t.Errorf("the error isn't shown:\n%s", s)
	}
	if m = update(t, m, after(59*time.Second, saved)); m.syncing {
		t.Error("retried early")
	}
	if m = update(t, m, after(60*time.Second, saved)); !m.syncing {
		t.Error("didn't retry")
	}

	m = update(t, idle(t), ctrlS, syncedMsg{err: planner.ErrNotLoggedIn})
	if s := screen(m); strings.Contains(s, "logged in") || strings.Contains(s, "couldn't") {
		t.Errorf("got:\n%s", s)
	}
}

func TestConflicts(t *testing.T) {
	changes := []planner.SyncedChange{
		{Kind: planner.KindTasks, Change: syncer.Change{Op: syncer.Copy}},
		{Kind: planner.KindTasks, Change: syncer.Change{Op: syncer.Update}},
	}
	m := update(t, idle(t), ctrlS, syncedMsg{changes: changes})
	if s := screen(m); !strings.Contains(s, "kept both: 1") {
		t.Errorf("got:\n%s", s)
	}
	// It has to still be there after the next sync, which comes soon after.
	m = update(t, m, ctrlS, syncedMsg{})
	m = update(t, m, clearMessageMsg{m.message.seq})
	if s := screen(m); !strings.Contains(s, "kept both: 1") {
		t.Errorf("got:\n%s", s)
	}
}

func TestInvalidFile(t *testing.T) {
	m := update(t, idle(t),
		withEvents(t, loadedMsg{files: saved, today: today, tasks: []todotxt.Task{todotxt.ParseTask("Old task")}}, "2026-12-25 Christmas\n"),
		loadedMsg{files: edited, today: today, tasks: []todotxt.Task{todotxt.ParseTask("New task")}, eventsErr: errors.New("line 2 is invalid")},
	)
	s := screen(m) + screen(update(t, m, press("tab")))
	for _, want := range []string{"New task", "Christmas", "line 2 is invalid"} {
		if !strings.Contains(s, want) {
			t.Errorf("%q isn't shown:\n%s", want, s)
		}
	}
}

func TestDateChange(t *testing.T) {
	m := idle(t)
	m.nextSync = start.AddDate(1, 0, 0)
	if m = update(t, m, after(11*time.Hour, saved)); m.loading {
		t.Error("loaded on the same date")
	}
	if m = update(t, m, after(12*time.Hour, saved)); !m.loading {
		t.Error("didn't load on the next date")
	}
}

func TestView(t *testing.T) {
	long := strings.Repeat("word ", 30) + "end"
	msg := withEvents(t, loadedMsg{
		files: saved,
		today: today,
		tasks: []todotxt.Task{
			todotxt.ParseTask("(A) 2026-12-01 Call Mom +Family due:2026-12-20 id:abc"),
			todotxt.ParseTask("Clear \x1b[2J" + long),
			todotxt.ParseTask("Wrap gifts due:2026-12-24"),
		},
	}, `2026-12-19..2026-12-23 Conference
2026-12-20 22:00..2026-12-21 13:00 Night shift
2026-12-22 10:30-11:00 Team sync loc:"Room 1"
2026-12-23 09:00 Dentist status:cancelled
`)
	m := update(t, idle(t), tea.WindowSizeMsg{Width: 100, Height: 30}, msg)
	views := map[string][]string{
		"tasks": {
			"Calendar  Tasks  Events", "3 open · 1 overdue",
			"Priority A · 1", "› ☐  Call Mom +Family", "Late · Dec 20",
			"No priority · 2", "Clear", "end", "Wrap gifts", "Thu, Dec 24",
		},
		"events": {
			"Next 30 days", "Today · Mon, Dec 21", "› Until Dec 23        Conference", "Until Dec 21 13:00  Night shift",
			"Tomorrow · Tue, Dec 22", "10:30–11:00  Team sync Room 1", "09:00  Dentist", "Dentist cancelled",
		},
		"calendar": {
			"December 2026", "Mon", "Sun", " 21 ", "☐ Call Mom", "22:00 Night", "until 13:00", "10:30 Team", "☐ Wrap gifts",
		},
	}
	for _, view := range []string{"tasks", "events", "calendar"} {
		s := screen(m)
		for _, want := range views[view] {
			if !strings.Contains(s, want) {
				t.Errorf("%s: %q isn't shown:\n%s", view, want, s)
			}
		}
		if strings.Contains(m.View().Content, "\x1b[2J") || strings.Contains(s, "id:abc") || strings.Contains(s, "due:") {
			t.Errorf("%s: shows what it shouldn't:\n%s", view, s)
		}
		m = update(t, m, press("tab"))
	}

	// Narrow terminals have a list of the days in the month.
	m = update(t, m, press("tab"), press("tab"), tea.WindowSizeMsg{Width: 40, Height: 30})
	s := screen(m)
	for _, want := range []string{" Today · Mon, Dec 21 ", "Tue, Dec 22", "10:30–11:00  Team sync", "☐  Wrap gifts"} {
		if !strings.Contains(s, want) {
			t.Errorf("narrow: %q isn't shown:\n%s", want, s)
		}
	}
	if strings.Contains(s, "Nov") || strings.Contains(s, "Dec 1 ") {
		t.Errorf("narrow: shows days without anything on them:\n%s", s)
	}
}

func TestCalendarKeys(t *testing.T) {
	m := update(t, idle(t), press("tab"), press("tab")) // to the calendar
	for _, step := range []struct {
		keys []string
		want string // the selected day
	}{
		{[]string{"l"}, "2026-12-22"},
		{[]string{"j", "j"}, "2027-01-05"},
		{[]string{"h", "k"}, "2026-12-28"},
		{[]string{"t"}, "2026-12-21"},
		{[]string{"b"}, "2026-11-21"},
		{[]string{"f", "f", "f"}, "2027-02-21"},
	} {
		for _, k := range step.keys {
			m = update(t, m, press(k))
		}
		if got := planner.FormatDate(m.day); got != step.want {
			t.Errorf("after %v, selected %s, want %s", step.keys, got, step.want)
		}
	}
	if s := screen(m); !strings.Contains(s, "February 2027") {
		t.Errorf("doesn't show the month of the selected day:\n%s", s)
	}
	if got := planner.FormatDate(datepicker.AddMonths(time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC), 1)); got != "2027-02-28" {
		t.Errorf("a month after Jan 31 is %s", got)
	}

	// New events start on the selected day.
	m = update(t, m, press("n"))
	if m.form == nil || m.focus != paneCalendar || m.form.input.Value() != "2027-02-21 " {
		t.Errorf("got form %+v", m.form)
	}
}

func TestFits(t *testing.T) {
	msg := loadedMsg{files: saved, today: today, tasksErr: errors.New(strings.Repeat("long error ", 30))}
	for range 50 {
		msg.tasks = append(msg.tasks, todotxt.ParseTask(strings.Repeat("task ", 20)))
	}
	for _, size := range []tea.WindowSizeMsg{{Width: 200, Height: 50}, {Width: 81, Height: 24}, {Width: 40, Height: 12}, {Width: 1, Height: 1}} {
		m := update(t, idle(t), msg, size)
		for range 2 {
			w, h := lipgloss.Size(m.View().Content)
			if size.Height > 1 && (w > size.Width || h != size.Height) {
				t.Errorf("terminal is %dx%d, but the view is %dx%d", size.Width, size.Height, w, h)
			}
			m = update(t, m, press("?"))
		}
	}
}

func TestLoad(t *testing.T) {
	t.Chdir(t.TempDir())
	if msg := load().(loadedMsg); len(msg.missing) != 2 {
		t.Errorf("got missing files %v, want both", msg.missing)
	}
	date := planner.Today()
	for name, content := range map[string]string{
		planner.TasksFile:  "none\nlater due:2027-02-01\n(B) b\nx done\nsooner due:2027-01-01\n(A) a\n",
		planner.EventsFile: planner.FormatDate(date) + " Standup every:day\n" + planner.FormatDate(date.AddDate(0, 0, eventDays)) + " Too late\n",
	} {
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	msg := load().(loadedMsg)
	if msg.tasksErr != nil || msg.eventsErr != nil {
		t.Fatal(msg.tasksErr, msg.eventsErr)
	}
	var tasks []string
	for _, task := range msg.tasks {
		tasks = append(tasks, task.Description)
	}
	if got, want := strings.Join(tasks, " "), "a b sooner later none done"; got != want {
		t.Errorf("got tasks %q, want %q", got, want)
	}
	if len(msg.events) != eventDays {
		t.Errorf("got %d events, want %d", len(msg.events), eventDays)
	}
	if msg.files != stampFiles() || msg.files == (fileStamps{}) {
		t.Errorf("got stamps %v", msg.files)
	}
}
