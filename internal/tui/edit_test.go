package tui

import (
	"errors"
	"maps"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/theme"
)

// inForm returns a model with a new item in the editor, after typing text. In the
// calendar, that's an event for today.
func inForm(t *testing.T, mode mode, text string) model {
	t.Helper()
	m := update(t, idle(t), load())
	if m.mode != mode {
		m = update(t, m, press("shift+tab"))
	}
	return typeText(t, run(t, m, press("n")), text)
}

// checkLine checks the line in the form, with "|" for the cursor.
func checkLine(t *testing.T, m model, want string) {
	t.Helper()
	if m.focus != focusEditor {
		t.Fatalf("not in the editor:\n%s", screen(m))
	}
	line, cursor := m.form.input.Value(), m.form.input.Position()
	if got := line[:cursor] + "|" + line[cursor:]; got != want {
		t.Errorf("got line %q, want %q", got, want)
	}
}

func day(days int) string { return planner.FormatDate(planner.Today().AddDate(0, 0, days)) }

func TestAddTask(t *testing.T) {
	inDir(t, "Existing\n", "")
	// Letters that are keys elsewhere are typed here.
	m := inForm(t, modeList, "(B) qa? +Rare due:20")
	m = run(t, m, enter)
	if s := screen(m); !strings.Contains(s, "invalid date") || !strings.Contains(s, "qa? +Rare") {
		t.Fatalf("the error or text isn't shown:\n%s", s)
	}
	if got := readTasks(t); got != "Existing\n" {
		t.Errorf("saved an invalid task: %q", got)
	}
	m = run(t, typeText(t, m, "26-12-24"), enter)
	if m.form.isDraft() || m.form.input.Value() != "" {
		t.Fatalf("still there after saving:\n%s", screen(m))
	}
	if got, want := readTasks(t), "Existing\n(B) "+day(0)+" qa? +Rare due:2026-12-24\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	m = update(t, m, load())
	if got := selected(m); got != "qa?" {
		t.Errorf("selected %q, want the new task", got)
	}
}

func TestAddNothing(t *testing.T) {
	inDir(t, "", "")
	for _, p := range []mode{modeList, modeCalendar} {
		m := run(t, inForm(t, p, ""), enter)
		if s := screen(m); m.focus != focusEditor || !strings.Contains(s, "can't be empty") {
			t.Errorf("got:\n%s", s)
		}
		if m = update(t, m, esc); m.focus != focusMain || m.form.input.Value() != "" {
			t.Error("still in the editor")
		}
	}
}

