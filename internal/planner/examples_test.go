package planner

import (
	"slices"
	"strings"
	"testing"
	"time"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/todotxt"
)

func TestInitFileExamples(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, name := range []string{TasksFile, EventsFile} {
		if added, err := InitFile(name, true); err != nil || !added {
			t.Fatalf("InitFile(%s) = %v, %v, want true, nil", name, added, err)
		}
	}
	tasks, err := LoadTasks()
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) == 0 {
		t.Error("no example tasks")
	}
	events, err := LoadEvents()
	if err != nil {
		t.Fatal(err)
	}
	if len(events) == 0 {
		t.Error("no example events")
	}
}

func TestExamples(t *testing.T) {
	// The end of a month and year, and a leap day, move the dates the most.
	for _, today := range []string{"2026-12-21", "2026-12-31", "2028-02-29"} {
		t.Run(today, func(t *testing.T) {
			date, err := time.Parse(time.DateOnly, today)
			if err != nil {
				t.Fatal(err)
			}

			tasks, err := todotxt.Parse(strings.NewReader(exampleTasks(date)))
			if err != nil {
				t.Fatal(err)
			}
			if i := slices.IndexFunc(tasks, func(t todotxt.Task) bool { return !t.Done }); i < 0 {
				t.Error("no open tasks")
			}
			if !slices.ContainsFunc(tasks, func(t todotxt.Task) bool { return t.Done }) {
				t.Error("no done tasks")
			}
			for _, task := range tasks {
				if _, hasDue := task.Tags["due"]; hasDue {
					if _, ok := Due(task); !ok {
						t.Errorf("task %q has an invalid due date", task.Raw())
					}
				}
			}

			text := exampleEvents(date)
			events, err := calendartxt.Parse(strings.NewReader(text), time.Local)
			if err != nil {
				t.Fatal(err)
			}
			if err := calendartxt.Write(new(strings.Builder), events); err != nil {
				t.Errorf("examples can't be written: %v", err)
			}
			// Each event happens in the next few weeks, as shown by planner.
			shown := Occurrences(events, date, date.AddDate(0, 0, 30))
			for i, e := range events {
				if !slices.ContainsFunc(shown, func(o calendartxt.Occurrence) bool { return o.Index == i }) {
					t.Errorf("event %q doesn't happen in the next 30 days", e.Raw())
				}
			}
		})
	}
}
