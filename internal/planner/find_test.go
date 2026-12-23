package planner

import (
	"slices"
	"strings"
	"testing"
	"time"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/todotxt"
)

func TestSearchTasks(t *testing.T) {
	tasks, err := todotxt.Parse(strings.NewReader(`(A) 2026-12-01 Call the dentist @phone due:2026-12-24 id:abc
Call Mom +Family @phone
x 2026-12-19 2026-12-01 Email Élodie about the plants
`))
	if err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string][]int{
		"dentist":      {0},
		"DENTIST call": {0},
		"call":         {0, 1},
		"@phone mom":   {1},
		"dntst":        {0},
		"+fmly":        {1},
		"éld plnts":    {2},
		"ntst":         nil, // has to start the same
		"clmm":         nil, // has to be in one word
		"dntst mom":    nil,
		"abc":          nil,
		"@":            {0, 1},
		"?":            nil,
		" ":            nil,
	} {
		if got := SearchTasks(tasks, query); !slices.Equal(got, want) {
			t.Errorf("%q: got %v, want %v", query, got, want)
		}
	}
}

func TestSearchEvents(t *testing.T) {
	events, err := calendartxt.Parse(strings.NewReader(`2027-01-05 10:30 Sync +Launch every:tue id:sync loc:"Room 4"
2027-01-13 14:00 Sync, moved id:sync replaces:2027-01-12
2027-01-14 Rent
`), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string][]int{
		"sync":   {0}, // along with what replaces its occurrences
		"moved":  {1},
		"room 4": {0},
		"rnt":    {2},
	} {
		if got := SearchEvents(events, query); !slices.Equal(got, want) {
			t.Errorf("%q: got %v, want %v", query, got, want)
		}
	}
}