func TestEditTask(t *testing.T) {
	const before = "(A) First id:1\n(C) 2026-12-01 Second due:2099-12-24 id:2\n"
	inDir(t, before, "")
	m := run(t, update(t, idle(t), load()), press("e"))
	checkLine(t, m, "(C) 2026-12-01 Second due:2099-12-24|")
	if s := screen(m); !strings.Contains(s, "Edit task") || !strings.Contains(s, "ok · pri C · due 2099-12-24") {
		t.Errorf("got:\n%s", s)
	}
	if closed := run(t, m, enter); closed.focus != focusMain || closed.message.text != "" || readTasks(t) != before {
		t.Error("saved without a change")
	}
	m = typeText(t, m, " try")

	// It changes elsewhere in the meantime.
	if err := os.WriteFile(planner.TasksFile, []byte("(A) First id:1\n(C) 2026-12-01 Other id:2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m = run(t, update(t, m, load()), ctrlS)
	if s := screen(m); !strings.Contains(s, "Other") || !strings.Contains(s, "2099-12-24 try") {
		t.Fatalf("doesn't show both versions:\n%s", s)
	}
	if got := readTasks(t); !strings.Contains(got, "Other") {
		t.Errorf("replaced a change that the user hadn't seen: %q", got)
	}
	run(t, m, ctrlS)
	if got, want := readTasks(t), "(A) First id:1\n(C) 2026-12-01 Second due:2099-12-24 try id:2\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestAddEvent(t *testing.T) {
	inDir(t, "", "")
	m := inForm(t, modeCalendar, "9:00 Standup")
	if s := screen(m); !strings.Contains(s, "want HH:MM") && !strings.Contains(s, "invalid time") {
		t.Errorf("accepted an invalid time:\n%s", s)
	}
	m = run(t, inForm(t, modeCalendar, `09:00-09:15 Standup every:2d`), enter)
	if m.message.text != "" {
		t.Fatal("saved an invalid rule")
	}
	m = run(t, typeText(t, m, "ays"), enter)
	if m.message.text != "Event added" {
		t.Fatalf("didn't save:\n%s", screen(m))
	}
	if got, want := read(t, planner.EventsFile), day(0)+" 09:00-09:15 Standup every:2days\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if m = update(t, m, load()); selected(m) != "Standup" {
		t.Errorf("the new event isn't selected:\n%s", screen(m))
	}
}

func TestEditEvent(t *testing.T) {
	rent := day(-7) + " 09:00 Rent every:month on:-1fri id:1\n"
	inDir(t, "", day(-6)+" Gym every:day id:2\n"+rent)
	m := run(t, update(t, idle(t), load(), down, down), press("e"))
	if s := screen(m); !strings.Contains(s, "all its repeats") || !strings.Contains(s, "all day · every day") {
		t.Fatalf("got:\n%s", s)
	}
	m = update(t, run(t, m, press(" "), press("!"), ctrlS), load())
	if got, want := read(t, planner.EventsFile), day(-6)+" Gym every:day ! id:2\n"+rent; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	// The same occurrence is still selected.
	if got := m.items[m.selected].Event; got.Description != "Gym !" || planner.DaysBetween(planner.Today(), got.Start) != 2 {
		t.Errorf("selected %s on %v", got.Description, got.Start)
	}
}

func TestEventOutsideView(t *testing.T) {
	inDir(t, "", "")
	m := inForm(t, modeList, "")
	m = update(t, run(t, update(t, m, tea.PasteMsg{Content: day(366) + " Dentist"}), ctrlS), load())
	if s := screen(m); !strings.Contains(s, "isn't in the next 30 days: Dentist") {
		t.Errorf("got:\n%s", s)
	}
	if s := screen(update(t, m, down)); strings.Contains(s, "Dentist") {
		t.Errorf("the notice is still there:\n%s", s)
	}
}

func TestPickName(t *testing.T) {
	inDir(t, "A +Family\nB +Family\nC +Fallback @phone\n", day(0)+" D +Offices\n")
	m := inForm(t, modeList, "Call +")
	if s := screen(m); !strings.Contains(s, "› Family") || !strings.Contains(s, "2 items") || !strings.Contains(s, "Offices") || strings.Contains(s, "phone  1") {
		t.Fatalf("got:\n%s", s)
	}
	checkLine(t, run(t, m, down, enter), "Call +Fallback |")
	checkLine(t, run(t, m, down, down, down, enter), "Call +Family |")

	// It has those that start with it before those that contain it.
	m = typeText(t, m, "f")
	if c := m.form.picker.choices; len(c) != 3 || c[2].Name != "Offices" {
		t.Errorf("got %+v", c)
	}
	checkLine(t, run(t, m, press("tab")), "Call +Family |")

	// Enter picks a name that's typed in full, and only saves after that.
	before := readTasks(t)
	full := inForm(t, modeList, "Call +Family")
	typed := run(t, full, enter)
	checkLine(t, typed, "Call +Family |")
	if got := readTasks(t); got != before {
		t.Errorf("enter saved while the picker was open: %q", got)
	}
	// Ctrl+s is only for saving.
	if saved := run(t, full, ctrlS); saved.form.isDraft() || !strings.Contains(readTasks(t), "Call +Family\n") {
		t.Errorf("ctrl+s didn't save: %q", readTasks(t))
	}

	// A new name can be typed, also if it's the start of another.
	checkLine(t, typeText(t, m, "un "), "Call +fun |")
	m = update(t, m, esc)
	if !m.form.isDraft() || m.form.picker != nil {
		t.Fatal("esc didn't only close the picker")
	}
	if m = typeText(t, m, "a"); m.form.picker != nil {
		t.Error("opened again for the same word")
	}
	if m = run(t, m, enter); m.form.isDraft() || !strings.Contains(readTasks(t), "Call +fa\n") {
		t.Errorf("got %q", readTasks(t))
	}

	// Moving through the line doesn't open it.
	m = update(t, inForm(t, modeList, "Call +Family now"), tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModAlt}, tea.KeyPressMsg{Code: tea.KeyLeft})
	checkLine(t, m, "Call +Family| now")
	if m.form.picker != nil {
		t.Error("opened by moving")
	}
	if m = typeText(t, m, "x"); m.form.picker != nil {
		t.Error("open without a match")
	}
}

