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

func TestUpdateTask(t *testing.T) {
	t.Chdir(t.TempDir())
	rename := func(t *todotxt.Task) error { return SetTaskText(t, "New") }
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
