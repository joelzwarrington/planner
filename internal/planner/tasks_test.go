package planner

import (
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