func TestPickDate(t *testing.T) {
	inDir(t, "", "")
	m := inForm(t, modeList, "Call due:")
	if s := screen(m); !strings.Contains(s, planner.Today().Format("January 2006")) || !strings.Contains(s, "± 1 week") {
		t.Fatalf("got:\n%s", s)
	}
	checkLine(t, run(t, m, enter), "Call due:"+day(0)+" |")
	checkLine(t, run(t, m, press("T"), enter), "Call due:"+day(1)+" |")
	checkLine(t, run(t, m, press("w"), right, down, enter), "Call due:"+day(15)+" |")
	checkLine(t, run(t, m, press("x")), "Call |")
	if closed := update(t, m, esc); !closed.form.isDraft() || closed.form.picker != nil {
		t.Error("esc didn't only close the calendar")
	}

	// Digits are for the line, which the calendar follows.
	m = typeText(t, m, "2027-02-0")
	if m = typeText(t, m, "3"); !strings.Contains(screen(m), "February 2027") {
		t.Errorf("got:\n%s", screen(m))
	}
	m = run(t, m, enter)
	checkLine(t, m, "Call due:2027-02-03 |")
	if got := readTasks(t); got != "" {
		t.Errorf("enter saved while the calendar was open: %q", got)
	}
	if m = run(t, m, enter); m.form.isDraft() || !strings.Contains(readTasks(t), "Call due:2027-02-03\n") {
		t.Errorf("enter didn't save a date that was typed: %q", readTasks(t))
	}

	// One that isn't finished is kept, and not replaced by today.
	for _, k := range []tea.KeyPressMsg{enter, press("tab")} {
		m = run(t, inForm(t, modeList, "Call due:2027-02"), k)
		checkLine(t, m, "Call due:2027-02|")
		if m.form.picker != nil || m.form.err != nil {
			t.Errorf("%s didn't only close the calendar", k)
		}
		shows(t, m, "invalid date")
	}

	// There's never a second one.
	checkLine(t, run(t, inForm(t, modeList, "Call due:2027-02-03 Mom due:"), press("t"), enter), "Call Mom due:"+day(0)+" |")
}

func TestMenu(t *testing.T) {
	inDir(t, "A +Family\n", "")
	m := inForm(t, modeList, "Call /")
	for _, want := range []string{"Due date", "Priority", "Project", "Context"} {
		if s := screen(m); !strings.Contains(s, want) {
			t.Errorf("%q isn't shown:\n%s", want, s)
		}
	}
	checkLine(t, run(t, m, enter, press("t"), enter), "Call due:"+day(0)+" |")
	checkLine(t, run(t, typeText(t, m, "proj"), enter, enter), "Call +Family |")
	checkLine(t, run(t, typeText(t, m, "pri"), enter, down, enter), "(B) |Call ")
	// Closing what it opened leaves nothing behind.
	checkLine(t, run(t, m, enter, esc), "Call |")

	// It changes a value that's there.
	m = run(t, typeText(t, inForm(t, modeList, "(C) Call due:2027-02-03 "), "/due"), enter)
	checkLine(t, m, "(C) Call due:2027-02-03| ")
	checkLine(t, run(t, m, right, enter), "(C) Call due:2027-02-04 |")
	checkLine(t, typeText(t, m, "2028"), "(C) Call due:2028| ")
	m = run(t, typeText(t, update(t, m, esc), "/pri"), enter)
	if c := m.form.picker; c == nil || c.choices[c.selected].Name != "C" {
		t.Fatalf("got picker %+v", c)
	}
	checkLine(t, run(t, m, press("a"), enter), "(A) |Call due:2027-02-03 ")

	// It's only for the start of a word.
	for _, text := range []string{"See https://", "and/", "/nothing"} {
		if m := inForm(t, modeList, text); m.form.picker != nil {
			t.Errorf("%q opened it", text)
		}
	}
}

