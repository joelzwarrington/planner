package planner

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/todotxt"
)

func TestAgenda(t *testing.T) {
	today := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	var tasks []todotxt.Task
	for _, line := range []string{
		"(A) Undated first", "Late due:2026-12-20", "Now due:2026-12-21", "Far due:2027-06-01", "Undated",
		"x 2026-12-01 Old due:2026-12-21",
	} {
		tasks = append(tasks, todotxt.ParseTask(line))
	}
	events, err := calendartxt.Parse(strings.NewReader(`2026-12-19..2026-12-22 Trip
2026-12-20 22:00..2026-12-21 13:00 Night
2026-12-21 09:00 Standup every:day count:2
`), time.Local)
	if err != nil {
		t.Fatal(err)
	}

	var got []string
	for _, g := range Agenda(tasks, Occurrences(events, today, today.AddDate(0, 0, 29)), today, time.Local) {
		var names []string
		for _, item := range g.Items {
			if item.Task != nil {
				names = append(names, item.Task.Description)
			} else {
				names = append(names, item.Event.Description)
			}
		}
		date := ""
		if g.Kind == AgendaDay {
			date = " " + FormatDate(g.Date)
		}
		got = append(got, fmt.Sprintf("%d%s: %s", g.Kind, date, strings.Join(names, ", ")))
	}
	want := `0: Late
1 2026-12-21: Trip, Night, Now, Standup
1 2026-12-22: Standup
1 2027-06-01: Far
2: Undated first, Undated
3: Old`
	if got := strings.Join(got, "\n"); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if groups := Agenda(nil, nil, today, time.Local); len(groups) != 0 {
		t.Errorf("got groups %v of nothing", groups)
	}
}

func TestAgendaByPriority(t *testing.T) {
	var tasks []todotxt.Task
	for _, line := range []string{
		"Undated", "x (A) 2026-12-01 Old", "(C) Low", "(A) Undated first", "Late due:2026-12-20", "(A) Far due:2027-06-01",
	} {
		tasks = append(tasks, todotxt.ParseTask(line))
	}
	slices.SortStableFunc(tasks, CompareTasks)
	today := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	events, err := calendartxt.Parse(strings.NewReader("2026-12-21 09:00 Standup every:day count:2\n"), time.Local)
	if err != nil {
		t.Fatal(err)
	}

	var got []string
	for _, g := range AgendaByPriority(tasks, Occurrences(events, today, today.AddDate(0, 0, 29))) {
		var names []string
		for _, item := range g.Items {
			if item.Task != nil {
				names = append(names, item.Task.Description)
			} else {
				names = append(names, item.Event.Description)
			}
		}
		priority := ""
		if g.Priority != todotxt.NoPriority {
			priority = " " + string(rune(g.Priority))
		}
		got = append(got, fmt.Sprintf("%d%s: %s", g.Kind, priority, strings.Join(names, ", ")))
	}
	want := `4 A: Far, Undated first
4 C: Low
4: Late, Undated
5: Standup, Standup
3: Old`
	if got := strings.Join(got, "\n"); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if groups := AgendaByPriority(nil, nil); len(groups) != 0 {
		t.Errorf("got groups %v of nothing", groups)
	}
}

func TestIsEventLine(t *testing.T) {
	for line, want := range map[string]bool{
		"":                          false,
		"Call Mom":                  false,
		"2026":                      false,
		"2026-":                     true, // it's still being written
		"2026-12-2":                 true,
		"2026-12-2 ":                false,
		"2026-12-24":                true,
		" 2026-12-24 Party":         true,
		"2026-12-24..2026-12-26 Go": true,
		"2026-12-24.. ":             true,
		"2026-goals":                false,
		"2026-2027 budget":          false,
		"3 apples":                  false,
		"(A) 2026-12-24 Call":       false,
	} {
		if got := IsEventLine(line); got != want {
			t.Errorf("%q: got %v, want %v", line, got, want)
		}
	}
}

// A new task becomes an event by adding a date to its start.
func TestNewLineStart(t *testing.T) {
	f := NewLine("3 apples /ev")
	if _, ok := f.SlotAt("3 apples", 1); ok {
		t.Error("the number at the start is taken for a date")
	}
	field := f.Fields[len(f.Fields)-1]
	line, cursor := f.Add("3 apples /ev", 9, 12, field)
	if want := FormatDate(Today()) + " 3 apples "; line != want {
		t.Fatalf("got %q, want %q", line, want)
	}
	if slot, ok := NewLine(line).SlotAt(line, cursor); !ok || slot.Field.Key != KeyStart {
		t.Errorf("got slot %+v at %d", slot, cursor)
	}
	if _, err := NewLine("Call start: now").Describe("Call start: now"); err != nil {
		t.Error(err)
	}
}
