package calendartxt_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"joelw.dev/planner/calendartxt"
)

func TestSplit(t *testing.T) {
	type part = calendartxt.Part
	tests := []struct {
		line string
		want []part
	}{
		{"", nil},
		{`2026-12-21 09:00-12:00 Review +Launch @office loc:"Room 4, 2nd" every:week k:v`, []part{
			{calendartxt.PartTime, "", "2026-12-21", 0, 10},
			{calendartxt.PartTime, "", "09:00-12:00", 11, 22},
			{calendartxt.PartWord, "", "Review", 23, 29},
			{calendartxt.PartProject, "", "Launch", 30, 37},
			{calendartxt.PartContext, "", "office", 38, 45},
			{calendartxt.PartAttribute, "loc", "Room 4, 2nd", 46, 63},
			{calendartxt.PartAttribute, "every", "week", 64, 74},
			{calendartxt.PartTag, "k", "v", 75, 78},
		}},
		{"2026-12-21 09:00..2026-12-22 17:00 Trip", []part{
			{calendartxt.PartTime, "", "2026-12-21", 0, 10},
			{calendartxt.PartTime, "", "09:00..2026-12-22", 11, 28},
			{calendartxt.PartTime, "", "17:00", 29, 34},
			{calendartxt.PartWord, "", "Trip", 35, 39},
		}},
		// These are unfinished.
		{"2026-12-2", []part{{calendartxt.PartWord, "", "2026-12-2", 0, 9}}},
		{"2026-12-21 9:0", []part{{calendartxt.PartTime, "", "2026-12-21", 0, 10}, {calendartxt.PartTime, "", "9:0", 11, 14}}},
		{`2026-12-21 A loc:"Room 4 +B`, []part{
			{calendartxt.PartTime, "", "2026-12-21", 0, 10},
			{calendartxt.PartWord, "", "A", 11, 12},
			{calendartxt.PartAttribute, "loc", "Room 4 +B", 13, 27},
		}},
	}
	for _, test := range tests {
		if got := calendartxt.Split(test.line); !reflect.DeepEqual(got, test.want) {
			t.Errorf("%q:\n got %+v\nwant %+v", test.line, got, test.want)
		}
	}
}

func FuzzSplit(f *testing.F) {
	for _, line := range []string{
		`2026-12-21 09:00-12:00 Review +Launch @office loc:"Room 4, 2nd" every:week k:v`,
		"2026-12-21 09:00..2026-12-22 17:00 Trip", "2026-12-21..2026-12-22 10:00 A", `2026-12-21 A loc:"x`, `2026-12-21 A k:"b c`,
	} {
		f.Add(line)
	}
	f.Fuzz(func(t *testing.T, line string) {
		var words, projects, contexts []string
		end := 0
		for _, p := range calendartxt.Split(line) {
			if p.Start < end || p.End <= p.Start || strings.TrimSpace(line[end:p.Start]) != "" {
				t.Fatalf("%q: bad place %+v after %d", line, p, end)
			}
			end = p.End
			switch p.Kind {
			case calendartxt.PartWord:
				words = append(words, p.Value)
			case calendartxt.PartProject:
				projects = append(projects, p.Value)
			case calendartxt.PartContext:
				contexts = append(contexts, p.Value)
			}
		}
		if strings.TrimSpace(line[end:]) != "" {
			t.Fatalf("%q: nothing after %d", line, end)
		}
		e, err := calendartxt.ParseEvent(line, time.UTC)
		if err != nil {
			return
		}
		if strings.Join(words, " ") != e.Description || !reflect.DeepEqual(projects, e.Projects) || !reflect.DeepEqual(contexts, e.Contexts) {
			t.Errorf("%q: got %q %q %q, want %+v", line, words, projects, contexts, e)
		}
	})
}