func TestEventPickers(t *testing.T) {
	inDir(t, "", day(3)+" 22:00.."+day(4)+" 02:00 Party every:month on:-1fri\n")
	m := run(t, update(t, idle(t), load()), press("e"))
	m = typeText(t, m, " /")
	moved := run(t, typeText(t, m, "start"), enter, down, enter)
	checkLine(t, moved, day(10)+" |22:00.."+day(11)+" 02:00 Party every:month on:-1fri ")
	// An event always has a start.
	if s := screen(run(t, typeText(t, m, "start"), enter)); strings.Contains(s, "clear") {
		t.Errorf("offers to clear it:\n%s", s)
	}

	repeats := run(t, typeText(t, m, "repeats"), enter)
	if s := screen(repeats); !strings.Contains(s, "› Every month") {
		t.Fatalf("got:\n%s", s)
	}
	checkLine(t, run(t, repeats, down, enter), day(3)+" 22:00.."+day(4)+" 02:00 Party every:year |")
	checkLine(t, run(t, repeats, down, down, enter), day(3)+" 22:00.."+day(4)+" 02:00 Party |")
	checkLine(t, typeText(t, run(t, typeText(t, m, "loc"), enter), "Room 4"),
		day(3)+" 22:00.."+day(4)+` 02:00 Party every:month on:-1fri loc:"Room 4|"`)
}

func TestLineColors(t *testing.T) {
	inDir(t, "", "")
	for _, isDark := range []bool{true, false} {
		m := update(t, inForm(t, modeList, "(B) Call +Family @phone due:2026-12-24 k:v "), tea.BackgroundColorMsg{Color: lipgloss.Color("#FFFFFF")})
		if isDark {
			m = update(t, m, tea.BackgroundColorMsg{Color: lipgloss.Color("#000000")})
		}
		view := m.form.input.View()
		seen := make(map[string]string)
		for kind, word := range map[planner.LineKind]string{
			planner.LinePriority: "(B)", planner.LineProject: "+Family", planner.LineContext: "@phone",
			planner.LineDate: "due:2026-12-24", planner.LineTag: "k:v",
		} {
			styled := newStyles(theme.Default().Tokens(isDark)).line[kind].Render(word)
			if !strings.Contains(view, styled) {
				t.Errorf("dark %v: %q isn't in its color: %q", isDark, word, view)
			}
			color := strings.Split(styled, word)[0]
			if other, exists := seen[color]; exists {
				t.Errorf("dark %v: %q looks like %q", isDark, word, other)
			}
			seen[color] = word
		}
	}
}

func TestFormHelp(t *testing.T) {
	inDir(t, "", "")
	m := inForm(t, modeList, "")
	shows(t, m, "LIST   tab focus list • shift+tab mode • enter save • esc back • / add • ctrl+g help")
	shows(t, m, "e.g. (B) Call Mom")
	ctrlG := press("ctrl+g")
	full := update(t, m, ctrlG)
	for _, want := range []string{"delete word", "@ context"} {
		shows(t, full, want)
	}
	checkLine(t, typeText(t, full, "?"), "?|") // it's for typing here
	if s := screen(update(t, full, ctrlG)); strings.Contains(s, "delete word") {
		t.Errorf("still shows all of the help:\n%s", s)
	}
	shows(t, typeText(t, m, "Call"), "esc discard")
	shows(t, typeText(t, m, "/"), "enter pick • ↑/↓ choose • esc close")
	shows(t, typeText(t, m, "due:"), "LIST   enter pick • esc close")
}

// The line stays where it is when a picker opens.
func TestFormStays(t *testing.T) {
	inDir(t, "", "")
	m := update(t, inForm(t, modeList, "Call"), tea.WindowSizeMsg{Width: 100, Height: 40})
	at := func(m model) int { return strings.Count(strings.Split(screen(m), "::: Call")[0], "\n") }
	if a, b := at(m), at(typeText(t, m, " due:")); a != b {
		t.Errorf("moved from line %d to %d", a, b)
	}
}

