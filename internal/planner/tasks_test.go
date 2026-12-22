package planner

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"joelw.dev/planner/todotxt"
)

func TestCompareTasks(t *testing.T) {
	const sorted = `(A) no date
(B) sooner due:2027-01-01
(B) later due:2027-02-01
(B) invalid date due:soon
(B) no date
(Z) lowest
no priority due:2026-01-01
no priority or date`
	tasks, err := todotxt.Parse(strings.NewReader(sorted))
	if err != nil {
		t.Fatal(err)
	}
	// Start from another order.
	slices.SortStableFunc(tasks, func(a, b todotxt.Task) int { return strings.Compare(b.Tags["due"], a.Tags["due"]) })
	slices.SortStableFunc(tasks, CompareTasks)
	var got []string
	for _, task := range tasks {
		got = append(got, task.Raw())
	}
	if got := strings.Join(got, "\n"); got != sorted {
		t.Errorf("got:\n%s\nwant:\n%s", got, sorted)
	}
}

func TestRewriteTask(t *testing.T) {
	for _, test := range []struct{ task, text, priority, due, want string }{
		{"(A) 2026-12-01 Call Mom id:a due:2026-12-20", "Call Dad", "b", "2026-12-21", "(B) 2026-12-01 Call Dad due:2026-12-21 id:a"},
		{"Call Mom due:2026-12-20 id:a", "Call Mom", "", "", "Call Mom id:a"},
		{"Call Mom due:2026-12-20 id:a", "Call Mom due:2026-12-25", "", "", "Call Mom due:2026-12-25 id:a"},
		{"Call Mom due:2026-12-20 id:a", "Call Mom due:2026-12-25", "", "2026-12-20", "Call Mom due:2026-12-20 id:a"},
		{"x 2026-12-02 2026-12-01 Call id:a", "Call @phone +Family  key:value", "", "", "x 2026-12-02 2026-12-01 Call @phone +Family key:value id:a"},
		{"Call id:a", "Call id:b", "", "", "Call id:a"},
		{"Call", "Call id:b", "", "", "Call"},
	} {
		task := todotxt.ParseTask(test.task)
		if err := RewriteTask(&task, test.text, test.priority, test.due); err != nil || task.Raw() != test.want {
			t.Errorf("%q: got %q, %v, want %q", test.task, task.Raw(), err, test.want)
		}
	}
	for _, text := range []string{" ", "x done", "(A) first", "2026-12-01 dated"} {
		task := todotxt.ParseTask("Call Mom")
		if err := RewriteTask(&task, text, "", ""); err == nil || task.Raw() != "Call Mom" {
			t.Errorf("%q: got %q, %v", text, task.Raw(), err)
		}
	}
}

func TestTaskWords(t *testing.T) {
	for text, want := range map[string]string{
		"(A) 2026-12-01 Call @phone Mom due:2026-12-20 id:a": "Call @phone Mom",
		"x 2026-12-02 2026-12-01 Call Mom due:soon":          "Call Mom due:soon",
	} {
		if got := TaskWords(todotxt.ParseTask(text)); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}

func TestUpdateTask(t *testing.T) {
	t.Chdir(t.TempDir())
	rename := func(t *todotxt.Task) error { return RewriteTask(t, "New", "", "") }
	for _, test := range []struct {
		name, seen, file, want string
		err                    error
	}{
		{"same", "Old id:1", "Other\nOld id:1\n", "Other\nNew id:1\n", nil},
		{"given an ID since", "Old  text", "Other id:2\nOld text id:1\n", "Other id:2\nNew id:1\n", nil},
		{"changed", "Old id:1", "Changed id:1\n", "Changed id:1\n", ErrItemChanged},
		{"removed", "Old id:1", "Old id:2\n", "Old id:2\n", ErrItemGone},
		{"changed without an ID", "Old", "Changed\n", "Changed\n", ErrItemGone},
	} {
		t.Run(test.name, func(t *testing.T) {
			writeFile(t, TasksFile, test.file)
			got, err := UpdateTask(todotxt.ParseTask(test.seen), rename)
			if !errors.Is(err, test.err) {
				t.Errorf("got error %v, want %v", err, test.err)
			}
			if err == ErrItemChanged && got.Description != "Changed" {
				t.Errorf("got task %q, want the current one", got.Raw())
			}
			checkFile(t, TasksFile, test.want)
		})
	}
}

func TestDeleteTask(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFile(t, TasksFile, "One id:1\nTwo id:2\n")
	if err := DeleteTask(todotxt.ParseTask("Old id:2")); !errors.Is(err, ErrItemChanged) {
		t.Errorf("got error %v, want ErrItemChanged", err)
	}
	checkFile(t, TasksFile, "One id:1\nTwo id:2\n")
	if err := DeleteTask(todotxt.ParseTask("Two")); err != nil {
		t.Error(err)
	}
	checkFile(t, TasksFile, "One id:1\n")
}
