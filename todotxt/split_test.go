package todotxt_test

import (
	"reflect"
	"strings"
	"testing"

	"joelw.dev/planner/todotxt"
)

func TestSplit(t *testing.T) {
	type part = todotxt.Part
	tests := []struct {
		line string
		want []part
	}{
		{"", nil},
		{"  ", nil},
		{"(B) 2026-12-01 Call  Mom +Family @phone due:2026-12-24", []part{
			{todotxt.PartPriority, "", "B", 0, 3},
			{todotxt.PartCreatedOn, "", "2026-12-01", 4, 14},
			{todotxt.PartWord, "", "Call", 15, 19},
			{todotxt.PartWord, "", "Mom", 21, 24},
			{todotxt.PartProject, "", "Family", 25, 32},
			{todotxt.PartContext, "", "phone", 33, 39},
			{todotxt.PartTag, "due", "2026-12-24", 40, 54},
		}},
		{"x 2026-12-02 2026-12-01 Done", []part{
			{todotxt.PartDone, "", "x", 0, 1},
			{todotxt.PartCompletedOn, "", "2026-12-02", 2, 12},
			{todotxt.PartCreatedOn, "", "2026-12-01", 13, 23},
			{todotxt.PartWord, "", "Done", 24, 28},
		}},
		// These are only fields once there's something after them.
		{"(B)", []part{{todotxt.PartWord, "", "(B)", 0, 3}}},
		{"(B) ", []part{{todotxt.PartPriority, "", "B", 0, 3}}},
		{" (B) Call", []part{{todotxt.PartWord, "", "(B)", 1, 4}, {todotxt.PartWord, "", "Call", 5, 9}}},
		{"é + due: https://a.b 10:30", []part{
			{todotxt.PartWord, "", "é", 0, 2},
			{todotxt.PartWord, "", "+", 3, 4},
			{todotxt.PartWord, "", "due:", 5, 9},
			{todotxt.PartWord, "", "https://a.b", 10, 21},
			{todotxt.PartWord, "", "10:30", 22, 27},
		}},
	}
	for _, test := range tests {
		if got := todotxt.Split(test.line); !reflect.DeepEqual(got, test.want) {
			t.Errorf("%q:\n got %+v\nwant %+v", test.line, got, test.want)
		}
	}
}

func FuzzSplit(f *testing.F) {
	for _, line := range []string{"(B) 2026-12-01 Call +Family @phone due:2026-12-24", "x 2026-12-02 2026-12-01 Done", "x (A) a", "(B) ", "x  y"} {
		f.Add(line)
	}
	f.Fuzz(func(t *testing.T, line string) {
		if strings.ContainsAny(line, "\r\n") {
			t.Skip()
		}
		task := todotxt.ParseTask(line)
		var words, projects, contexts []string
		var done, priority bool
		end := 0
		for _, p := range todotxt.Split(line) {
			if p.Start < end || p.End <= p.Start || strings.TrimSpace(line[end:p.Start]) != "" {
				t.Fatalf("%q: bad place %+v after %d", line, p, end)
			}
			end = p.End
			switch p.Kind {
			case todotxt.PartDone:
				done = true
			case todotxt.PartPriority:
				priority = true
			case todotxt.PartWord:
				words = append(words, p.Value)
			case todotxt.PartProject:
				projects = append(projects, p.Value)
			case todotxt.PartContext:
				contexts = append(contexts, p.Value)
			}
		}
		if strings.TrimSpace(line[end:]) != "" {
			t.Fatalf("%q: nothing after %d", line, end)
		}
		if strings.HasSuffix(line, " ") {
			return // the only case where they may differ
		}
		if done != task.Done || priority != (task.Priority != todotxt.NoPriority) || strings.Join(words, " ") != task.Description ||
			!reflect.DeepEqual(projects, task.Projects) || !reflect.DeepEqual(contexts, task.Contexts) {
			t.Errorf("%q: got %v %v %q %q %q, want %+v", line, done, priority, words, projects, contexts, task)
		}
	})
}