// What a new line is for depends on how it starts.
func TestTaskOrEvent(t *testing.T) {
	inDir(t, "", "")
	m := update(t, inForm(t, modeList, "Call"), tea.WindowSizeMsg{Width: 140, Height: 40})
	shows(t, m, "New task ─")
	shows(t, typeText(t, m, " /"), "Event date")
	m = run(t, typeText(t, m, " /event"), enter, enter)
	checkLine(t, m, day(0)+" |Call ")
	shows(t, m, "New event ─")
	run(t, m, enter)
	if got, want := read(t, planner.EventsFile), day(0)+" Call\n"; got != want || readTasks(t) != "" {
		t.Errorf("got events %q and tasks %q, want events %q", got, readTasks(t), want)
	}
}

func TestDraft(t *testing.T) {
	inDir(t, "One id:1\nTwo id:2\n", "")
	m := inForm(t, modeList, "Buy milk")
	kept := func(m model) {
		t.Helper()
		if got := m.form.input.Value(); got != "Buy milk" {
			t.Errorf("the editor has %q:\n%s", got, screen(m))
		}
	}
	kept(update(t, m, press("shift+tab"), load(), press("shift+tab")))
	m = update(t, m, press("tab"))
	shows(t, m, "::: Buy milk")
	kept(m)
	kept(update(t, m, down, load(), press("shift+tab")))
	kept(update(t, m, tea.PasteMsg{Content: "pasted"}))
	checkLine(t, update(t, m, press("n")), "Buy milk|")
	back := update(t, m, press("e"))
	checkLine(t, back, "Buy milk|")
	shows(t, back, "Save or discard this first")

	// The files can go missing, which has to wait.
	missing := update(t, m, loadedMsg{today: today, missing: []string{planner.TasksFile}})
	kept(missing)
	if missing.asksToCreate() || !update(t, missing, press("tab"), esc).asksToCreate() {
		t.Error("didn't ask to create the files after the draft")
	}

	if m = update(t, m, press("tab"), esc); m.focus != focusMain || m.form.isDraft() {
		t.Error("didn't discard it")
	}
	// An item that isn't changed isn't a draft.
	m = update(t, m, press("e"), press("tab"), down, press("e"))
	checkLine(t, m, "Two|")
}

func TestFormAndCreateFit(t *testing.T) {
	inDir(t, "A +"+strings.Repeat("long", 30)+"\n", "")
	long := strings.Repeat("task ", 50)
	failed := savedMsg{err: errors.New(strings.Repeat("long error ", 50))}
	models := map[string]model{
		"task":   inForm(t, modeList, long),
		"failed": update(t, inForm(t, modeList, long), failed),
		"event":  inForm(t, modeCalendar, "Party"),
		"date":   inForm(t, modeList, long+"due:"),
		"menu":   inForm(t, modeCalendar, "/"),
		"name":   inForm(t, modeList, long+"+"),
		"create": update(t, idle(t), loadedMsg{today: today, missing: []string{planner.TasksFile}, dir: "/" + strings.Repeat("long/", 40)}),
	}
	for name, m := range maps.Clone(models) {
		if name != "create" {
			withHelp := fork(m)
			withHelp.help.ShowAll = true
			models[name+" with help"] = withHelp
		}
	}
	for name, m := range models {
		for _, size := range []tea.WindowSizeMsg{{Width: 200, Height: 50}, {Width: 81, Height: 24}, {Width: 40, Height: 12}, {Width: 30, Height: 9}, {Width: 1, Height: 1}} {
			m = update(t, m, size)
			w, h := lipgloss.Size(m.View().Content)
			if size.Height > 1 && (w > size.Width || h != size.Height) {
				t.Errorf("%s: terminal is %dx%d, but the view is %dx%d", name, size.Width, size.Height, w, h)
			}
			if size.Height < 9 || name == "create" || strings.HasPrefix(name, "failed") {
				continue
			}
			// What's written and picked is always visible, and so are the keys.
			s := screen(m)
			if !strings.Contains(s, ":::") || !strings.Contains(s, "enter ") && !strings.Contains(s, "ctrl+g help") || strings.HasPrefix(name, "date") && !strings.Contains(s, "due:") ||
				strings.HasPrefix(name, "date") && !strings.Contains(s, planner.Today().Format("2006")) || strings.HasPrefix(name, "menu") && !strings.Contains(s, "Start date") {
				t.Errorf("%s: something is missing in %dx%d:\n%s", name, size.Width, size.Height, s)
			}
		}
	}
}
