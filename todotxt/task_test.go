package todotxt_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"joelw.dev/planner/todotxt"
)

func date(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// exported returns a copy of t with only its exported fields set, so parsed
// tasks can be compared with literals.
func exported(t todotxt.Task) todotxt.Task {
	tags := t.Tags
	if tags == nil {
		tags = map[string]string{}
	}
	return todotxt.Task{
		Done:        t.Done,
		Priority:    t.Priority,
		CompletedOn: t.CompletedOn,
		CreatedOn:   t.CreatedOn,
		Description: t.Description,
		Projects:    t.Projects,
		Contexts:    t.Contexts,
		Tags:        tags,
	}
}

func TestParseTask(t *testing.T) {
	tests := []struct {
		name string
		line string
		want todotxt.Task
	}{
		{"empty", "", todotxt.Task{}},
		{"description only", "Call Mom", todotxt.Task{Description: "Call Mom"}},
		{
			"all fields of an open task",
			"(A) 2026-12-21 Call Mom +Family @phone due:2026-12-24",
			todotxt.Task{
				Priority:    'A',
				CreatedOn:   date(2026, 12, 21),
				Description: "Call Mom",
				Projects:    []string{"Family"},
				Contexts:    []string{"phone"},
				Tags:        map[string]string{"due": "2026-12-24"},
			},
		},
		{
			"all leading fields of a completed task",
			"x (B) 2026-12-21 2026-12-01 Call Mom",
			todotxt.Task{
				Done:        true,
				Priority:    'B',
				CompletedOn: date(2026, 12, 21),
				CreatedOn:   date(2026, 12, 1),
				Description: "Call Mom",
			},
		},
		{
			"lone date on a completed task is its completion date",
			"x 2026-12-21 Call Mom",
			todotxt.Task{Done: true, CompletedOn: date(2026, 12, 21), Description: "Call Mom"},
		},
		{"completed without dates", "x Call Mom", todotxt.Task{Done: true, Description: "Call Mom"}},
		{"uppercase x", "X Call Mom", todotxt.Task{Description: "X Call Mom"}},
		{"word starting with x", "xylophone lesson", todotxt.Task{Description: "xylophone lesson"}},
		{"x alone", "x", todotxt.Task{Description: "x"}},
		{"lowercase priority", "(a) Call Mom", todotxt.Task{Description: "(a) Call Mom"}},
		{"priority without space", "(A)Call Mom", todotxt.Task{Description: "(A)Call Mom"}},
		{"priority not first", "Call (A) Mom", todotxt.Task{Description: "Call (A) Mom"}},
		{"priority alone", "(A)", todotxt.Task{Description: "(A)"}},
		{"impossible date", "2026-02-31 Call Mom", todotxt.Task{Description: "2026-02-31 Call Mom"}},
		{"date alone", "2026-12-21", todotxt.Task{Description: "2026-12-21"}},
		{
			"projects and contexts mid-sentence",
			"Email @bob about +Launch plans",
			todotxt.Task{
				Description: "Email about plans",
				Projects:    []string{"Launch"},
				Contexts:    []string{"bob"},
			},
		},
		{
			"multiple projects and contexts keep their order",
			"Plan +b +a @d @c",
			todotxt.Task{
				Description: "Plan",
				Projects:    []string{"b", "a"},
				Contexts:    []string{"d", "c"},
			},
		},
		{"signs that are not markers", "1 + 1 @ me@example.com", todotxt.Task{Description: "1 + 1 @ me@example.com"}},
		{
			"first of a repeated tag",
			"Pay rent due:1 due:2",
			todotxt.Task{Description: "Pay rent", Tags: map[string]string{"due": "1"}},
		},
		{
			"words that are not tags",
			"Note: :b a:b:c https://go.dev http://localhost:80",
			todotxt.Task{Description: "Note: :b a:b:c https://go.dev http://localhost:80"},
		},
		{
			"time is not a tag",
			"Meet at 10:30 due:2026-12-24",
			todotxt.Task{Description: "Meet at 10:30", Tags: map[string]string{"due": "2026-12-24"}},
		},
		{
			"tag key starting with a non-ASCII letter",
			"Pay échéance:demain",
			todotxt.Task{Description: "Pay", Tags: map[string]string{"échéance": "demain"}},
		},
		{"trailing newline", "Call Mom\r\n", todotxt.Task{Description: "Call Mom"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := exported(todotxt.ParseTask(tt.line))
			if want := exported(tt.want); !reflect.DeepEqual(got, want) {
				t.Errorf("ParseTask(%q)\n got %+v\nwant %+v", tt.line, got, want)
			}
		})
	}
}

func TestTaskRaw(t *testing.T) {
	tests := []struct {
		name string
		task todotxt.Task
		want string
	}{
		{"zero value", todotxt.Task{}, ""},
		{
			"every field",
			todotxt.Task{
				Done:        true,
				Priority:    'A',
				CompletedOn: date(2026, 12, 21),
				CreatedOn:   date(2026, 12, 1),
				Description: "Call Mom",
				Projects:    []string{"Family"},
				Contexts:    []string{"phone"},
				Tags:        map[string]string{"pri": "A", "due": "2026-12-24"},
			},
			"x (A) 2026-12-21 2026-12-01 Call Mom +Family @phone due:2026-12-24 pri:A",
		},
		{
			"completion date ignored on an open task",
			todotxt.Task{CompletedOn: date(2026, 12, 21), Description: "Call Mom"},
			"Call Mom",
		},
		{
			"creation date dropped without a completion date",
			todotxt.Task{Done: true, CreatedOn: date(2026, 12, 1), Description: "Call Mom"},
			"x Call Mom",
		},
		{"newline in description", todotxt.Task{Description: "Call\nMom"}, "Call Mom"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.task.Raw(); got != tt.want {
				t.Errorf("Raw() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestTaskRawAfterEdit(t *testing.T) {
	tests := []struct {
		name string
		line string
		edit func(*todotxt.Task)
		want string
	}{
		{
			"no edit",
			"Email  @bob about +Launch plans",
			func(*todotxt.Task) {},
			"Email  @bob about +Launch plans",
		},
		{
			"completing keeps the wording",
			"(A) 2026-12-01 Email @bob about +Launch plans",
			func(task *todotxt.Task) {
				task.Done = true
				task.CompletedOn = date(2026, 12, 21)
			},
			"x (A) 2026-12-21 2026-12-01 Email @bob about +Launch plans",
		},
		{
			"reopening keeps the wording",
			"x 2026-12-21 2026-12-01 Email @bob about +Launch plans",
			func(task *todotxt.Task) { task.Done = false },
			"2026-12-01 Email @bob about +Launch plans",
		},
		{
			"changing the priority keeps the wording",
			"(A) Email @bob about +Launch plans",
			func(task *todotxt.Task) { task.Priority = 'C' },
			"(C) Email @bob about +Launch plans",
		},
		{
			"changing the description",
			"Email @bob about +Launch plans",
			func(task *todotxt.Task) { task.Description = "Send plans" },
			"Send plans @bob +Launch",
		},
		{
			"adding a project",
			"Call Mom @phone",
			func(task *todotxt.Task) { task.Projects = append(task.Projects, "Family") },
			"Call Mom @phone +Family",
		},
		{
			"changing a tag keeps other words in place",
			"Email @bob due:2026-12-24 about +Launch plans",
			func(task *todotxt.Task) { task.Tags["due"] = "2026-12-25" },
			"Email @bob due:2026-12-25 about +Launch plans",
		},
		{
			"adding a tag keeps other words in place",
			"Email @bob about +Launch plans",
			func(task *todotxt.Task) { task.Tags["due"] = "2026-12-25" },
			"Email @bob about +Launch plans due:2026-12-25",
		},
		{
			"replacing a project",
			"Email @bob about +Launch and +Family plans",
			func(task *todotxt.Task) { task.Projects = []string{"Family", "Home"} },
			"Email @bob about and +Family plans +Home",
		},
		{
			"removing a context",
			"Call Mom +Family @phone",
			func(task *todotxt.Task) { task.Contexts = nil },
			"Call Mom +Family",
		},
		{
			"setting a tag",
			"Call Mom due:2026-12-24",
			func(task *todotxt.Task) { task.Tags["due"] = "2026-12-28" },
			"Call Mom due:2026-12-28",
		},
		{
			"adding the first tag",
			"Call Mom",
			func(task *todotxt.Task) { task.Tags["due"] = "2026-12-28" },
			"Call Mom due:2026-12-28",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			task := todotxt.ParseTask(tt.line)
			tt.edit(&task)
			if got := task.Raw(); got != tt.want {
				t.Errorf("Raw() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestParseWriteFiles(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		want      string
		wantTasks int
	}{
		{"unchanged", "todo.txt", "todo.txt", 5},
		{"blank lines and CRLF", "blank_lines.txt", "blank_lines.golden", 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := os.Open(filepath.Join("testdata", tt.input))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			want, err := os.ReadFile(filepath.Join("testdata", tt.want))
			if err != nil {
				t.Fatal(err)
			}

			tasks, err := todotxt.Parse(f)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if len(tasks) != tt.wantTasks {
				t.Errorf("Parse returned %d tasks, want %d", len(tasks), tt.wantTasks)
			}

			var got bytes.Buffer
			if err := todotxt.Write(&got, tasks); err != nil {
				t.Fatalf("Write: %v", err)
			}
			if got.String() != string(want) {
				t.Errorf("Write output\n got %q\nwant %q", got.String(), want)
			}
		})
	}
}

func TestParseReadError(t *testing.T) {
	want := errors.New("read failed")
	if _, err := todotxt.Parse(iotest.ErrReader(want)); !errors.Is(err, want) {
		t.Errorf("Parse error = %v, want %v", err, want)
	}
}

func TestWriteInvalid(t *testing.T) {
	tests := []struct {
		name    string
		task    todotxt.Task
		wantErr string
	}{
		{"empty", todotxt.Task{}, "empty"},
		{"priority", todotxt.Task{Priority: 'a', Description: "Call"}, "invalid priority"},
		{"empty project", todotxt.Task{Projects: []string{""}}, "invalid project"},
		{"project with space", todotxt.Task{Projects: []string{"a b"}}, "invalid project"},
		{"context with newline", todotxt.Task{Contexts: []string{"a\nb"}}, "invalid context"},
		{"tag without key", todotxt.Task{Tags: map[string]string{"": "a"}}, "invalid tag"},
		{"tag without value", todotxt.Task{Tags: map[string]string{"due": ""}}, "invalid tag"},
		{"tag value with space", todotxt.Task{Tags: map[string]string{"due": "a b"}}, "invalid tag"},
		{"tag value with colon", todotxt.Task{Tags: map[string]string{"at": "10:30"}}, "invalid tag"},
		{"tag key starting with a digit", todotxt.Task{Tags: map[string]string{"10": "30"}}, "invalid tag"},
		{"tag key like a project", todotxt.Task{Tags: map[string]string{"+a": "b"}}, "invalid tag"},
		{"description like a completed task", todotxt.Task{Description: "x marks the spot"}, "starts like"},
		{"description like a priority", todotxt.Task{Description: "(A) Call"}, "starts like"},
		{"description like a date", todotxt.Task{Description: "2026-12-21 Call"}, "starts like"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			err := todotxt.Write(&buf, []todotxt.Task{{Description: "Valid"}, tt.task})
			if err == nil {
				t.Fatal("Write succeeded, want an error")
			}
			for _, want := range []string{"task 2", tt.wantErr} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not contain %q", err, want)
				}
			}
			if buf.Len() != 0 {
				t.Errorf("Write wrote %q before failing", buf.String())
			}
		})
	}
}

// Any single line must survive parsing and writing unchanged.
func FuzzParseTask(f *testing.F) {
	for _, line := range []string{
		"x (A) 2026-12-21 2026-12-01 Email @bob about +Launch due:1 due:2",
		" (A) indented", "x  2026-12-21 a", "(A) ", "x x x",
	} {
		f.Add(line)
	}
	f.Fuzz(func(t *testing.T, line string) {
		if strings.TrimSpace(line) == "" || strings.ContainsAny(line, "\r\n") {
			t.Skip()
		}
		var buf bytes.Buffer
		if err := todotxt.Write(&buf, []todotxt.Task{todotxt.ParseTask(line)}); err != nil {
			t.Fatalf("Write: %v", err)
		}
		if got := buf.String(); got != line+"\n" {
			t.Errorf("got %q, want %q", got, line+"\n")
		}
	})
}
